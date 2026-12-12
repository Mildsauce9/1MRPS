package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"strings"

	pb "1MRPS/shared/proto/chat"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// maxMessageBytes is the largest message a client may send.
const maxMessageBytes = 4096

// handleUserWebSocket connects a member to a chat: /ws/connect?chatId=...&userId=...
// Each text message received is saved, then sent to everyone connected to the chat.
func (app *application) handleUserWebSocket(w http.ResponseWriter, r *http.Request) {
	// lowercased so differently cased IDs share a room
	chatID := strings.ToLower(r.URL.Query().Get("chatId"))
	userID := r.URL.Query().Get("userId")
	if chatID == "" || userID == "" {
		http.Error(w, "chatId and userId are required", http.StatusBadRequest)
		return
	}

	// only members may listen; GetChat fails for anyone else
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	if _, err := app.chatClient.GetChat(ctx, &pb.GetChatRequest{
		UserId: &pb.Users{UserId: userID},
		ChatId: chatID,
		Meta:   newRequestMeta(),
	}); err != nil {
		writeChatError(w, "connect to chat", err)
		return
	}

	// browsers do not apply CORS to websockets, so the origin is checked here
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
		return originAllowed(r, app.config.allowedOrigins)
	}}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket connection failed because : %v", err)
		return
	}
	conn.SetReadLimit(maxMessageBytes)

	c := &client{conn: conn, send: make(chan wsEvent, sendBuffer)}
	app.hub.add(chatID, c)
	// removing the client ends writePump, which closes the connection
	defer app.hub.remove(chatID, c)
	go c.writePump()

	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			log.Printf("error reading message : %v", err)
			return
		}
		app.sendMessage(r.Context(), c, userID, chatID, string(message))
	}
}

// sendMessage saves one message through the chat service, then delivers it to
// the chat. If saving fails, only the sender is told.
func (app *application) sendMessage(ctx context.Context, sender *client, userID, chatID, text string) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	res, err := app.chatClient.SendMessage(ctx, &pb.SendMessageRequest{
		UserId:  &pb.Users{UserId: userID},
		Message: &pb.Message{ChatId: chatID, Message: text},
		Meta:    newRequestMeta(),
	})
	if err != nil {
		var reason string
		switch status.Code(err) {
		case codes.InvalidArgument, codes.NotFound:
			reason = status.Convert(err).Message()
		case codes.ResourceExhausted:
			reason = "rate limit exceeded"
		case codes.Unavailable, codes.Aborted, codes.DeadlineExceeded:
			reason = "chat service unavailable"
		default:
			slog.Error("send message", "err", err)
			reason = "could not send message"
		}
		app.hub.reply(chatID, sender, wsEvent{Type: "error", Error: reason})
		return
	}

	message := toChatMessage(res.GetMessage())
	app.hub.broadcast(chatID, wsEvent{Type: "message", Message: &message})
}
