package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"edzet/internal/model"
)

func TestAgentSettingsDefaultsNormalizationAndPersistence(t *testing.T) {
	def := DefaultAgentSettings()
	if def.MaxToolCallsMain != 0 || def.MaxToolCallsSubagent != 0 || def.MaxToolRounds != 128 ||
		def.MaxConcurrentSubagents != 3 || def.MaxSubagentsPerChat != 20 ||
		def.SubagentDefaultWaitMs != 30000 || def.SubagentMaxWaitMs != 45000 ||
		def.ChatHistoryWindow != 50 || def.MaxScheduledChain != 10 ||
		def.RunIdleTimeoutMinutes != 10 || def.ToolTimeoutSeconds != 50 || !def.AllowSkillDiscovery {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	norm := (AgentSettings{
		MaxToolCallsMain:       -5,
		MaxToolCallsSubagent:   5000,
		MaxToolRounds:          0,
		MaxConcurrentSubagents: 99,
		MaxSubagentsPerChat:    0,
		SubagentDefaultWaitMs:  120000,
		SubagentMaxWaitMs:      30000, // lower than defaultWait -> raised to 120000
		ChatHistoryWindow:      1,
		MaxScheduledChain:      500,
		RunIdleTimeoutMinutes:  0,
		ToolTimeoutSeconds:     999,
		AllowSkillDiscovery:    false,
	}).Normalize()
	if norm.MaxToolCallsMain != 0 || norm.MaxToolCallsSubagent != 1000 || norm.MaxToolRounds != 1 ||
		norm.MaxConcurrentSubagents != 12 || norm.MaxSubagentsPerChat != 1 ||
		norm.SubagentDefaultWaitMs != 120000 || norm.SubagentMaxWaitMs != 120000 ||
		norm.ChatHistoryWindow != 5 || norm.MaxScheduledChain != 100 ||
		norm.RunIdleTimeoutMinutes != 1 || norm.ToolTimeoutSeconds != 600 || norm.AllowSkillDiscovery {
		t.Fatalf("unexpected normalized settings: %+v", norm)
	}

	w, _, _ := workspaceFixture(t)
	ctx := t.Context()
	if got := w.AgentSettings(ctx); got != def {
		t.Fatalf("initial AgentSettings = %+v, want %+v", got, def)
	}
	if _, err := w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingAIMaxToolCallsMain, Value: json.RawMessage(`40`), Version: 0},
		{Key: model.SettingAIMaxToolCallsSubagent, Value: json.RawMessage(`25`), Version: 0},
		{Key: model.SettingAIMaxToolRounds, Value: json.RawMessage(`64`), Version: 0},
		{Key: model.SettingAIMaxConcurrentSubagents, Value: json.RawMessage(`5`), Version: 0},
		{Key: model.SettingAIMaxSubagentsPerChat, Value: json.RawMessage(`35`), Version: 0},
		{Key: model.SettingAISubagentDefaultWaitMs, Value: json.RawMessage(`20000`), Version: 0},
		{Key: model.SettingAISubagentMaxWaitMs, Value: json.RawMessage(`90000`), Version: 0},
		{Key: model.SettingAIChatHistoryWindow, Value: json.RawMessage(`15`), Version: 0},
		{Key: model.SettingAIMaxScheduledChain, Value: json.RawMessage(`4`), Version: 0},
		{Key: model.SettingAIRunIdleTimeoutMinutes, Value: json.RawMessage(`25`), Version: 0},
		{Key: model.SettingAIToolTimeoutSeconds, Value: json.RawMessage(`120`), Version: 0},
		{Key: model.SettingAIAllowSkillDiscovery, Value: json.RawMessage(`false`), Version: 0},
	}); err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	got := w.AgentSettings(ctx)
	if got.MaxToolCallsMain != 40 || got.MaxToolCallsSubagent != 25 || got.MaxToolRounds != 64 ||
		got.MaxConcurrentSubagents != 5 || got.MaxSubagentsPerChat != 35 ||
		got.SubagentDefaultWaitMs != 20000 || got.SubagentMaxWaitMs != 90000 ||
		got.ChatHistoryWindow != 15 || got.MaxScheduledChain != 4 ||
		got.RunIdleTimeoutMinutes != 25 || got.ToolTimeoutSeconds != 120 || got.AllowSkillDiscovery {
		t.Fatalf("live AgentSettings did not refresh: %+v", got)
	}

	// Out-of-range values are rejected by SQLite store validation.
	if _, err := w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingAIMaxToolCallsMain, Value: json.RawMessage(`1001`), Version: 1},
	}); err == nil {
		t.Fatal("expected out-of-range aiMaxToolCallsMain to fail")
	}
}

