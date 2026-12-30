package ai

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type benchDriver struct {
	block    bool
	fail     string
	started  chan struct{}
	readOnly atomic.Bool
	silent   atomic.Bool
}

func (*benchDriver) ID() string                                  { return "bench-fake" }
func (*benchDriver) Label() string                               { return "Bench Fake" }
func (*benchDriver) Available(context.Context) bool              { return true }
func (*benchDriver) ListModels(context.Context) ([]Model, error) { return nil, nil }

func (d *benchDriver) Run(ctx context.Context, req Request, emit func(Event)) error {
	d.readOnly.Store(req.ReadOnly)
	d.silent.Store(req.Silent)
	emit(Event{Kind: "status", Status: "running"})
	emit(Event{Kind: "response", Text: "partial"})
	if d.block {
		close(d.started)
		<-ctx.Done()
		return ctx.Err()
	}
	if d.fail != "" {
		return errors.New(d.fail)
	}
	emit(Event{Kind: "response", Text: "ޖަވާބު"})
	return nil
}

func TestRunSyncIsSilentAndCapturesTheReply(t *testing.T) {
	t.Parallel()
	var published atomic.Int32
	runner := NewRunner(t.TempDir(), nil, func(Event) { published.Add(1) }, nil)
	ended := make(chan Terminal, 1)
	runner.OnTerminal(func(terminal Terminal) { ended <- terminal })
	driver := &benchDriver{}
	runner.RegisterHarness(driver)

	run, err := runner.RunSync(context.Background(), Request{Harness: "bench-fake", Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "done" || run.Text != "ޖަވާބު" {
		t.Fatalf("run = %+v", run)
	}
	if !driver.readOnly.Load() || !driver.silent.Load() {
		t.Fatal("RunSync must force a silent, read-only run")
	}
	select {
	case terminal := <-ended:
		if terminal.Run.RunID != run.RunID {
			t.Fatalf("terminal = %+v", terminal)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnTerminal did not fire")
	}
	runner.Close()
	if n := published.Load(); n != 0 {
		t.Fatalf("silent run published %d events", n)
	}
}

func TestStartWithoutSilentStillPublishes(t *testing.T) {
	t.Parallel()
	var published atomic.Int32
	runner := NewRunner(t.TempDir(), nil, func(Event) { published.Add(1) }, nil)
	runner.RegisterHarness(&benchDriver{})
	if _, err := runner.Start(Request{Harness: "bench-fake", Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	runner.wg.Wait()
	runner.Close()
	if published.Load() == 0 {
		t.Fatal("normal runs must publish")
	}
}

func TestRunSyncReportsFailure(t *testing.T) {
	t.Parallel()
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	runner.RegisterHarness(&benchDriver{fail: "quota reached"})
	run, err := runner.RunSync(context.Background(), Request{Harness: "bench-fake", Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	last := run.Events[len(run.Events)-1]
	if run.Status != "failed" || last.Text != "quota reached" {
		t.Fatalf("run = %+v", run)
	}
}

func TestRunSyncCancels(t *testing.T) {
	t.Parallel()
	var published atomic.Int32
	runner := NewRunner(t.TempDir(), nil, func(Event) { published.Add(1) }, nil)
	defer runner.Close()
	driver := &benchDriver{block: true, started: make(chan struct{})}
	runner.RegisterHarness(driver)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-driver.started
		cancel()
	}()
	run, err := runner.RunSync(ctx, Request{Harness: "bench-fake", Prompt: "hi"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if run.Status != "cancelled" {
		t.Fatalf("status = %q", run.Status)
	}
	if published.Load() != 0 {
		t.Fatal("silent run published events")
	}
}
