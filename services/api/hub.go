package main

import (
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// sendBuffer is how many events may queue for a client before it is dropped.
	sendBuffer = 32
	writeWait  = 10 * time.Second
)

// wsEvent is what the server sends over a websocket.
type wsEvent struct {
	Type    string       `json:"type"` // "message" or "error"
	Message *chatMessage `json:"message,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// client is one websocket connection.
type client struct {
	conn *websocket.Conn
	send chan wsEvent
}

// writePump is the only writer on the connection, as gorilla/websocket requires.
func (c *client) writePump() {
	// closing the connection also ends the read loop
	defer c.conn.Close()
	for event := range c.send {
		c.conn.SetWriteDeadline(time.Now().Add(writeWait))
		if err := c.conn.WriteJSON(event); err != nil {
			slog.Warn("websocket write", "err", err)
			return
		}
	}
}

// hub tracks who is connected to each chat. It only knows about connections
// to this instance of the API service.
type hub struct {
	mu    sync.Mutex
	chats map[string]map[*client]bool
}

func newHub() *hub {
	return &hub{chats: map[string]map[*client]bool{}}
}

func (h *hub) add(chatID string, c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.chats[chatID] == nil {
		h.chats[chatID] = map[*client]bool{}
	}
	h.chats[chatID][c] = true
}

func (h *hub) remove(chatID string, c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drop(chatID, c)
}

// broadcast sends event to everyone connected to the chat.
func (h *hub) broadcast(chatID string, event wsEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.chats[chatID] {
		h.queue(chatID, c, event)
	}
}

// reply sends event to one client only.
func (h *hub) reply(chatID string, c *client, event wsEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.chats[chatID][c] {
		h.queue(chatID, c, event)
	}
}

// queue never blocks, so one slow client cannot hold up the rest. h.mu must be held.
func (h *hub) queue(chatID string, c *client, event wsEvent) {
	select {
	case c.send <- event:
	default:
		h.drop(chatID, c)
	}
}

// drop disconnects a client. It is safe to call twice. h.mu must be held.
func (h *hub) drop(chatID string, c *client) {
	if !h.chats[chatID][c] {
		return
	}
	delete(h.chats[chatID], c)
	if len(h.chats[chatID]) == 0 {
		delete(h.chats, chatID)
	}
	close(c.send)
}
