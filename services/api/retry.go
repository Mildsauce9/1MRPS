package main

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	pb "1MRPS/shared/proto/chat"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// retryPolicy says how calls to the chat service are retried.
type retryPolicy struct {
	attempts   int           // total tries, the first included
	perAttempt time.Duration // how long to wait for a response
	baseDelay  time.Duration // wait before the first retry; doubles each time
}

var defaultRetry = retryPolicy{attempts: 5, perAttempt: 2 * time.Second, baseDelay: 100 * time.Millisecond}

// callTimeout covers every attempt and the waits between them.
const callTimeout = 15 * time.Second

// interceptor retries ChatService calls that got no answer. Every attempt sends
// the same req, so the request ID and body do not change.
func (p retryPolicy) interceptor(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	// health checks should report the first failure
	if !strings.HasPrefix(method, "/"+pb.ChatService_ServiceDesc.ServiceName+"/") {
		return invoker(ctx, method, req, reply, cc, opts...)
	}

	for attempt := 1; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, p.perAttempt)
		err := invoker(attemptCtx, method, req, reply, cc, opts...)
		cancel()

		if err == nil || !retryable(status.Code(err)) || ctx.Err() != nil {
			return err
		}
		if attempt >= p.attempts {
			slog.Error("dropping request", "method", method, "request_id", requestIDOf(req), "attempts", attempt, "err", err)
			return err
		}

		// exponential backoff; the random half stops callers retrying in step
		delay := p.baseDelay << (attempt - 1)
		delay = delay/2 + rand.N(delay/2+1)
		slog.Warn("retrying request", "method", method, "request_id", requestIDOf(req), "attempt", attempt, "delay", delay, "err", err)

		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return err
		}
	}
}

// retryable reports whether another attempt could succeed. Any other code is an
// answer from the service, including a rate limit that retrying would worsen.
func retryable(code codes.Code) bool {
	switch code {
	case codes.Unavailable, // could not reach it
		codes.DeadlineExceeded, // no response in time
		codes.Aborted:          // an earlier attempt is still running
		return true
	}
	return false
}

func requestIDOf(req any) string {
	if r, ok := req.(interface{ GetMeta() *pb.RequestMeta }); ok {
		return r.GetMeta().GetRequestId()
	}
	return ""
}
