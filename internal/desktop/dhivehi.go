package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/dhivehi"
)

// DhivehiService exposes offline Thaana orthography linting, spell checking,
// and the Radheef/Wiktionary dictionary to Edzet's frontend.
type DhivehiService struct {
	core
	manager  *dhivehi.Manager
	pickPack func(context.Context) (string, error)
}

func NewDhivehiService(gate *CoreGate, manager *dhivehi.Manager, pickPack func(context.Context) (string, error)) *DhivehiService {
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
	name, err := s.pickPack(ctx)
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

func (s *DhivehiService) GetCachedWordAI(ctx context.Context, word, sentence, model string) (*dhivehi.ExplainWordResult, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.manager.GetCachedWordAI(word, sentence, model), nil
}

func (s *DhivehiService) ExplainWordAI(ctx context.Context, req dhivehi.ExplainWordRequest) (dhivehi.ExplainWordResult, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.ExplainWordResult{}, err
	}
	return s.manager.ExplainWordAI(ctx, req)
}

func (s *DhivehiService) ReviewTextAI(ctx context.Context, req dhivehi.ReviewTextRequest) (dhivehi.ReviewTextResult, error) {
	if err := s.check(ctx); err != nil {
		return dhivehi.ReviewTextResult{}, err
	}
	return s.manager.ReviewTextAI(ctx, req)
}

func (s *DhivehiService) CancelAIRun(ctx context.Context, runID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	s.manager.CancelAIRun(runID)
	return nil
}

// dhivehiCompleter runs explicit on-demand Dhivehi AI prompts as silent,
// read-only turns of the AI runner with no skills or vault writes.
type dhivehiCompleter struct{ runner *ai.Runner }

// NewDhivehiCompleter connects internal/dhivehi's on-demand AI methods to
// Edzet's AI runner.
func NewDhivehiCompleter(runner *ai.Runner) dhivehi.TextCompleter {
	return dhivehiCompleter{runner: runner}
}

func (c dhivehiCompleter) Complete(ctx context.Context, target dhivehi.AITarget, system, prompt string) (string, error) {
	if c.runner == nil {
		return "", errors.New("AI runner is unavailable")
	}
	harness := strings.TrimSpace(target.Harness)
	if harness == "" {
		for _, h := range c.runner.ListHarnesses() {
			if h.Available {
				harness = h.ID
				break
			}
		}
		if harness == "" {
			return "", errors.New("No AI provider is available. Configure an AI provider in Settings to use Dhivehi AI tools.")
		}
	}
	// Manual skills mode with nothing selected keeps skills and tools out of the run.
	request := ai.Request{
		Harness:   harness,
		Model:     strings.TrimSpace(target.Model),
		Effort:    strings.TrimSpace(target.Effort),
		Prompt:    system + "\n\n" + prompt,
		SkillMode: ai.SkillModeManual,
	}
	run, err := c.runner.RunSync(ctx, request)
	if err != nil {
		return "", err
	}
	if run.Status != "done" {
		// The runner has already redacted and bounded the provider's error.
		for i := len(run.Events) - 1; i >= 0; i-- {
			if event := run.Events[i]; event.Kind == "status" && event.Text != "" {
				return "", errors.New(event.Text)
			}
		}
		return "", errors.New("The AI run " + run.Status)
	}
	if strings.TrimSpace(run.Text) == "" {
		return "", errors.New("The model returned an empty reply")
	}
	return run.Text, nil
}
