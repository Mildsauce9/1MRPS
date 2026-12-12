package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"1MRPS/services/api/internal/env"
	pb "1MRPS/shared/proto/chat"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
)

func main() {
	//logger
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg := config{
		addr:           env.GetString("API_ADDR", ":8080"),
		chatAddr:       env.GetString("CHAT_ADDR", "127.0.0.1:8082"),
		allowedOrigins: strings.Split(env.GetString("ALLOWED_ORIGINS", "http://localhost:3000,http://localhost:5173"), ","),
	}

	// one connection to the chat service, reused by every request
	chatConn, err := dialChat(cfg.chatAddr, defaultRetry)
	if err != nil {
		slog.Error("could not create chat client", "err", err)
		os.Exit(1)
	}
	defer chatConn.Close()

	api := application{
		config:     cfg,
		chatClient: pb.NewChatServiceClient(chatConn),
		chatHealth: healthpb.NewHealthClient(chatConn),
		hub:        newHub(),
	}

	// only a warning: the chat service may still be starting
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := api.checkChatService(ctx); err != nil {
		slog.Warn("chat service not reachable at startup", "addr", cfg.chatAddr, "err", err)
	}

	if err := api.run(api.mount()); err != nil {
		slog.Error("server has failed to start", "err", err)
		os.Exit(1)
	}
}

func dialChat(addr string, retry retryPolicy) (*grpc.ClientConn, error) {
	return grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		// retry.interceptor is the only retrying, so the attempt count is exact
		grpc.WithDisableRetry(),
		grpc.WithUnaryInterceptor(retry.interceptor),
		// notices a dead connection even while no response is arriving
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             5 * time.Second,
			PermitWithoutStream: true,
		}),
	)
}
