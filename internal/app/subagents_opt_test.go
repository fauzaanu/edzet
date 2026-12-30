package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type timingChildRunner struct {
	mu           sync.Mutex
	harnesses    []ai.Harness
	models       map[string][]ai.Model
	listDelay    time.Duration
	listCalls    atomic.Int64
	listInFlight atomic.Int64
	listMaxConc  atomic.Int64
	imageDelay   time.Duration
	imgInFlight  atomic.Int64
	imgMaxConc   atomic.Int64
	observe      func(ai.Terminal)
	nextID       atomic.Int64
}

func recordMax(maxVal *atomic.Int64, cur int64) {
	for {
		prev := maxVal.Load()
		if cur <= prev || maxVal.CompareAndSwap(prev, cur) {
			return
		}
	}
}

func (r *timingChildRunner) ListHarnesses() []ai.Harness { return r.harnesses }
func (r *timingChildRunner) ListModels(_ context.Context, harness string) []ai.Model {
	r.listCalls.Add(1)
	cur := r.listInFlight.Add(1)
	recordMax(&r.listMaxConc, cur)
	if r.listDelay > 0 {
		time.Sleep(r.listDelay)
	}
	r.listInFlight.Add(-1)
	return r.models[harness]
}
func (r *timingChildRunner) OnTerminal(fn func(ai.Terminal)) { r.observe = fn }
func (r *timingChildRunner) Cancel(string) error             { return nil }
func (r *timingChildRunner) Start(req ai.Request) (string, error) {
	id := fmt.Sprintf("run-%d", r.nextID.Add(1))
	go func() {
		cur := r.imgInFlight.Add(1)
		recordMax(&r.imgMaxConc, cur)
		if r.imageDelay > 0 {
			time.Sleep(r.imageDelay)
		}
		r.imgInFlight.Add(-1)
		if r.observe != nil {
			r.observe(ai.Terminal{
				Run: ai.Run{
					RunID:   id,
					Harness: req.Harness,
					Status:  chat.StatusDone,
					Text:    fmt.Sprintf("![%s](assets/%s.png)", id, id),
				},
			})
		}
	}()
	return id, nil
}

func TestSubagentCapabilitiesParallelAndBatchImagesParallel(t *testing.T) {
	t.Parallel()
	ws, folder, _ := spreadsheetWorkspace(t)
	chats := NewChats(ws, nil)
	runner := &timingChildRunner{
		harnesses: []ai.Harness{
			{ID: "codex", Label: "Codex", Available: true, Image: true},
			{ID: "claude", Label: "Claude Code", Available: true},
			{ID: "antigravity", Label: "Antigravity", Available: true, Image: true},
		},
		models: map[string][]ai.Model{
			"codex":       {{ID: "gpt-5", Label: "GPT-5"}},
			"claude":      {{ID: "opus", Label: "Opus"}},
			"antigravity": {{ID: "gemini-4", Label: "Gemini 4"}},
		},
		listDelay:  80 * time.Millisecond,
		imageDelay: 80 * time.Millisecond,
	}
	subs := NewSubagents(chats, runner, nil)
	subs.prepare = func(_ context.Context, _ chat.Thread, _, prompt string, _ ai.Harness) (ai.Request, error) {
		return ai.Request{Prompt: prompt}, nil
	}

	parent, err := chats.CreateThread(t.Context(), chat.CreateThreadRequest{ProjectID: folder.Workspace.ID, Harness: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	caller := TaskCaller{ThreadID: parent.ID, RunID: "parent-run-1", Delegation: true}

	// 1. Capabilities probes all 3 harnesses in parallel.
	caps, err := subs.Capabilities(t.Context(), caller, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(caps.Harnesses) != 3 {
		t.Fatalf("expected 3 harnesses, got %d", len(caps.Harnesses))
	}
	if got := runner.listMaxConc.Load(); got < 2 {
		t.Fatalf("Capabilities did not probe harnesses in parallel: max concurrent = %d", got)
	}
	if calls := runner.listCalls.Load(); calls != 3 {
		t.Fatalf("expected 3 ListModels calls, got %d", calls)
	}
	// Second Capabilities call for the same parent run reuses s.discovered[caller.RunID].
	if _, err := subs.Capabilities(t.Context(), caller, "opus"); err != nil {
		t.Fatal(err)
	}
	if calls := runner.listCalls.Load(); calls != 3 {
		t.Fatalf("expected 0 extra ListModels calls on cached run, got %d total", calls)
	}

	// 2. Batch image generation runs 6 images with bounded concurrency 3
	// and preserves exact result ordering.
	images := make([]ImageBatchItem, 6)
	for i := range images {
		images[i] = ImageBatchItem{
			Name:   fmt.Sprintf("slide-%d", i+1),
			Prompt: fmt.Sprintf("Illustration %d", i+1),
		}
	}
	status, err := subs.Delegate(t.Context(), caller, DelegateRequest{
		Role:    "image",
		Mode:    chat.ModeWait,
		Title:   "Six slides",
		Harness: "codex",
		Images:  images,
	})
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != chat.StatusDone {
		t.Fatalf("batch status = %+v", status)
	}
	if got := runner.imgMaxConc.Load(); got < 2 || got > maxImageBatchConcurrency {
		t.Fatalf("batch image concurrency = %d, want 2..%d", got, maxImageBatchConcurrency)
	}
	// Verify exact ordering in JSON payload.
	_, rest, ok := strings.Cut(status.Result, "```json\n")
	if !ok {
		t.Fatalf("missing json block in batch result: %q", status.Result)
	}
	jsonText, _, _ := strings.Cut(rest, "\n```")
	var decoded []ImageBatchResult
	if err := json.Unmarshal([]byte(jsonText), &decoded); err != nil {
		t.Fatalf("unmarshal batch results: %v", err)
	}
	if len(decoded) != 6 {
		t.Fatalf("expected 6 results, got %d", len(decoded))
	}
	for i, item := range decoded {
		want := fmt.Sprintf("slide-%d", i+1)
		if item.Name != want || item.Error != "" || item.Path == "" {
			t.Fatalf("result[%d] = %+v, want name %q with no error", i, item, want)
		}
	}
}
