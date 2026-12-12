package repository

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Chat struct {
	ID        bson.ObjectID   `bson:"_id"`
	CreatedBy bson.ObjectID   `bson:"created_by"`
	UserIDs   []bson.ObjectID `bson:"user_ids"`
	CreatedAt time.Time       `bson:"created_at"`
}

type ChatRepository struct {
	chats *mongo.Collection
}

func CreateChatRepository(db *mongo.Database) *ChatRepository {
	return &ChatRepository{chats: db.Collection("chats")}
}

func (r *ChatRepository) CreateChat(ctx context.Context, chat Chat) error {
	_, err := r.chats.InsertOne(ctx, chat)
	return err
}
