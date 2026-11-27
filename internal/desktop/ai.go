package desktop

import (
	"context"

	"dives/internal/ai"
	"dives/internal/app"
	"dives/internal/model"
)

type AIService struct{ service *app.AI }

func NewAIService(service *app.AI) *AIService { return &AIService{service: service} }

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
