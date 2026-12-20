package desktop

import (
	"context"

	"edzet/internal/skills"
)

// SkillsService exposes Agent Skills (SKILL.md / skills.md) management to the desktop webview.
type SkillsService struct {
	core
	skills *skills.Manager
	market *skills.Marketplace
}

func NewSkillsService(gate *CoreGate, manager *skills.Manager) *SkillsService {
	return &SkillsService{core: core{gate}, skills: manager, market: skills.NewMarketplace(manager)}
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

func (s *SkillsService) CreateSkill(ctx context.Context, input skills.CreateInput) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.Create(input)
}

func (s *SkillsService) UpdateSkill(ctx context.Context, input skills.UpdateInput) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.Update(input)
}

func (s *SkillsService) ListSkillFiles(ctx context.Context, name string) ([]skills.SkillFile, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.skills.ListSkillFiles(name)
}

func (s *SkillsService) ReadSkillFile(ctx context.Context, name, relPath string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.skills.ReadSkillFile(name, relPath)
}

func (s *SkillsService) WriteSkillFile(ctx context.Context, name, relPath, content string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.skills.WriteSkillFile(name, relPath, content)
}

func (s *SkillsService) DeleteSkillFile(ctx context.Context, name, relPath string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.skills.DeleteSkillFile(name, relPath)
}

func (s *SkillsService) ForkSkill(ctx context.Context, sourceName, newName string) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.ForkSkill(sourceName, newName)
}

func (s *SkillsService) DocumentSkillDraft(ctx context.Context, input skills.DocumentInput) (skills.CreateInput, error) {
	if err := s.check(ctx); err != nil {
		return skills.CreateInput{}, err
	}
	return skills.DocumentSkillDraft(input), nil
}

func (s *SkillsService) SaveDocumentAsSkill(ctx context.Context, input skills.DocumentInput) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.skills.SaveDocumentAsSkill(input)
}

func (s *SkillsService) ListSkillRegistries(ctx context.Context) ([]skills.Registry, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.market.ListSkillRegistries()
}

func (s *SkillsService) AddSkillRegistry(ctx context.Context, repoSpec, label string) (skills.Registry, error) {
	if err := s.check(ctx); err != nil {
		return skills.Registry{}, err
	}
	return s.market.AddSkillRegistry(repoSpec, label)
}

func (s *SkillsService) RemoveSkillRegistry(ctx context.Context, id string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.market.RemoveSkillRegistry(id)
}

func (s *SkillsService) BrowseSkillRegistry(ctx context.Context, registryIDOrRepo, query string, refresh bool) (skills.Catalog, error) {
	if err := s.check(ctx); err != nil {
		return skills.Catalog{}, err
	}
	return s.market.BrowseSkillRegistry(ctx, registryIDOrRepo, query, refresh)
}

func (s *SkillsService) PreviewRemoteSkill(ctx context.Context, repo, ref, path string) (skills.RemotePreview, error) {
	if err := s.check(ctx); err != nil {
		return skills.RemotePreview{}, err
	}
	return s.market.PreviewRemoteSkill(ctx, repo, ref, path)
}

func (s *SkillsService) ReadRemoteSkillFile(ctx context.Context, repo, ref, path, relPath string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.market.ReadRemoteSkillFile(ctx, repo, ref, path, relPath)
}

func (s *SkillsService) InstallRemoteSkill(ctx context.Context, repo, ref, path string, overwrite bool) (skills.SkillDetail, error) {
	if err := s.check(ctx); err != nil {
		return skills.SkillDetail{}, err
	}
	return s.market.InstallRemoteSkill(ctx, repo, ref, path, overwrite)
}
