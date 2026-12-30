package ai

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamIncrementalRedactionSplitSecret(t *testing.T) {
	t.Parallel()
	const token = "edzet-bearer-0123456789abcdef0123456789abcdef0123456789abcdef01"
	const secret = "sk-or-v1-secret-9876543210fedcba"
	var emitted []Event
	s := newStream("openrouter", token, func(e Event) {
		emitted = append(emitted, e)
	})
	s.redact = TextRedactor(secret, token)
	s.holdSecrets = []string{secret}

	// Stream > 4 KiB so compaction runs multiple times, with secrets split across
	// delta boundaries AND across compaction windows.
	chunk := strings.Repeat("Normal streaming prose line.\n", 20)
	s.updateReply("", chunk)
	s.updateReply("", "prefix "+secret[:11])
	s.updateReply("", secret[11:]+" middle ")
	s.updateReply("", chunk)
	s.updateReply("", "Bearer "+token[:18])
	s.updateReply("", token[18:]+" tail\n")
	s.updateReply("", "api_key=")
	s.updateReply("", `"`+secret+`" end.`)
	s.flush()

	for _, ev := range emitted {
		if strings.Contains(ev.Text, secret[:11]) || strings.Contains(ev.Text, token[:18]) {
			t.Fatalf("secret leaked in streamed event: %q", ev.Text)
		}
	}
	final := emitted[len(emitted)-1].Text
	if !strings.Contains(final, "prefix [redacted] middle") {
		t.Fatalf("final reply missing redacted secret: %q", final)
	}
	if !strings.Contains(final, "Bearer [redacted] tail") {
		t.Fatalf("final reply missing redacted bearer: %q", final)
	}
	if !strings.Contains(final, "api_key=[redacted] end.") {
		t.Fatalf("final reply missing redacted inline secret: %q", final)
	}
}

type countModelDriver struct {
	id    string
	calls atomic.Int64
	delay time.Duration
}

func (d *countModelDriver) ID() string                    { return d.id }
func (d *countModelDriver) Label() string                 { return d.id }
func (d *countModelDriver) Available(context.Context) bool { return true }
func (d *countModelDriver) ListModels(context.Context) ([]Model, error) {
	d.calls.Add(1)
	if d.delay > 0 {
		time.Sleep(d.delay)
	}
	return []Model{{Label: "Default"}, {ID: "m1", Label: "M1"}}, nil
}
func (d *countModelDriver) Run(_ context.Context, _ Request, emit func(Event)) error {
	emit(Event{Kind: "response", Text: "ok"})
	return nil
}

func TestRunnerListModelsTTLSingleflight(t *testing.T) {
	t.Parallel()
	r := NewRunner(t.TempDir(), nil, nil, nil)
	defer r.Close()
	d := &countModelDriver{id: "fast-custom", delay: 40 * time.Millisecond}
	r.RegisterHarness(d)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			models := r.ListModels(t.Context(), "fast-custom")
			if len(models) != 2 || models[1].ID != "m1" {
				t.Errorf("unexpected models: %+v", models)
			}
		}()
	}
	wg.Wait()
	if got := d.calls.Load(); got != 1 {
		t.Fatalf("expected 1 singleflight ListModels call, got %d", got)
	}
	// Second call within TTL hits cache.
	_ = r.ListModels(t.Context(), "fast-custom")
	if got := d.calls.Load(); got != 1 {
		t.Fatalf("expected cache hit, got %d calls", got)
	}
	// Explicit RefreshModels bypasses TTL.
	_ = r.RefreshModels(t.Context(), "fast-custom")
	if got := d.calls.Load(); got != 2 {
		t.Fatalf("expected RefreshModels to re-fetch, got %d calls", got)
	}
}

func TestRunnerRunsBoundedEviction(t *testing.T) {
	t.Parallel()
	r := NewRunner(t.TempDir(), nil, nil, nil)
	defer r.Close()
	d := &countModelDriver{id: "evict-drv"}
	r.RegisterHarness(d)

	// RunSync runs must be evicted immediately.
	for range 20 {
		run, err := r.RunSync(t.Context(), Request{Harness: "evict-drv", Prompt: "hi"})
		if err != nil || run.Status != "done" {
			t.Fatalf("RunSync: %+v %v", run, err)
		}
	}
	r.mu.Lock()
	afterSync := len(r.runs)
	r.mu.Unlock()
	if afterSync != 0 {
		t.Fatalf("expected 0 retained RunSync runs, got %d", afterSync)
	}

	// Normal runs must be capped at maxCompletedRuns.
	total := maxCompletedRuns + 30
	ids := make([]string, 0, total)
	for range total {
		id, err := r.Start(Request{Harness: "evict-drv", Prompt: "hi"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		r.mu.Lock()
		state := r.runs[id]
		r.mu.Unlock()
		if state != nil {
			<-state.done
		}
	}
	r.mu.Lock()
	retained := len(r.runs)
	r.mu.Unlock()
	if retained > maxCompletedRuns {
		t.Fatalf("expected <= %d retained runs, got %d", maxCompletedRuns, retained)
	}
}

func BenchmarkStreamReply64KB(b *testing.B) {
	const token = "edzet-bearer-0123456789abcdef0123456789abcdef0123456789abcdef01"
	const secret = "sk-or-v1-secret-9876543210fedcba"
	delta := "0123456789abcde\n" // 16 bytes
	redact := TextRedactor(secret, token)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s := newStream("openrouter", token, func(Event) {})
		s.redact = redact
		s.holdSecrets = []string{secret}
		for range 4000 {
			s.updateReply("", delta)
		}
		s.flush()
	}
}

func BenchmarkRedactArguments200KB(b *testing.B) {
	raw, _ := json.Marshal(map[string]any{
		"id":      "doc-123",
		"version": 4,
		"body":    strings.Repeat("The quick brown fox jumps over the lazy dog.\n", 4500),
	})
	redact := TextRedactor("sk-or-v1-secret-9876543210fedcba")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = RedactArguments(raw, redact)
	}
}

func BenchmarkPluginProviderRedactor(b *testing.B) {
	r := NewRunner(b.TempDir(), nil, nil, nil)
	defer r.Close()
	var ver atomic.Uint64
	ver.Store(1)
	r.SetProviderHost(nil, func(string) []string { return []string{"sk-or-v1-0123456789abcdef0123456789abcdef"} })
	r.SetProviderSecretsVersion(ver.Load)
	redact := r.redactorFor("openrouter", "tok-0123456789abcdef")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = redact("hello world no secrets here")
	}
}
