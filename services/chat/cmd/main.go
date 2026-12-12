package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"time"

	chatgrpc "1MRPS/services/chat/internal/infra/grpc"
	repo "1MRPS/services/chat/internal/infra/repository"
	"1MRPS/services/chat/internal/service"
	pb "1MRPS/shared/proto/chat"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://localhost:27017"))
	if err != nil {
		slog.Error("error connecting to the db", "err", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx, nil); err != nil {
		slog.Error("error verifying connection", "err", err)
		os.Exit(1)
	}

	lis, err := net.Listen("tcp", ":8082")
	if err != nil {
		slog.Error("could not listen", "err", err)
		os.Exit(1)
	}

	repository := repo.CreateChatRepository(client.Database("onemrps"))
	chatService := service.NewChatService(repository)

	server := grpc.NewServer()
	pb.RegisterChatServiceServer(server, chatgrpc.CreateChatHandler(chatService))
	reflection.Register(server)

	slog.Info("chat service listening", "addr", ":8082")
	if err := server.Serve(lis); err != nil {
		slog.Error("server has failed", "err", err)
		os.Exit(1)
	}
}
