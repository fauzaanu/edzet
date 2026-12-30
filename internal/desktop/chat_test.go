package desktop

import (
	"context"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/store"
)

type holdSubagentDriver struct {
	id      string
	started chan struct{}
}

func (d *holdSubagentDriver) ID() string                     { return d.id }
func (d *holdSubagentDriver) Label() string                  { return "Hold" }
func (d *holdSubagentDriver) Available(context.Context) bool { return true }
func (d *holdSubagentDriver) ListModels(context.Context) ([]ai.Model, error) {
	return nil, nil
}
func (d *holdSubagentDriver) Run(ctx context.Context, _ ai.Request, emit func(ai.Event)) error {
	emit(ai.Event{Kind: "status", Status: "running"})
	select {
	case d.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestChatServiceCancelSubagentAndGate(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ws := app.NewWorkspace(db, nil)
	vaultDir := t.TempDir()
	folder, err := ws.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}

	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	driver := &holdSubagentDriver{id: "holdsub", started: make(chan struct{}, 1)}
	runner.RegisterHarness(driver)

	events := make(chan chat.SubagentChanged, 32)
	chats := app.NewChats(ws, nil)
	subs := app.NewSubagents(chats, runner, func(ev chat.SubagentChanged) {
		events <- ev
	})
	aiSvc := app.NewAI(ws, runner)
	aiSvc.SetChats(chats, subs)

	thread, err := chats.CreateThread(ctx, chat.CreateThreadRequest{
		ProjectID: folder.Workspace.ID,
		Harness:   "holdsub",
	})
	if err != nil {
		t.Fatal(err)
	}
	status, err := subs.Delegate(ctx, app.TaskCaller{
		ThreadID:   thread.ID,
		RunID:      "parent-run",
		Delegation: true,
	}, app.DelegateRequest{
		Task:    "Hold until cancelled",
		Title:   "Hold subagent",
		Harness: "holdsub",
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-driver.started:
	case <-time.After(3 * time.Second):
		t.Fatal("subagent driver did not start")
	}

	// Without core capability, CancelSubagent must be rejected.
	strictGate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	strictChat := NewChatService(strictGate, chats, subs, func() {})
	if _, err := strictChat.CancelSubagent(ctx, status.TaskID); err == nil {
		t.Fatal("CancelSubagent bypassed CoreGate")
	}

	// Authorized CancelSubagent terminates the subagent, updates SQLite, and emits chat:subagent.
	svc := NewChatService(NewTestCoreGate(), chats, subs, func() {})
	cancelled, err := svc.CancelSubagent(ctx, status.TaskID)
	if err != nil {
		t.Fatalf("CancelSubagent failed: %v", err)
	}
	if cancelled.Status != chat.StatusCancelled || cancelled.CancelledBy != chat.CancelledByUser {
		t.Fatalf("cancelled = %+v, want status=cancelled cancelledBy=user", cancelled)
	}
	stored, err := svc.GetSubagent(ctx, status.TaskID)
	if err != nil || stored.Status != chat.StatusCancelled {
		t.Fatalf("stored subagent = %+v, %v", stored, err)
	}

	sawEvent := false
	deadline := time.After(2 * time.Second)
	for !sawEvent {
		select {
		case ev := <-events:
			if ev.TaskID == status.TaskID && ev.Status == chat.StatusCancelled {
				sawEvent = true
			}
		case <-deadline:
			t.Fatal("expected chat:subagent cancelled event")
		}
	}
}
