package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"time"

	"1MRPS/services/chat/internal/idempotency"
	chatgrpc "1MRPS/services/chat/internal/infra/grpc"
	repo "1MRPS/services/chat/internal/infra/repository"
	"1MRPS/services/chat/internal/service"
	pb "1MRPS/shared/proto/chat"
	"1MRPS/shared/ratelimit"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"
)

const (
	// requestsPerMinute is each user's limit for each method.
	requestsPerMinute = 100
	maxRequestBytes   = 16 << 10
	dbCheckInterval   = 5 * time.Second
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// only reachable from this machine unless CHAT_ADDR says otherwise: the
	// service trusts its caller and has no authentication of its own
	addr := getenv("CHAT_ADDR", "127.0.0.1:8082")

	client, err := mongo.Connect(options.Client().ApplyURI(getenv("MONGO_URI", "mongodb://localhost:27017")))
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
	db := client.Database(getenv("MONGO_DB", "onemrps"))

	requests, err := idempotency.NewMongoStore(ctx, db)
	if err != nil {
		slog.Error("could not set up the request store", "err", err)
		os.Exit(1)
	}

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("could not listen", "err", err)
		os.Exit(1)
	}

	chatService := service.NewChatService(repo.CreateChatRepository(db))

	server := grpc.NewServer(
		grpc.MaxRecvMsgSize(maxRequestBytes),
		grpc.MaxConcurrentStreams(1000),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             20 * time.Second,
			PermitWithoutStream: true,
		}),
		// order matters: limit first, so rejected calls never reach the database
		grpc.ChainUnaryInterceptor(
			chatgrpc.Recover,
			chatgrpc.RateLimit(ratelimit.New(requestsPerMinute, time.Minute)),
			chatgrpc.RequireRequestID,
			idempotency.Interceptor(requests,
				pb.ChatService_CreateChat_FullMethodName,
				pb.ChatService_SendMessage_FullMethodName,
			),
		),
	)
	pb.RegisterChatServiceServer(server, chatgrpc.CreateChatHandler(chatService))
	reflection.Register(server)

	healthServer := health.NewServer()
	healthpb.RegisterHealthServer(server, healthServer)
	go watchDB(client, healthServer)

	slog.Info("chat service listening", "addr", addr)
	if err := server.Serve(lis); err != nil {
		slog.Error("server has failed", "err", err)
		os.Exit(1)
	}
}

// watchDB reports the service as not serving while the database is unreachable.
func watchDB(client *mongo.Client, healthServer *health.Server) {
	for ; ; time.Sleep(dbCheckInterval) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		status := healthpb.HealthCheckResponse_SERVING
		if err := client.Ping(ctx, nil); err != nil {
			slog.Warn("database unreachable", "err", err)
			status = healthpb.HealthCheckResponse_NOT_SERVING
		}
		cancel()
		healthServer.SetServingStatus(pb.ChatService_ServiceDesc.ServiceName, status)
	}
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
