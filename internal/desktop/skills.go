package desktop

import (
	"context"

	"edzet/internal/skills"
)

// SkillsService exposes Agent Skills (SKILL.md / skills.md) management to the desktop webview.
type SkillsService struct {
	core
	skills *skills.Manager
}

func NewSkillsService(gate *CoreGate, manager *skills.Manager) *SkillsService {
	return &SkillsService{core: core{gate}, skills: manager}
}

func (s *SkillsService) ListSkills(ctx context.Context) ([]skills.Skill, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.skills.List()
}

func (s *SkillsService) GetSkill(ctx context.Context, name string) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.Get(name)
}

func (s *SkillsService) ToggleSkill(ctx context.Context, name string, enabled bool) (skills.Skill, error) {
	if err := s.check(ctx); err != nil {
		return skills.Skill{}, err
	}
	return s.skills.Toggle(name, enabled)
}

func (s *SkillsService) CreateSkill(ctx context.Context, name, description, body, raw string) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.Create(skills.CreateInput{
		Name:        name,
		Description: description,
		Body:        body,
		Raw:         raw,
	})
}

func (s *SkillsService) UpdateSkill(ctx context.Context, name, description, body, raw string) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.Update(skills.UpdateInput{
		Name:        name,
		Description: description,
		Body:        body,
		Raw:         raw,
	})
}

func (s *SkillsService) DeleteSkill(ctx context.Context, name string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.skills.Delete(name)
}

func (s *SkillsService) ReloadSkills(ctx context.Context) ([]skills.Skill, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.skills.Reload()
}
