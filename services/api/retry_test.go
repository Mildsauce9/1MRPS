package main

import (
	"context"
	"testing"
	"time"

	pb "1MRPS/shared/proto/chat"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRetry(t *testing.T) {
	policy := retryPolicy{attempts: 5, perAttempt: time.Second, baseDelay: time.Millisecond}

	for _, tc := range []struct {
		name  string
		codes []codes.Code // one per attempt
		calls int
		want  codes.Code
	}{
		{"success", []codes.Code{codes.OK}, 1, codes.OK},
		{"recovers", []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Aborted, codes.OK}, 4, codes.OK},
		{"drops after 5", []codes.Code{codes.Unavailable, codes.Unavailable, codes.Unavailable, codes.Unavailable, codes.Unavailable}, 5, codes.Unavailable},
		{"answer is final", []codes.Code{codes.InvalidArgument}, 1, codes.InvalidArgument},
		{"rate limit is final", []codes.Code{codes.ResourceExhausted}, 1, codes.ResourceExhausted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := &pb.CreateChatRequest{Meta: newRequestMeta()}
			calls := 0
			invoker := func(_ context.Context, _ string, got, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
				if got != req {
					t.Fatal("an attempt sent a different request")
				}
				code := tc.codes[calls]
				calls++
				return status.Error(code, "x")
			}

			err := policy.interceptor(context.Background(), pb.ChatService_CreateChat_FullMethodName, req, nil, nil, invoker)
			if calls != tc.calls || status.Code(err) != tc.want {
				t.Fatalf("calls=%d code=%v, want calls=%d code=%v", calls, status.Code(err), tc.calls, tc.want)
			}
		})
	}
}
