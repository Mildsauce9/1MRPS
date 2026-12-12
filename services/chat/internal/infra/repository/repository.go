package repository

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Chat struct {
	ID        bson.ObjectID   `bson:"_id"`
	CreatedBy bson.ObjectID   `bson:"created_by"`
	UserIDs   []bson.ObjectID `bson:"user_ids"`
	CreatedAt time.Time       `bson:"created_at"`
	// omitempty keeps a new chat from storing null, which the schema rejects.
	Messages []Message `bson:"messages,omitempty"`
}

// Message is one entry in a chat document's messages array.
type Message struct {
	ID     bson.ObjectID `bson:"_id"`
	From   bson.ObjectID `bson:"from"`
	Text   string        `bson:"text"`
	At     time.Time     `bson:"at"`
	Status string        `bson:"status"`
}

// ErrChatNotFound means no chat has that ID with the sender as a member.
var ErrChatNotFound = errors.New("chat not found")

type ChatRepository struct {
	chats *mongo.Collection
}

func CreateChatRepository(db *mongo.Database) *ChatRepository {
	return &ChatRepository{chats: db.Collection("chats")}
}

func (r *ChatRepository) CreateChat(ctx context.Context, chat Chat) error {
	_, err := r.chats.InsertOne(ctx, chat)
	// the ID is fixed per request, so a duplicate means an earlier attempt saved it
	if mongo.IsDuplicateKeyError(err) {
		return nil
	}
	return err
}

// SendMessage appends message to the messages array of the chat with chatID and
// returns it as stored. If a message with the same ID is already there, nothing
// is added and that one is returned.
func (r *ChatRepository) SendMessage(ctx context.Context, chatID bson.ObjectID, message Message) (Message, error) {
	// Matching on user_ids too stops non-members from posting into the chat.
	filter := bson.M{"_id": chatID, "user_ids": message.From, "messages._id": bson.M{"$ne": message.ID}}
	update := bson.M{"$push": bson.M{"messages": message}}

	res, err := r.chats.UpdateOne(ctx, filter, update)
	if err != nil {
		return Message{}, err
	}
	if res.MatchedCount == 1 {
		return message, nil
	}

	var chat Chat
	err = r.chats.FindOne(ctx,
		bson.M{"_id": chatID, "user_ids": message.From, "messages._id": message.ID},
		options.FindOne().SetProjection(bson.M{"messages.$": 1}),
	).Decode(&chat)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Message{}, ErrChatNotFound
	}
	if err != nil {
		return Message{}, err
	}
	if len(chat.Messages) != 1 {
		return Message{}, ErrChatNotFound
	}
	return chat.Messages[0], nil
}

// GetChat returns the chat with chatID, including its messages, if userID is a member.
func (r *ChatRepository) GetChat(ctx context.Context, chatID, userID bson.ObjectID) (Chat, error) {
	var chat Chat
	err := r.chats.FindOne(ctx, bson.M{"_id": chatID, "user_ids": userID}).Decode(&chat)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Chat{}, ErrChatNotFound
	}
	return chat, err
}
