package grpc

import (
	"context"
	"errors"
	"log/slog"

	"1MRPS/services/chat/internal/service"
	pb "1MRPS/shared/proto/chat"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ChatHandler struct {
	pb.UnimplementedChatServiceServer
	service *service.ChatService
}

func CreateChatHandler(chatService *service.ChatService) *ChatHandler {
	return &ChatHandler{service: chatService}
}

func (h *ChatHandler) CreateChat(ctx context.Context, req *pb.CreateChatRequest) (*pb.CreateChatResponse, error) {
	_, err := h.service.CreateChat(ctx, req.GetUserId().GetUserId(), req.GetInvitedUserIds())
	if errors.Is(err, service.ErrInvalidInput) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err != nil {
		slog.Error("create chat", "err", err)
		return nil, status.Error(codes.Internal, "could not create chat")
	}
	return &pb.CreateChatResponse{Status: true}, nil
}
