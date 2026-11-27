package desktop

import (
	"context"

	"fusedocs/internal/ai"
	"fusedocs/internal/app"
	"fusedocs/internal/model"
)

type AIService struct {
	service         *app.AI
	pickAttachments func() ([]string, error)
}

func NewAIService(service *app.AI, pickAttachments func() ([]string, error)) *AIService {
	return &AIService{service: service, pickAttachments: pickAttachments}
}

func (s *AIService) PickChatAttachments() ([]ai.ChatAttachment, error) {
	paths, err := s.pickAttachments()
	if err != nil {
		return nil, err
	}
	return s.service.PickChatAttachments(paths)
}

func (s *AIService) StageChatAttachmentBytes(filename, dataBase64 string) (ai.ChatAttachment, error) {
	return s.service.StageChatAttachmentBytes(filename, dataBase64)
}

func (s *AIService) ListHarnesses() []ai.Harness       { return s.service.ListHarnesses() }
func (s *AIService) HasOpenRouterKey() bool            { return s.service.HasOpenRouterKey() }
func (s *AIService) SetOpenRouterKey(key string) error { return s.service.SetOpenRouterKey(key) }
func (s *AIService) GetUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	return s.service.GetUsage(ctx)
}
func (s *AIService) ListModels(ctx context.Context, harness string) []ai.Model {
	return s.service.ListModels(ctx, harness)
}
func (s *AIService) StartChat(ctx context.Context, request app.ChatRequest) (string, error) {
	return s.service.StartChat(ctx, request)
}
func (s *AIService) StartInlineAction(ctx context.Context, request app.InlineRequest) (string, error) {
	return s.service.StartInlineAction(ctx, request)
}
func (s *AIService) CancelRun(id string) error        { return s.service.CancelRun(id) }
func (s *AIService) GetRun(id string) (ai.Run, error) { return s.service.GetRun(id) }
func (s *AIService) ApplyInlineAction(ctx context.Context, request app.ApplyInlineRequest) (model.Document, error) {
	return s.service.ApplyInlineAction(ctx, request)
}
