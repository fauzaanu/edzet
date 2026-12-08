package desktop

import (
	"context"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
)

type AIService struct {
	core
	service         *app.AI
	pickAttachments func() ([]string, error)
}

func NewAIService(gate *CoreGate, service *app.AI, pickAttachments func() ([]string, error)) *AIService {
	return &AIService{core: core{gate}, service: service, pickAttachments: pickAttachments}
}

func (s *AIService) PickChatAttachments(ctx context.Context) ([]ai.ChatAttachment, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	paths, err := s.pickAttachments()
	if err != nil {
		return nil, err
	}
	return s.service.PickChatAttachments(paths)
}

func (s *AIService) StageChatAttachmentBytes(ctx context.Context, filename, dataBase64 string) (ai.ChatAttachment, error) {
	if err := s.check(ctx); err != nil {
		return ai.ChatAttachment{}, err
	}
	return s.service.StageChatAttachmentBytes(filename, dataBase64)
}

func (s *AIService) ListHarnesses(ctx context.Context) []ai.Harness {
	if err := s.check(ctx); err != nil {
		return nil
	}
	return s.service.ListHarnesses()
}

func (s *AIService) HasOpenRouterKey(ctx context.Context) bool {
	if err := s.check(ctx); err != nil {
		return false
	}
	return s.service.HasOpenRouterKey()
}

func (s *AIService) SetOpenRouterKey(ctx context.Context, key string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.service.SetOpenRouterKey(key)
}

func (s *AIService) GetUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.service.GetUsage(ctx)
}

func (s *AIService) ListModels(ctx context.Context, harness string) []ai.Model {
	if err := s.check(ctx); err != nil {
		return nil
	}
	return s.service.ListModels(ctx, harness)
}

func (s *AIService) StartChat(ctx context.Context, request app.ChatRequest) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.service.StartChat(ctx, request)
}

func (s *AIService) StartInlineAction(ctx context.Context, request app.InlineRequest) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.service.StartInlineAction(ctx, request)
}

func (s *AIService) CancelRun(ctx context.Context, id string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.service.CancelRun(id)
}

func (s *AIService) GetRun(ctx context.Context, id string) (ai.Run, error) {
	if err := s.check(ctx); err != nil {
		return ai.Run{}, err
	}
	return s.service.GetRun(id)
}

func (s *AIService) ApplyInlineAction(ctx context.Context, request app.ApplyInlineRequest) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.service.ApplyInlineAction(ctx, request)
}
