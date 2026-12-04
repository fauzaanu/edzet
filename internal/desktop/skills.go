package desktop

import "fusedocs/internal/skills"

// SkillsService exposes Agent Skills (SKILL.md / skills.md) management to the desktop webview.
type SkillsService struct {
	skills *skills.Manager
}

func NewSkillsService(manager *skills.Manager) *SkillsService {
	return &SkillsService{skills: manager}
}

func (s *SkillsService) ListSkills() ([]skills.Skill, error) {
	return s.skills.List()
}

func (s *SkillsService) GetSkill(name string) (skills.SkillDetail, error) {
	return s.skills.Get(name)
}

func (s *SkillsService) ToggleSkill(name string, enabled bool) (skills.Skill, error) {
	return s.skills.Toggle(name, enabled)
}

func (s *SkillsService) CreateSkill(name, description, body, raw string) (skills.SkillDetail, error) {
	return s.skills.Create(skills.CreateInput{
		Name:        name,
		Description: description,
		Body:        body,
		Raw:         raw,
	})
}

func (s *SkillsService) UpdateSkill(name, description, body, raw string) (skills.SkillDetail, error) {
	return s.skills.Update(skills.UpdateInput{
		Name:        name,
		Description: description,
		Body:        body,
		Raw:         raw,
	})
}

func (s *SkillsService) DeleteSkill(name string) error {
	return s.skills.Delete(name)
}

func (s *SkillsService) ReloadSkills() ([]skills.Skill, error) {
	return s.skills.Reload()
}