func TestAgentSettingsLiveHistoryWindowSubagentLimitsAndScheduleChain(t *testing.T) {
	w, _, _ := workspaceFixture(t)
	ctx := t.Context()
	folder, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	chats := NewChats(w, nil)
	thread, err := chats.CreateThread(ctx, chat.CreateThreadRequest{
		ProjectID: folder.Workspace.ID,
		Harness:   "codex",
		Title:     "Limits test",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Seed 12 messages; default window (50) returns all 12, configured window (6) returns 6.
	msgs := make([]chat.Message, 12)
	for i := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs[i] = chat.Message{Role: role, Text: fmt.Sprintf("msg %d", i)}
	}
	if err := chats.appendMessages(ctx, thread.ID, "", msgs...); err != nil {
		t.Fatal(err)
	}
	if hist, err := chats.History(ctx, thread.ID); err != nil || len(hist) != 12 {
		t.Fatalf("default history len = %d, %v", len(hist), err)
	}
	if _, err := w.UpdateSettings(ctx, []model.SettingUpdate{
		{Key: model.SettingAIChatHistoryWindow, Value: json.RawMessage(`6`), Version: 0},
		{Key: model.SettingAIMaxConcurrentSubagents, Value: json.RawMessage(`1`), Version: 0},
		{Key: model.SettingAIMaxSubagentsPerChat, Value: json.RawMessage(`2`), Version: 0},
		{Key: model.SettingAISubagentDefaultWaitMs, Value: json.RawMessage(`12000`), Version: 0},
		{Key: model.SettingAISubagentMaxWaitMs, Value: json.RawMessage(`60000`), Version: 0},
		{Key: model.SettingAIMaxScheduledChain, Value: json.RawMessage(`2`), Version: 0},
		{Key: model.SettingAIMaxToolRounds, Value: json.RawMessage(`33`), Version: 0},
		{Key: model.SettingAIRunIdleTimeoutMinutes, Value: json.RawMessage(`17`), Version: 0},
		{Key: model.SettingAIAllowSkillDiscovery, Value: json.RawMessage(`true`), Version: 0},
	}); err != nil {
		t.Fatal(err)
	}
	if hist, err := chats.History(ctx, thread.ID); err != nil || len(hist) != 6 || hist[0].Text != "msg 6" || hist[5].Text != "msg 11" {
		t.Fatalf("configured history = %+v, %v", hist, err)
	}

	// Subagents honor live MaxConcurrentSubagents, MaxSubagentsPerChat, and MaxWaitMs.
	stub := newStubChildRunner()
	sub := NewSubagents(chats, stub, nil)
	sub.prepare = func(ctx context.Context, parent chat.Thread, role, task string, harness ai.Harness) (ai.Request, error) {
		return ai.Request{Scope: ai.Scope{ProjectID: parent.ProjectID}, Harness: harness.ID, Prompt: task}, nil
	}
	caller := TaskCaller{ThreadID: thread.ID, RunID: "parent-run-1", Delegation: true}
	caps, err := sub.Capabilities(ctx, caller, "")
	if err != nil {
		t.Fatal(err)
	}
	if caps.Limits.MaxConcurrentChildren != 1 || caps.Limits.MaxChildrenPerRoot != 2 || caps.Limits.MaxWaitMs != 60000 {
		t.Fatalf("unexpected capabilities limits: %+v", caps.Limits)
	}
	// Timeout above old 45000 but within configured 60000 is accepted.
	if _, err := cleanDelegateTask(DelegateRequest{Task: "hi", Mode: chat.ModeWait, TimeoutMs: 55000}, w.AgentSettings(ctx)); err != nil {
		t.Fatalf("expected 55000ms within configured 60000ms max wait: %v", err)
	}
	if _, err := cleanDelegateTask(DelegateRequest{Task: "hi", Mode: chat.ModeWait, TimeoutMs: 65000}, w.AgentSettings(ctx)); err == nil {
		t.Fatal("expected 65000ms to exceed configured 60000ms max wait")
	}
	first, err := sub.Delegate(ctx, caller, DelegateRequest{Task: "one", Harness: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	// Second concurrent sub-agent must be refused (limit=1).
	if _, err := sub.Delegate(ctx, caller, DelegateRequest{Task: "two", Harness: "codex"}); err == nil || !strings.Contains(err.Error(), "1 sub-agents") {
		t.Fatalf("expected concurrent limit 1 refusal, got %v", err)
	}
	stub.finish(first.TaskID, chat.StatusDone, "done", "")
	// After finishing first, second succeeds, then third hits MaxSubagentsPerChat=2.
	second, err := sub.Delegate(ctx, caller, DelegateRequest{Task: "two", Harness: "codex"})
	if err != nil {
		t.Fatalf("second task after first settled: %v", err)
	}
	stub.finish(second.TaskID, chat.StatusDone, "done 2", "")
	if _, err := sub.Delegate(ctx, caller, DelegateRequest{Task: "three", Harness: "codex"}); err == nil || !strings.Contains(err.Error(), "2 sub-agents") {
		t.Fatalf("expected per-chat limit 2 refusal, got %v", err)
	}

	// Verify chatRunFor wires MaxToolRounds, IdleTimeout, and SkillDiscovery.
	aiSvc := NewAI(w, ai.NewRunner(t.TempDir(), nil, nil, nil))
	run, err := aiSvc.chatRunFor(ctx, ChatRequest{
		Scope:     ai.Scope{ProjectID: folder.Workspace.ID},
		Harness:   "codex",
		SkillMode: ai.SkillModeAuto,
		Message:   "Hello",
	}, threadTurn{threadID: thread.ID})
	if err != nil {
		t.Fatal(err)
	}
	if run.MaxToolRounds != 33 || run.IdleTimeout != 17*time.Minute || !strings.Contains(run.Prompt, "edzet_discover_skills") {
		t.Fatalf("chatRunFor did not apply agent settings: rounds=%d idle=%v promptHasDiscover=%v",
			run.MaxToolRounds, run.IdleTimeout, strings.Contains(run.Prompt, "edzet_discover_skills"))
	}

	// Schedule chain limit honors configured MaxScheduledChain=2.
	aiSvc.SetChats(chats, sub)
	aiSvc.mu.Lock()
	aiSvc.active[thread.ID] = "live-run"
	aiSvc.threadRuns["live-run"] = threadRun{threadID: thread.ID, origin: chat.OriginScheduled, chainDepth: 2}
	aiSvc.mu.Unlock()
	if _, err := aiSvc.Schedule(ctx, thread.ID, "live-run", ScheduleRequest{Task: "Check later", DelaySeconds: 60}); err == nil || !strings.Contains(err.Error(), "follow-up limit") {
		t.Fatalf("expected schedule chain limit 2 refusal, got %v", err)
	}
}

type stubChildRunner struct {
	onTerminal func(ai.Terminal)
	runs       map[string]string // runID -> taskPrompt
	lastRunID  string
	seq        int
}

func newStubChildRunner() *stubChildRunner {
	return &stubChildRunner{runs: map[string]string{}}
}

func (r *stubChildRunner) ListHarnesses() []ai.Harness {
	return []ai.Harness{{ID: "codex", Label: "Codex", Available: true}}
}

func (r *stubChildRunner) ListModels(context.Context, string) []ai.Model {
	return []ai.Model{{Label: "Default"}}
}

func (r *stubChildRunner) Start(req ai.Request) (string, error) {
	r.seq++
	id := fmt.Sprintf("stub-run-%d", r.seq)
	r.runs[id] = req.Prompt
	r.lastRunID = id
	if req.OnStart != nil {
		req.OnStart(id)
	}
	return id, nil
}

func (r *stubChildRunner) Cancel(string) error { return nil }

func (r *stubChildRunner) OnTerminal(fn func(ai.Terminal)) { r.onTerminal = fn }

func (r *stubChildRunner) finish(_ string, status, text, errText string) {
	if r.onTerminal != nil && r.lastRunID != "" {
		r.onTerminal(ai.Terminal{
			Run:   ai.Run{RunID: r.lastRunID, Harness: "codex", Status: status, Text: text},
			Error: errText,
		})
	}
}
