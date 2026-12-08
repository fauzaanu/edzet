package ai

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
)

type stubHarness struct {
	id        string
	label     string
	available bool
	models    []Model
	reply     string
}

func (s *stubHarness) ID() string                     { return s.id }
func (s *stubHarness) Label() string                  { return s.label }
func (s *stubHarness) Available(context.Context) bool { return s.available }
func (s *stubHarness) ListModels(context.Context) ([]Model, error) {
	return append([]Model(nil), s.models...), nil
}
func (s *stubHarness) Run(_ context.Context, req Request, emit func(Event)) error {
	emit(Event{Kind: "delta", Text: s.reply + ":" + req.Prompt})
	return nil
}

func TestHarnessRegistryAndRunnerDispatch(t *testing.T) {
	events := make(chan Event, 16)
	runner := NewRunner(t.TempDir(), nil, func(e Event) { events <- e }, nil)
	defer runner.Close()

	// Built-in harnesses are registered by default.
	ids := runner.Registry().IDs()
	for _, want := range []string{"codex", "claude", "antigravity", "openrouter"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("Registry().IDs() missing %q: %v", want, ids)
		}
	}

	custom := &stubHarness{
		id:        "local-llm",
		label:     "Local LLM",
		available: true,
		models:    []Model{{ID: "qwen3", Label: "Qwen 3"}},
		reply:     "ok",
	}
	runner.RegisterHarness(custom)

	// Listed in ListHarnesses and ListModels.
	found := false
	for _, h := range runner.ListHarnesses() {
		if h.ID == "local-llm" && h.Label == "Local LLM" && h.Available {
			found = true
		}
	}
	if !found {
		t.Fatalf("custom harness not listed in ListHarnesses(): %+v", runner.ListHarnesses())
	}
	models := runner.ListModels(context.Background(), "local-llm")
	if len(models) != 1 || models[0].ID != "qwen3" {
		t.Fatalf("ListModels(local-llm) = %+v", models)
	}

	// Dispatched through Runner.Start.
	runID, err := runner.Start(Request{
		Harness: "local-llm",
		Model:   "qwen3",
		Prompt:  "hello",
	})
	if err != nil {
		t.Fatalf("Start(local-llm): %v", err)
	}
	deadline := time.After(3 * time.Second)
	var gotText string
	for {
		select {
		case ev := <-events:
			if ev.RunID != runID {
				continue
			}
			if ev.Kind == "delta" {
				gotText += ev.Text
			}
			if ev.Kind == "status" && ev.Status == "done" {
				if gotText != "ok:hello" {
					t.Fatalf("reply = %q, want ok:hello", gotText)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for custom harness run")
		}
	}
}

func TestInlinePromptWithOptions(t *testing.T) {
	ctx := WritingContext{
		Style: &model.StyleProfile{
			Name:         "Official",
			Register:     model.RegisterFormal,
			Instructions: "Keep sentences crisp.",
		},
		Skills: []SkillSummary{{Name: "dhivehi-thaana", Description: "Thaana orthography"}},
	}

	got := InlinePromptWithOptions(ctx, "plugin:summarizer", "Dhivehi", "3 bullets", "Long paragraph here.", InlinePromptOptions{
		CustomSystemHint: "Focus on executive clarity.",
		CustomPrompt:     "Summarize the following text into concise bullet points.",
	})

	for _, want := range []string{
		"You are the Edzet writing assistant.",
		"Focus on executive clarity.",
		"Active style: Official (މާތް) — Keep sentences crisp.",
		"- dhivehi-thaana: Thaana orthography",
		"Summarize the following text into concise bullet points.",
		"Instructions: 3 bullets",
		"Target language: Dhivehi",
		"Source text:\nLong paragraph here.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("InlinePromptWithOptions missing %q in:\n%s", want, got)
		}
	}
}
