package main

import (
	"log/slog"
	"os"

	pb "1MRPS/shared/proto/chat"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	//logger
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg := config{
		addr: ":8080",
	}

	// one connection to the chat service, reused by every request
	chatConn, err := grpc.NewClient("localhost:8082", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		slog.Error("could not create chat client", "err", err)
		os.Exit(1)
	}
	defer chatConn.Close()

	api := application{
		config:     cfg,
		chatClient: pb.NewChatServiceClient(chatConn),
	}

	if err := api.run(api.mount()); err != nil {
		slog.Error("server has failed to start", "err", err)
		os.Exit(1)
	}
}
