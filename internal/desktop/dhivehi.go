package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"

	"edzet/internal/dhivehi"
)

// DhivehiService exposes offline Thaana orthography linting, spell checking,
// and the Radheef/Wiktionary dictionary to Edzet's frontend.
type DhivehiService struct {
	core
	manager  *dhivehi.Manager
	pickPack func() (string, error)
}

func NewDhivehiService(gate *CoreGate, manager *dhivehi.Manager, pickPack func() (string, error)) *DhivehiService {
	return &DhivehiService{core: core{gate}, manager: manager, pickPack: pickPack}
}

func (s *DhivehiService) GetStatus(ctx context.Context, projectID string) (dhivehi.Status, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.Status{}, err
	}
	return s.manager.Status(projectID), nil
}

func (s *DhivehiService) DownloadRadheef(ctx context.Context) (dhivehi.Status, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.Status{}, err
	}
	return s.manager.DownloadRadheef(ctx)
}

func (s *DhivehiService) DownloadWiktionary(ctx context.Context) (dhivehi.Status, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.Status{}, err
	}
	return s.manager.DownloadWiktionary(ctx)
}

func (s *DhivehiService) DeleteDataset(ctx context.Context, id string) (dhivehi.Status, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.Status{}, err
	}
	return s.manager.DeleteDataset(ctx, id)
}

func (s *DhivehiService) PickAndImportPack(ctx context.Context) (dhivehi.Status, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.Status{}, err
	}
	if s.pickPack == nil {
		return dhivehi.Status{}, errors.New("The file picker is unavailable")
	}
	name, err := s.pickPack()
	if err != nil {
		return dhivehi.Status{}, err
	}
	if name == "" {
		return s.manager.Status(""), nil
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return dhivehi.Status{}, err
	}
	return s.manager.ImportPack(ctx, filepath.Base(name), data)
}

func (s *DhivehiService) ImportPackBytes(ctx context.Context, filename, dataBase64 string) (dhivehi.Status, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.Status{}, err
	}
	if len(dataBase64) > 48<<20 {
		return dhivehi.Status{}, errors.New("pack file exceeds 32 MiB limit")
	}
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return dhivehi.Status{}, errors.New("invalid base64 pack data")
	}
	return s.manager.ImportPack(ctx, filename, data)
}

func (s *DhivehiService) LookupWord(ctx context.Context, word, projectID string) (dhivehi.LookupResult, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.LookupResult{}, err
	}
	return s.manager.LookupWord(ctx, word, projectID)
}

func (s *DhivehiService) SearchDictionary(ctx context.Context, query, projectID string, limit int) ([]dhivehi.Entry, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	entries, _, err := s.manager.Search(ctx, query, projectID, limit)
	return entries, err
}

func (s *DhivehiService) CheckText(ctx context.Context, text, projectID string, opts dhivehi.CheckOptions) (dhivehi.CheckResult, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.CheckResult{}, err
	}
	return s.manager.CheckText(ctx, text, projectID, opts)
}

func (s *DhivehiService) ListCustomWords(ctx context.Context, scope, projectID string) ([]dhivehi.CustomWord, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.manager.ListCustomWords(scope, projectID)
}

func (s *DhivehiService) AddCustomWord(ctx context.Context, scope, projectID, word, definition, note string) (dhivehi.CustomWord, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.CustomWord{}, err
	}
	return s.manager.AddCustomWord(scope, projectID, word, definition, note)
}

func (s *DhivehiService) RemoveCustomWord(ctx context.Context, scope, projectID, word string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.manager.RemoveCustomWord(scope, projectID, word)
}
