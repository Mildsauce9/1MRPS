package idempotency

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"time"

	pb "1MRPS/shared/proto/chat"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Runs against a real database: MONGO_TEST_URI=mongodb://localhost:27017 go test ./...
func TestInterceptor(t *testing.T) {
	uri := os.Getenv("MONGO_TEST_URI")
	if uri == "" {
		t.Skip("MONGO_TEST_URI is not set")
	}
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("idempotency_test_" + bson.NewObjectID().Hex())
	t.Cleanup(func() { db.Drop(ctx); client.Disconnect(ctx) })

	store, err := NewMongoStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	intercept := Interceptor(store, pb.ChatService_CreateChat_FullMethodName)
	info := &grpc.UnaryServerInfo{FullMethod: pb.ChatService_CreateChat_FullMethodName}

	request := func(id, user string) *pb.CreateChatRequest {
		return &pb.CreateChatRequest{UserId: &pb.Users{UserId: user}, Meta: &pb.RequestMeta{RequestId: id}}
	}
	var runs atomic.Int32
	ok := func(ctx context.Context, _ any) (any, error) {
		runs.Add(1)
		return &pb.CreateChatResponse{Status: true, ChatId: ResourceID(ctx).Hex()}, nil
	}
	fail := func(code codes.Code) grpc.UnaryHandler {
		return func(context.Context, any) (any, error) {
			runs.Add(1)
			return nil, status.Error(code, "boom")
		}
	}

	t.Run("repeat gets the cached response", func(t *testing.T) {
		runs.Store(0)
		first, err := intercept(ctx, request("a", "u"), info, ok)
		if err != nil {
			t.Fatal(err)
		}
		second, err := intercept(ctx, request("a", "u"), info, ok)
		if err != nil {
			t.Fatal(err)
		}
		want := first.(*pb.CreateChatResponse).GetChatId()
		if got := second.(*pb.CreateChatResponse).GetChatId(); got != want || runs.Load() != 1 {
			t.Fatalf("got %s want %s after %d runs", got, want, runs.Load())
		}
	})

	t.Run("reused ID with another body is rejected", func(t *testing.T) {
		_, err := intercept(ctx, request("a", "someone else"), info, ok)
		if status.Code(err) != codes.FailedPrecondition {
			t.Fatal(err)
		}
	})

	t.Run("final errors are cached", func(t *testing.T) {
		runs.Store(0)
		for range 2 {
			if _, err := intercept(ctx, request("b", "u"), info, fail(codes.InvalidArgument)); status.Code(err) != codes.InvalidArgument {
				t.Fatal(err)
			}
		}
		if runs.Load() != 1 {
			t.Fatalf("ran %d times", runs.Load())
		}
	})

	t.Run("temporary errors run again with the same resource ID", func(t *testing.T) {
		var ids []bson.ObjectID
		handler := func(ctx context.Context, _ any) (any, error) {
			ids = append(ids, ResourceID(ctx))
			if len(ids) == 1 {
				return nil, status.Error(codes.Internal, "database blip")
			}
			return &pb.CreateChatResponse{Status: true}, nil
		}
		intercept(ctx, request("c", "u"), info, handler)
		if _, err := intercept(ctx, request("c", "u"), info, handler); err != nil {
			t.Fatal(err)
		}
		if len(ids) != 2 || ids[0] != ids[1] {
			t.Fatalf("resource IDs: %v", ids)
		}
	})

	t.Run("duplicate during a slow request waits, then gets its response", func(t *testing.T) {
		runs.Store(0)
		started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		// the caller of the first attempt gives up while the handler is running
		callerCtx, cancel := context.WithCancel(ctx)
		go func() {
			defer close(done)
			intercept(callerCtx, request("d", "u"), info, func(c context.Context, r any) (any, error) {
				close(started)
				<-finish
				return ok(c, r)
			})
		}()
		<-started
		cancel()
		if _, err := intercept(ctx, request("d", "u"), info, ok); status.Code(err) != codes.Aborted {
			t.Fatal(err)
		}
		close(finish)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("first attempt did not finish")
		}
		if _, err := intercept(ctx, request("d", "u"), info, ok); err != nil || runs.Load() != 1 {
			t.Fatalf("err=%v runs=%d", err, runs.Load())
		}
	})
}
