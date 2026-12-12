package main

//import

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	sharedjson "1MRPS/shared/json"
	pb "1MRPS/shared/proto/chat"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

//mount

func (app *application) mount() http.Handler {
	r := chi.NewRouter()

	//middleware

	r.Use(middleware.RequestID) // helps with rate limiting
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("all good!")) // This is the repsonse body that'll be returned to the request.
	})

	r.HandleFunc("/ws/connect", handleUserWebSocket)
	r.Post("/create/chat", app.handleCreateChat)

	return r
}

// handlers

type createChatRequest struct {
	UserID         string   `json:"user_id"`
	InvitedUserIDs []string `json:"invited_user_ids"`
}

type createChatResponse struct {
	Status bool `json:"status"`
}

// handleCreateChat forwards the request to the chat service over gRPC.
func (app *application) handleCreateChat(w http.ResponseWriter, r *http.Request) {
	var body createChatRequest
	if err := sharedjson.DecodeJsonRequest(w, r, &body); err != nil {
		return // DecodeJsonRequest already wrote the 400 response
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	res, err := app.chatClient.CreateChat(ctx, &pb.CreateChatRequest{
		UserId:         &pb.Users{UserId: body.UserID},
		InvitedUserIds: body.InvitedUserIDs,
	})
	if err != nil {
		switch status.Code(err) {
		case codes.InvalidArgument:
			http.Error(w, status.Convert(err).Message(), http.StatusBadRequest)
		case codes.Unavailable:
			http.Error(w, "chat service unavailable", http.StatusServiceUnavailable)
		default:
			slog.Error("create chat", "err", err)
			http.Error(w, "could not create chat", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(createChatResponse{Status: res.GetStatus()}); err != nil {
		slog.Error("write response", "err", err)
	}
}

// run
func (app *application) run(h http.Handler) error {
	srv := &http.Server{
		Addr:         app.config.addr,
		Handler:      h,
		WriteTimeout: time.Second * 30,
		ReadTimeout:  time.Second * 10,
		IdleTimeout:  time.Minute,
	}

	return srv.ListenAndServe()
}

//config

type application struct {
	config     config
	chatClient pb.ChatServiceClient
}

type config struct {
	addr string
}
