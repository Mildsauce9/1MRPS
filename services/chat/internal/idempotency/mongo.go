package idempotency

import (
	"bytes"
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// retention is how long a request ID is remembered. It only has to outlast the
// caller's retries.
const retention = 24 * time.Hour

// MongoStore keeps records in the requests collection, keyed by request ID.
type MongoStore struct {
	requests *mongo.Collection
}

// NewMongoStore also creates the index that expires old records.
func NewMongoStore(ctx context.Context, db *mongo.Database) (*MongoStore, error) {
	requests := db.Collection("requests")
	_, err := requests.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "created_at", Value: 1}},
		Options: options.Index().SetName("created_at_ttl").SetExpireAfterSeconds(int32(retention.Seconds())),
	})
	if err != nil {
		return nil, err
	}
	return &MongoStore{requests: requests}, nil
}

func (s *MongoStore) Claim(ctx context.Context, rec Record) (Record, bool, error) {
	// the unique _id lets exactly one concurrent attempt insert
	_, err := s.requests.InsertOne(ctx, rec)
	if err == nil {
		return rec, true, nil
	}
	if !mongo.IsDuplicateKeyError(err) {
		return Record{}, false, err
	}

	var stored Record
	if err := s.requests.FindOne(ctx, bson.M{"_id": rec.RequestID}).Decode(&stored); err != nil {
		return Record{}, false, err
	}
	if stored.Method != rec.Method || !bytes.Equal(stored.Hash, rec.Hash) {
		return Record{}, false, ErrMismatch
	}
	if stored.Done {
		return stored, false, nil
	}

	// unfinished: take it over if the earlier attempt released it or ran out of time
	res, err := s.requests.UpdateOne(ctx,
		bson.M{"_id": rec.RequestID, "done": false, "locked_until": bson.M{"$lte": time.Now()}},
		bson.M{"$set": bson.M{"locked_until": rec.LockedUntil}})
	if err != nil {
		return Record{}, false, err
	}
	return stored, res.ModifiedCount == 1, nil
}

func (s *MongoStore) Complete(ctx context.Context, rec Record) error {
	_, err := s.requests.ReplaceOne(ctx, bson.M{"_id": rec.RequestID}, rec)
	return err
}

func (s *MongoStore) Release(ctx context.Context, requestID string) error {
	_, err := s.requests.UpdateOne(ctx,
		bson.M{"_id": requestID, "done": false},
		bson.M{"$set": bson.M{"locked_until": time.Time{}}})
	return err
}
