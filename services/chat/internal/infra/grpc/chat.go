package grpc

import (
	"context"
	"errors"
	"log/slog"

	"1MRPS/services/chat/internal/idempotency"
	repo "1MRPS/services/chat/internal/infra/repository"
	"1MRPS/services/chat/internal/service"
	pb "1MRPS/shared/proto/chat"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ChatHandler struct {
	pb.UnimplementedChatServiceServer
	service *service.ChatService
}

func CreateChatHandler(chatService *service.ChatService) *ChatHandler {
	return &ChatHandler{service: chatService}
}

func (h *ChatHandler) CreateChat(ctx context.Context, req *pb.CreateChatRequest) (*pb.CreateChatResponse, error) {
	chatID, err := h.service.CreateChat(ctx, idempotency.ResourceID(ctx), req.GetUserId().GetUserId(), req.GetInvitedUserIds())
	if errors.Is(err, service.ErrInvalidInput) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err != nil {
		slog.Error("create chat", "err", err)
		return nil, status.Error(codes.Internal, "could not create chat")
	}
	return &pb.CreateChatResponse{Status: true, ChatId: chatID.Hex()}, nil
}

func (h *ChatHandler) SendMessage(ctx context.Context, req *pb.SendMessageRequest) (*pb.SendMessageResponse, error) {
	saved, err := h.service.SendMessage(ctx, idempotency.ResourceID(ctx), req.GetUserId().GetUserId(), req.GetMessage().GetChatId(), req.GetMessage().GetMessage())
	if errors.Is(err, service.ErrInvalidInput) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if errors.Is(err, repo.ErrChatNotFound) {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	if err != nil {
		slog.Error("send message", "err", err)
		return nil, status.Error(codes.Internal, "could not send message")
	}
	return &pb.SendMessageResponse{Status: true, Message: toChatMessage(saved)}, nil
}

func (h *ChatHandler) GetChat(ctx context.Context, req *pb.GetChatRequest) (*pb.GetChatResponse, error) {
	messages, err := h.service.GetChat(ctx, req.GetUserId().GetUserId(), req.GetChatId())
	if errors.Is(err, service.ErrInvalidInput) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if errors.Is(err, repo.ErrChatNotFound) {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	if err != nil {
		slog.Error("get chat", "err", err)
		return nil, status.Error(codes.Internal, "could not get chat")
	}

	res := &pb.GetChatResponse{}
	for _, m := range messages {
		res.Messages = append(res.Messages, toChatMessage(m))
	}
	return res, nil
}

func toChatMessage(m repo.Message) *pb.ChatMessage {
	return &pb.ChatMessage{
		Id:     m.ID.Hex(),
		From:   m.From.Hex(),
		Text:   m.Text,
		At:     timestamppb.New(m.At),
		Status: m.Status,
	}
}
