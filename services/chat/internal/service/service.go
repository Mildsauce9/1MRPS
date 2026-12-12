package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	repo "1MRPS/services/chat/internal/infra/repository"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// maxMembers is the most members a chat may have, its creator included.
const maxMembers = 100

// ErrInvalidInput marks errors caused by a bad request.
var ErrInvalidInput = errors.New("invalid input")

type ChatService struct {
	repository *repo.ChatRepository
}

func NewChatService(repository *repo.ChatRepository) *ChatService {
	return &ChatService{repository: repository}
}

// CreateChat saves a chat containing the creator and everyone invited.
func (s *ChatService) CreateChat(ctx context.Context, newID bson.ObjectID, creator string, invited []string) (bson.ObjectID, error) {
	creatorID, err := bson.ObjectIDFromHex(creator)
	if err != nil {
		return bson.NilObjectID, fmt.Errorf("%w: invalid user_id %q", ErrInvalidInput, creator)
	}
	if len(invited) == 0 {
		return bson.NilObjectID, fmt.Errorf("%w: a chat needs at least 1 invited member", ErrInvalidInput)
	}

	if len(invited) >= maxMembers {
		return bson.NilObjectID, fmt.Errorf("%w: a chat can have at most %d members", ErrInvalidInput, maxMembers)
	}

	members := []bson.ObjectID{creatorID}
	for _, raw := range invited {
		id, err := bson.ObjectIDFromHex(raw)
		if err != nil {
			return bson.NilObjectID, fmt.Errorf("%w: invalid invited_user_ids entry %q", ErrInvalidInput, raw)
		}
		if !slices.Contains(members, id) { // the schema rejects duplicates
			members = append(members, id)
		}
	}

	chat := repo.Chat{
		ID:        newID,
		CreatedBy: creatorID,
		UserIDs:   members,
		CreatedAt: time.Now(),
	}
	if err := s.repository.CreateChat(ctx, chat); err != nil {
		return bson.NilObjectID, err
	}
	log.Printf("chat created %v", chat.ID)
	return chat.ID, nil
}

// SendMessage adds a message from sender to the chat with chatID.
func (s *ChatService) SendMessage(ctx context.Context, messageID bson.ObjectID, sender, chatID, text string) (repo.Message, error) {
	senderID, err := bson.ObjectIDFromHex(sender)
	if err != nil {
		return repo.Message{}, fmt.Errorf("%w: invalid user_id %q", ErrInvalidInput, sender)
	}
	id, err := bson.ObjectIDFromHex(chatID)
	if err != nil {
		return repo.Message{}, fmt.Errorf("%w: invalid chat_id %q", ErrInvalidInput, chatID)
	}
	if strings.TrimSpace(text) == "" {
		return repo.Message{}, fmt.Errorf("%w: message is empty", ErrInvalidInput)
	}

	message := repo.Message{
		ID:     messageID,
		From:   senderID,
		Text:   text,
		At:     time.Now(),
		Status: "sent",
	}
	return s.repository.SendMessage(ctx, id, message)
}

// GetChat returns every message in the chat, oldest first.
func (s *ChatService) GetChat(ctx context.Context, user, chatID string) ([]repo.Message, error) {
	userID, err := bson.ObjectIDFromHex(user)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid user_id %q", ErrInvalidInput, user)
	}
	id, err := bson.ObjectIDFromHex(chatID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid chat_id %q", ErrInvalidInput, chatID)
	}

	chat, err := s.repository.GetChat(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	return chat.Messages, nil
}
