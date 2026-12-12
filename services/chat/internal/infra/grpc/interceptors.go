package grpc

import (
	"context"
	"log/slog"
	"math"

	pb "1MRPS/shared/proto/chat"
	"1MRPS/shared/ratelimit"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// maxRequestIDLen bounds what is stored per request.
const maxRequestIDLen = 64

// chatRequest is implemented by every ChatService request.
type chatRequest interface {
	GetUserId() *pb.Users
	GetMeta() *pb.RequestMeta
}

// Recover turns a panic in a handler into an error instead of stopping the service.
func Recover(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (res any, err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("panic in handler", "method", info.FullMethod, "panic", p)
			err = status.Error(codes.Internal, "internal error")
		}
	}()
	return handler(ctx, req)
}

// RateLimit limits each user's calls to each ChatService method, retries
// included. Other services, such as health checks, are not limited.
func RateLimit(limiter *ratelimit.Limiter) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		r, ok := req.(chatRequest)
		if !ok {
			return handler(ctx, req)
		}
		// cut long values so that junk IDs cannot use up memory
		user := r.GetUserId().GetUserId()
		user = user[:min(len(user), maxRequestIDLen)]

		if allowed, retryAfter := limiter.Allow(info.FullMethod + "|" + user); !allowed {
			return nil, status.Errorf(codes.ResourceExhausted,
				"rate limit exceeded, retry in %.0fs", math.Ceil(retryAfter.Seconds()))
		}
		return handler(ctx, req)
	}
}

// RequireRequestID rejects ChatService calls without a usable meta.request_id.
func RequireRequestID(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if r, ok := req.(chatRequest); ok {
		if id := r.GetMeta().GetRequestId(); id == "" || len(id) > maxRequestIDLen {
			return nil, status.Errorf(codes.InvalidArgument,
				"meta.request_id is required and at most %d characters", maxRequestIDLen)
		}
	}
	return handler(ctx, req)
}
