package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	repo "1MRPS/services/chat/internal/infra/repository"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ErrInvalidInput marks errors caused by a bad request.
var ErrInvalidInput = errors.New("invalid input")

type ChatService struct {
	repository *repo.ChatRepository
}

func NewChatService(repository *repo.ChatRepository) *ChatService {
	return &ChatService{repository: repository}
}

// CreateChat saves a chat containing the creator and everyone invited.
func (s *ChatService) CreateChat(ctx context.Context, creator string, invited []string) (bson.ObjectID, error) {
	creatorID, err := bson.ObjectIDFromHex(creator)
	if err != nil {
		return bson.NilObjectID, fmt.Errorf("%w: invalid user_id %q", ErrInvalidInput, creator)
	}
	if len(invited) == 0 {
		return bson.NilObjectID, fmt.Errorf("%w: a chat needs at least 1 invited member", ErrInvalidInput)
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
		ID:        bson.NewObjectID(),
		CreatedBy: creatorID,
		UserIDs:   members,
		CreatedAt: time.Now(),
	}
	if err := s.repository.CreateChat(ctx, chat); err != nil {
		return bson.NilObjectID, err
	}
	return chat.ID, nil
}
