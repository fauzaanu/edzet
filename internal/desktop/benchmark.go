package desktop

import (
	"context"
	"errors"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/benchmark"
)

// BenchmarkService is dv-bench for Edzet's own frontend. Runs spend the
// writer's AI quota, so only the core bundle can start them.
type BenchmarkService struct {
	core
	manager *benchmark.Manager
	// pickImage opens a native file dialog and returns "" when cancelled.
	pickImage func() (string, error)
}

func NewBenchmarkService(gate *CoreGate, manager *benchmark.Manager, pickImage func() (string, error)) *BenchmarkService {
	return &BenchmarkService{core: core{gate}, manager: manager, pickImage: pickImage}
}

func (s *BenchmarkService) ListCustomOCR(ctx context.Context) ([]benchmark.CustomOCRItem, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.manager.ListCustomOCR()
}

func (s *BenchmarkService) AddCustomOCR(ctx context.Context, in benchmark.AddCustomOCRInput) (benchmark.CustomOCRItem, error) {
	if err := s.check(ctx); err != nil {
		return benchmark.CustomOCRItem{}, err
	}
	return s.manager.AddCustomOCR(in)
}

func (s *BenchmarkService) DeleteCustomOCR(ctx context.Context, id string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.manager.DeleteCustomOCR(id)
}

// PickOCRImage lets the writer choose a test image. The result is empty when
// the dialog is cancelled.
func (s *BenchmarkService) PickOCRImage(ctx context.Context) (benchmark.PickedImage, error) {
	if err := s.check(ctx); err != nil {
		return benchmark.PickedImage{}, err
	}
	if s.pickImage == nil {
		return benchmark.PickedImage{}, errors.New("The file picker is unavailable")
	}
	name, err := s.pickImage()
	if err != nil || name == "" {
		return benchmark.PickedImage{}, err
	}
	return benchmark.ReadImageFile(name)
}

func (s *BenchmarkService) GetCatalog(ctx context.Context) (benchmark.Catalog, error) {
	if err := s.check(ctx); err != nil {
		return benchmark.Catalog{}, err
	}
	return s.manager.Catalog(), nil
}

func (s *BenchmarkService) DownloadFenvaru(ctx context.Context) (benchmark.DatasetStatus, error) {
	if err := s.check(ctx); err != nil {
		return benchmark.DatasetStatus{}, err
	}
	return s.manager.DownloadFenvaru(ctx)
}

func (s *BenchmarkService) StartRun(ctx context.Context, cfg benchmark.RunConfig) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.manager.StartRun(ctx, cfg)
}

func (s *BenchmarkService) ResumeRun(ctx context.Context, runID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.manager.ResumeRun(runID)
}

func (s *BenchmarkService) CancelRun(ctx context.Context, runID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.manager.CancelRun(runID)
}

func (s *BenchmarkService) ListRuns(ctx context.Context) ([]benchmark.RunSummary, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.manager.ListRuns()
}

func (s *BenchmarkService) GetRun(ctx context.Context, runID string) (benchmark.RunDetail, error) {
	if err := s.check(ctx); err != nil {
		return benchmark.RunDetail{}, err
	}
	return s.manager.GetRun(runID)
}

func (s *BenchmarkService) DeleteRun(ctx context.Context, runID string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.manager.DeleteRun(runID)
}

func (s *BenchmarkService) SubmitArenaVote(ctx context.Context, runID, pairID, winner string) (benchmark.RunDetail, error) {
	if err := s.check(ctx); err != nil {
		return benchmark.RunDetail{}, err
	}
	return s.manager.SubmitArenaVote(runID, pairID, benchmark.ArenaVote(winner))
}

// benchmarkExecutor runs benchmark prompts as silent, read-only turns of the
// AI runner.
type benchmarkExecutor struct{ runner *ai.Runner }

// NewBenchmarkExecutor connects dv-bench to the AI runner.
func NewBenchmarkExecutor(runner *ai.Runner) benchmark.PromptExecutor {
	return benchmarkExecutor{runner}
}

func (e benchmarkExecutor) RunPrompt(ctx context.Context, req benchmark.PromptRequest) (benchmark.PromptResponse, error) {
	var none benchmark.PromptResponse
	// Manual skills mode with nothing selected keeps skills out of the run.
	request := ai.Request{
		Harness: req.Harness, Model: req.Model, Effort: req.Effort, Dir: req.Dir,
		Prompt: req.System + "\n\n" + req.Prompt, SkillMode: ai.SkillModeManual,
	}
	if req.ImageBase64 != "" {
		attachment, err := e.runner.StageAttachmentBytes(req.ImageName, req.ImageBase64)
		if err != nil {
			return none, err
		}
		request.Attachments = []ai.ChatAttachment{attachment}
	}
	run, err := e.runner.RunSync(ctx, request)
	if err != nil {
		return none, err
	}
	if run.Status != "done" {
		// The runner has already redacted and bounded the provider's error.
		for i := len(run.Events) - 1; i >= 0; i-- {
			if event := run.Events[i]; event.Kind == "status" && event.Text != "" {
				return none, errors.New(event.Text)
			}
		}
		return none, errors.New("The AI run " + run.Status)
	}
	if strings.TrimSpace(run.Text) == "" {
		return none, errors.New("The model returned an empty reply")
	}
	return benchmark.PromptResponse{Text: run.Text}, nil
}

func (e benchmarkExecutor) ListHarnesses() []benchmark.HarnessInfo {
	var out []benchmark.HarnessInfo
	for _, h := range e.runner.ListHarnesses() {
		out = append(out, benchmark.HarnessInfo{ID: h.ID, Label: h.Label, Available: h.Available})
	}
	return out
}

func (e benchmarkExecutor) ListModels(ctx context.Context, harness string) []benchmark.ModelInfo {
	var out []benchmark.ModelInfo
	for _, m := range e.runner.ListModels(ctx, harness) {
		if !m.ImageOnly {
			out = append(out, benchmark.ModelInfo{ID: m.ID, Label: m.Label, Efforts: m.Efforts})
		}
	}
	return out
}
