// Package idempotency makes sure each request ID is served once. A repeat of a
// served request gets the stored response instead of running again.
package idempotency

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"time"

	pb "1MRPS/shared/proto/chat"

	"go.mongodb.org/mongo-driver/v2/bson"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// ErrMismatch means a request ID was reused for a different request.
var ErrMismatch = errors.New("request_id was already used for a different request")

// Record is what is remembered about one request ID.
type Record struct {
	RequestID string `bson:"_id"`
	Method    string `bson:"method"`
	Hash      []byte `bson:"payload_hash"`
	// ResourceID is the ID of whatever the request creates. Every attempt uses
	// the same one, so running a request again cannot create a second copy.
	ResourceID bson.ObjectID `bson:"resource_id"`
	Done       bool          `bson:"done"`
	Code       uint32        `bson:"code"`
	Error      string        `bson:"error,omitempty"`
	Response   []byte        `bson:"response,omitempty"`
	// LockedUntil is when an unfinished request may be taken over.
	LockedUntil time.Time `bson:"locked_until"`
	CreatedAt   time.Time `bson:"created_at"`
}

// Store keeps records. Its methods must be safe for concurrent use.
type Store interface {
	// Claim reserves rec.RequestID. claimed is true if the caller should now run
	// the request. Otherwise the returned record is either done or still being
	// run by someone else. It returns ErrMismatch if the ID belongs to a
	// different method or payload.
	Claim(ctx context.Context, rec Record) (stored Record, claimed bool, err error)
	// Complete saves the outcome of a claimed request.
	Complete(ctx context.Context, rec Record) error
	// Release gives up a claim, so that a retry can run the request.
	Release(ctx context.Context, requestID string) error
}

const (
	// lease is how long one attempt may hold a request before another can.
	lease        = 10 * time.Second
	storeTimeout = 2 * time.Second
)

type resourceIDKey struct{}

// ResourceID returns the ID to give whatever the current request creates.
func ResourceID(ctx context.Context) bson.ObjectID {
	if id, ok := ctx.Value(resourceIDKey{}).(bson.ObjectID); ok {
		return id
	}
	return bson.NewObjectID()
}

// Interceptor applies idempotency to the listed methods. Other methods pass through.
func Interceptor(store Store, methods ...string) grpc.UnaryServerInterceptor {
	apply := map[string]bool{}
	for _, m := range methods {
		apply[m] = true
	}

	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if !apply[info.FullMethod] {
			return handler(ctx, req)
		}

		withMeta, ok := req.(interface{ GetMeta() *pb.RequestMeta })
		msg, isProto := req.(proto.Message)
		if !ok || !isProto {
			return nil, status.Error(codes.Internal, "request cannot be deduplicated")
		}
		requestID := withMeta.GetMeta().GetRequestId()

		payload, err := proto.MarshalOptions{Deterministic: true}.Marshal(msg)
		if err != nil {
			return nil, status.Error(codes.Internal, "could not hash request")
		}
		hash := sha256.Sum256(payload)

		now := time.Now()
		rec, claimed, err := store.Claim(ctx, Record{
			RequestID:   requestID,
			Method:      info.FullMethod,
			Hash:        hash[:],
			ResourceID:  bson.NewObjectID(),
			LockedUntil: now.Add(lease),
			CreatedAt:   now,
		})
		switch {
		case errors.Is(err, ErrMismatch):
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		case err != nil:
			slog.Error("claim request", "request_id", requestID, "err", err)
			return nil, status.Error(codes.Unavailable, "could not check request_id")
		case !claimed && rec.Done:
			slog.Info("sending cached response", "request_id", requestID, "method", info.FullMethod)
			return replay(rec)
		case !claimed:
			return nil, status.Error(codes.Aborted, "request is still being processed")
		}

		res, err := handler(context.WithValue(ctx, resourceIDKey{}, rec.ResourceID), req)

		// the outcome is saved even if the caller has stopped waiting
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
		defer cancel()

		if saveErr := save(saveCtx, store, rec, res, err); saveErr != nil {
			// the claim lapses after the lease, and ResourceID keeps a rerun safe
			slog.Error("save request outcome", "request_id", requestID, "err", saveErr)
		}
		return res, err
	}
}

// save stores final outcomes. Temporary failures are released instead, so that
// a retry does the work rather than getting the failure back.
func save(ctx context.Context, store Store, rec Record, res any, handlerErr error) error {
	code := status.Code(handlerErr)
	switch code {
	case codes.OK:
		msg, ok := res.(proto.Message)
		if !ok {
			return errors.New("response is not a protobuf message")
		}
		wrapped, err := anypb.New(msg)
		if err != nil {
			return err
		}
		if rec.Response, err = proto.Marshal(wrapped); err != nil {
			return err
		}
	case codes.InvalidArgument, codes.NotFound, codes.AlreadyExists, codes.PermissionDenied:
		rec.Error = status.Convert(handlerErr).Message()
	default:
		return store.Release(ctx, rec.RequestID)
	}
	rec.Done, rec.Code = true, uint32(code)
	return store.Complete(ctx, rec)
}

func replay(rec Record) (any, error) {
	if code := codes.Code(rec.Code); code != codes.OK {
		return nil, status.Error(code, rec.Error)
	}
	var wrapped anypb.Any
	if err := proto.Unmarshal(rec.Response, &wrapped); err != nil {
		return nil, status.Error(codes.Internal, "could not read cached response")
	}
	res, err := wrapped.UnmarshalNew()
	if err != nil {
		return nil, status.Error(codes.Internal, "could not read cached response")
	}
	return res, nil
}
