package desktop

import (
	"context"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/model"
)

type AIService struct {
	core
	service         *app.AI
	pickAttachments func(context.Context) ([]string, error)
}

func NewAIService(gate *CoreGate, service *app.AI, pickAttachments func(context.Context) ([]string, error)) *AIService {
	return &AIService{core: core{gate}, service: service, pickAttachments: pickAttachments}
}

func (s *AIService) PickChatAttachments(ctx context.Context) ([]ai.ChatAttachment, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if s.pickAttachments == nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "attachment picker is unavailable"}
	}
	paths, err := s.pickAttachments(ctx)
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

func (s *AIService) RefreshHarnesses(ctx context.Context) []ai.Harness {
	if err := s.check(ctx); err != nil {
		return nil
	}
	return s.service.RefreshHarnesses()
}

func (s *AIService) GetUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.service.GetUsage(ctx)
}

func (s *AIService) RefreshUsage(ctx context.Context) ([]ai.HarnessUsage, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.service.RefreshUsage(ctx)
}

func (s *AIService) ListModels(ctx context.Context, harness string) []ai.Model {
	if err := s.check(ctx); err != nil {
		return nil
	}
	return s.service.ListModels(ctx, harness)
}

func (s *AIService) RefreshModels(ctx context.Context, harness string) []ai.Model {
	if err := s.check(ctx); err != nil {
		return nil
	}
	return s.service.RefreshModels(ctx, harness)
}

func (s *AIService) StartChat(ctx context.Context, request app.ChatRequest) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.service.StartChat(ctx, request)
}

func (s *AIService) SteerChat(ctx context.Context, request app.ChatRequest) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.service.SteerChat(ctx, request)
}

func (s *AIService) ListSchedules(ctx context.Context, request chat.ListSchedulesRequest) ([]chat.Schedule, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.service.ListSchedules(ctx, request)
}

func (s *AIService) CreateSchedule(ctx context.Context, request chat.CreateScheduleRequest) (chat.Schedule, error) {
	if err := s.check(ctx); err != nil {
		return chat.Schedule{}, err
	}
	return s.service.CreateSchedule(ctx, request)
}

func (s *AIService) UpdateSchedule(ctx context.Context, id string, request chat.UpdateScheduleRequest) (chat.Schedule, error) {
	if err := s.check(ctx); err != nil {
		return chat.Schedule{}, err
	}
	return s.service.UpdateSchedule(ctx, id, request)
}

func (s *AIService) SetSchedulePaused(ctx context.Context, id string, paused bool) (chat.Schedule, error) {
	if err := s.check(ctx); err != nil {
		return chat.Schedule{}, err
	}
	return s.service.SetSchedulePaused(ctx, id, paused)
}

func (s *AIService) DeleteSchedule(ctx context.Context, id string) (bool, error) {
	if err := s.check(ctx); err != nil {
		return false, err
	}
	return s.service.DeleteSchedule(ctx, id)
}

func (s *AIService) RunScheduleNow(ctx context.Context, id string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.service.RunScheduleNow(ctx, id)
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
