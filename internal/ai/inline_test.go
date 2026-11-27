package ai_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dives/internal/ai"
	"dives/internal/app"
	"dives/internal/mcp"

	"dives/internal/model"
	"dives/internal/store"
)

func TestInlineReviewAppliesSavedUTF16TargetWithSnapshot(t *testing.T) {
	binaries := t.TempDir()
	if err := os.WriteFile(filepath.Join(binaries, "codex"), []byte(`#!/bin/sh
cat >/dev/null
printf '%s\n' '{"type":"thread.started","thread_id":"fixture-session"}' '{"type":"item.completed","item":{"type":"agent_message","text":"suggested edit"}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binaries+":/usr/bin:/bin")
	dir := t.TempDir()
	ctx := t.Context()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspaceEvents := make(chan app.WorkspaceChangedEvent, 8)
	w := app.NewWorkspace(db, app.EventPublisher(func(e app.WorkspaceChangedEvent) { workspaceEvents <- e }))
	p, err := w.CreateProject(ctx, model.Project{Name: "Inline test"})
	if err != nil {
		t.Fatal(err)
	}
	source := "🙂\r\nދިވެހި text"
	d, err := w.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "Document", Body: source})
	if err != nil {
		t.Fatal(err)
	}
	<-workspaceEvents
	<-workspaceEvents
	runEvents := make(chan ai.Event, 16)
	runner := ai.NewRunner(dir, func(_ context.Context, readOnly bool, _ func(ai.Event)) (ai.Access, func()) {
		if !readOnly {
			t.Error("inline run granted write access")
		}
		return ai.Access{URL: "http://127.0.0.1:1/mcp", Token: ai.NewToken()}, func() {}
	}, func(e ai.Event) { runEvents <- e })
	defer runner.Close()
	service := app.NewAI(w, runner)
	request := app.InlineRequest{Harness: "codex", Action: "rewrite", Target: app.InlineTarget{DocumentID: d.ID, Version: d.Version,
		Selection: &app.InlineSelection{Start: 3, End: 9, Text: "ދިވެހި"}}}
	runID, err := service.StartInlineAction(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	timeout := time.After(3 * time.Second)
	for {
		select {
		case e := <-runEvents:
			if e.RunID != runID {
				t.Fatal("unmatched run event")
			}
			if e.Status == "done" {
				goto finished
			}
			if e.Status == "failed" {
				t.Fatalf("run failed: %s", e.Text)
			}
		case <-timeout:
			t.Fatal("run did not finish")
		}
	}
finished:
	before, err := w.GetDocument(ctx, d.ID)
	if err != nil || before.Body != source || before.Version != d.Version {
		t.Fatal("inline preview mutated document")
	}
	result, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: runID, Text: "ތާނަ"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Body != "🙂\r\nތާނަ text" || result.Version != d.Version+1 {
		t.Fatalf("unexpected apply: %+v", result)
	}
	changed := <-workspaceEvents
	if changed.Operation != "apply_inline_action" || changed.Versions[d.ID] != result.Version {
		t.Fatalf("unexpected mutation event %+v", changed)
	}
	if _, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: runID, Text: "again"}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale apply should conflict: %v", err)
	}
	history, err := w.ListRevisions(ctx, d.ID)
	if err != nil || len(history) != 1 || history[0].Snapshot.Body != source || history[0].Source != model.RevisionAI {
		t.Fatalf("pre-apply snapshot missing or duplicated: %v", err)
	}
	request.Target.Version = result.Version
	request.Target.Selection = &app.InlineSelection{Start: 1, End: 2, Text: ""}
	if _, err := service.StartInlineAction(ctx, request); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("split surrogate accepted: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".ai-run-") {
			t.Fatal("run directory remained")
		}
	}
}

// Enable explicitly to exercise the named CLI's native login on an isolated
// workspace. The test makes one provider request and one local MCP mutation.
func TestLiveHarnessMCP(t *testing.T) {
	harness := os.Getenv("DIVES_TEST_LIVE_HARNESS")
	if harness == "" {
		t.Skip("requires explicitly selected native CLI login")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 28*time.Second)
	defer cancel()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	loop, err := mcp.StartLoopback(workspace, app.NewExports(workspace, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	events := make(chan ai.Event, 512)
	runner := ai.NewRunner(dir, loop.Grant, func(e ai.Event) { events <- e })
	defer runner.Close()
	runID, err := runner.Start(ai.Request{Harness: harness, Prompt: "Call the Dives MCP tool dives_create_project with name equal to Dives live verification, then reply with the word READY. Use the MCP tool before responding."})
	if err != nil {
		t.Fatal(err)
	}
	completed := false
	for {
		select {
		case event := <-events:
			if event.RunID != runID {
				t.Fatal("unmatched event")
			}
			if event.Kind == "mcp" && event.ToolName == "dives_create_project" && event.Status == "Done" {
				completed = true
			}
			if event.Kind == "status" && event.Status == "failed" {
				t.Fatal(event.Text)
			}
			if event.Kind == "status" && event.Status == "done" {
				run, err := runner.Get(runID)
				if err != nil || !completed || run.SessionID == "" || !strings.Contains(run.Text, "READY") {
					t.Fatal("missing successful tool activity, session, or confirmation")
				}
				projects, err := workspace.ListProjects(ctx)
				if err != nil {
					t.Fatal(err)
				}
				for _, project := range projects {
					if project.Name == "Dives live verification" {
						return
					}
				}
				t.Fatal("MCP mutation did not persist")
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for CLI and MCP result")
		}
	}
}
