package main

//import

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	sharedjson "1MRPS/shared/json"
	pb "1MRPS/shared/proto/chat"
	"1MRPS/shared/ratelimit"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

//mount

// requestsPerMinute is the limit for each client address.
const requestsPerMinute = 100

func (app *application) mount() http.Handler {
	r := chi.NewRouter()

	//middleware

	r.Use(middleware.RequestID) // helps with rate limiting
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(cors(app.config.allowedOrigins))

	// health checks are not rate limited
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("all good!")) // This is the repsonse body that'll be returned to the request.
	})
	r.Get("/health/ready", app.handleReady)

	r.Group(func(r chi.Router) {
		r.Use(limitByIP(ratelimit.New(requestsPerMinute, time.Minute)))

		r.Get("/ws/connect", app.handleUserWebSocket)
		r.With(requireJSON).Post("/create/chat", app.handleCreateChat)
		r.Get("/chat/{chatID}", app.handleGetChat)
	})

	return r
}

// handlers

type createChatRequest struct {
	UserID         string   `json:"user_id"`
	InvitedUserIDs []string `json:"invited_user_ids"`
}

type createChatResponse struct {
	Status    bool   `json:"status"`
	ChatID    string `json:"chat_id"`
	RequestID string `json:"request_id"`
}

type getChatResponse struct {
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	ID     string    `json:"id"`
	From   string    `json:"from"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	Status string    `json:"status"`
}

// handleReady reports whether the chat service can take requests.
func (app *application) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := app.checkChatService(ctx); err != nil {
		slog.Warn("chat service not ready", "err", err)
		http.Error(w, "chat service unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ready"))
}

func (app *application) checkChatService(ctx context.Context) error {
	res, err := app.chatHealth.Check(ctx, &healthpb.HealthCheckRequest{Service: pb.ChatService_ServiceDesc.ServiceName})
	if err != nil {
		return err
	}
	if res.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("status is %s", res.GetStatus())
	}
	return nil
}

// newRequestMeta creates the ID for one logical request to the chat service.
func newRequestMeta() *pb.RequestMeta {
	return &pb.RequestMeta{RequestId: rand.Text()}
}

// handleCreateChat forwards the request to the chat service over gRPC.
func (app *application) handleCreateChat(w http.ResponseWriter, r *http.Request) {
	var body createChatRequest
	if err := sharedjson.DecodeJsonRequest(w, r, &body); err != nil {
		return // DecodeJsonRequest already wrote the 400 response
	}

	if body.UserID == "" || len(body.InvitedUserIDs) == 0 {
		http.Error(w, "user_id and invited_user_ids are required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()

	meta := newRequestMeta()
	w.Header().Set("X-Request-ID", meta.GetRequestId())

	res, err := app.chatClient.CreateChat(ctx, &pb.CreateChatRequest{
		UserId:         &pb.Users{UserId: body.UserID},
		InvitedUserIds: body.InvitedUserIDs,
		Meta:           meta,
	})
	if err != nil {
		writeChatError(w, "create chat", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, createChatResponse{Status: res.GetStatus(), ChatID: res.GetChatId(), RequestID: meta.GetRequestId()})
}

// handleGetChat returns a chat's messages: GET /chat/{chatID}?user_id=...
func (app *application) handleGetChat(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()

	meta := newRequestMeta()
	w.Header().Set("X-Request-ID", meta.GetRequestId())

	res, err := app.chatClient.GetChat(ctx, &pb.GetChatRequest{
		UserId: &pb.Users{UserId: r.URL.Query().Get("user_id")},
		ChatId: chi.URLParam(r, "chatID"),
		Meta:   meta,
	})
	if err != nil {
		writeChatError(w, "get chat", err)
		return
	}

	// start non-nil so an empty chat encodes as [] rather than null
	messages := []chatMessage{}
	for _, m := range res.GetMessages() {
		messages = append(messages, toChatMessage(m))
	}

	writeJSON(w, getChatResponse{Messages: messages})
}

func toChatMessage(m *pb.ChatMessage) chatMessage {
	return chatMessage{
		ID:     m.GetId(),
		From:   m.GetFrom(),
		Text:   m.GetText(),
		At:     m.GetAt().AsTime(),
		Status: m.GetStatus(),
	}
}

// writeChatError turns an error from the chat service into an HTTP response.
func writeChatError(w http.ResponseWriter, action string, err error) {
	switch status.Code(err) {
	case codes.InvalidArgument:
		http.Error(w, status.Convert(err).Message(), http.StatusBadRequest)
	case codes.NotFound:
		http.Error(w, status.Convert(err).Message(), http.StatusNotFound)
	case codes.ResourceExhausted:
		writeRateLimited(w, time.Minute)
	case codes.FailedPrecondition:
		http.Error(w, status.Convert(err).Message(), http.StatusConflict)
	case codes.Unavailable, codes.Aborted:
		http.Error(w, "chat service unavailable", http.StatusServiceUnavailable)
	case codes.DeadlineExceeded:
		http.Error(w, "chat service did not respond", http.StatusGatewayTimeout)
	default:
		slog.Error(action, "err", err)
		http.Error(w, "could not "+action, http.StatusInternalServerError)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "err", err)
	}
}

// run
func (app *application) run(h http.Handler) error {
	srv := &http.Server{
		Addr:              app.config.addr,
		Handler:           h,
		ReadHeaderTimeout: time.Second * 5,
		MaxHeaderBytes:    16 << 10,
		WriteTimeout:      time.Second * 30,
		ReadTimeout:       time.Second * 10,
		IdleTimeout:       time.Minute,
	}

	return srv.ListenAndServe()
}

//config

type application struct {
	config     config
	chatClient pb.ChatServiceClient
	chatHealth healthpb.HealthClient
	hub        *hub
}

type config struct {
	addr           string
	chatAddr       string
	allowedOrigins []string // web origins allowed to call the API
}
