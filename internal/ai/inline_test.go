package ai_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fusedocs/internal/ai"
	"fusedocs/internal/app"
	"fusedocs/internal/mcp"

	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
	"fusedocs/internal/skills"
	"fusedocs/internal/store"
)

func TestInlineReviewAppliesSavedUTF16TargetWithSnapshot(t *testing.T) {
	tests := []struct {
		action, language, instruction, selected, expected string
		end                                               int
	}{
		{action: "rewrite", selected: "ދިވެހި", end: 9, expected: "🙂\r\nތާނަ text"},
		{action: "translate", language: "Português do Brasil", selected: "ދިވެހި", end: 9, expected: "🙂\r\nތާނަ text"},
		{action: "insert", instruction: "Write a line", end: 3, expected: "🙂\r\nތާނަދިވެހި text"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			testInlineReview(t, test.action, test.language, test.instruction, test.selected, test.expected, test.end)
		})
	}
}

func testInlineReview(t *testing.T, action, language, instruction, selected, expected string, end int) {
	t.Helper()
	binaries := t.TempDir()
	if err := os.WriteFile(filepath.Join(binaries, "codex"), []byte(`#!/bin/sh
prompt=$(cat)
case "$prompt" in
  *"Writing action: insert"*)
    case "$prompt" in
      *"Write a line"*"🙂"*"[Insert here]"*"ދިވެހި text"*) ;;
      *) exit 1 ;;
    esac ;;
  *"Translate the selected source text"*)
    case "$prompt" in
      *'target language "Português do Brasil"'*"ދިވެހި")
        case "$prompt" in *"🙂"*|*"ދިވެހި text"*) exit 1 ;; esac ;;
      *) exit 1 ;;
    esac ;;
esac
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
	p, err := db.CreateProject(ctx, model.Project{Name: "Inline test"})
	if err != nil {
		t.Fatal(err)
	}
	source := "🙂\r\nދިވެހި text"
	d, err := w.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "Document", Body: source})
	if err != nil {
		t.Fatal(err)
	}
	<-workspaceEvents
	runEvents := make(chan ai.Event, 16)
	runner := ai.NewRunner(dir, func(_ context.Context, readOnly bool, _ []ai.AttachedFile, _ func(ai.Event)) (ai.Access, func()) {
		if !readOnly {
			t.Error("inline run granted write access")
		}
		return ai.Access{URL: "http://127.0.0.1:1/mcp", Token: ai.NewToken()}, func() {}
	}, func(e ai.Event) { runEvents <- e }, db)
	defer runner.Close()
	service := app.NewAI(w, runner)
	request := app.InlineRequest{Harness: "codex", Action: action, Language: language, Instruction: instruction,
		Target: app.InlineTarget{DocumentID: d.ID, Version: d.Version,
			Selection: &app.InlineSelection{Start: 3, End: end, Text: selected}}}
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
	totals, err := db.AIUsage(ctx, time.Now())
	if err != nil || len(totals) != 1 || totals[0].Harness != "codex" ||
		totals[0].FiveHourRuns != 1 || totals[0].WeeklyRuns != 1 || totals[0].FiveHourTokens == 0 {
		t.Fatalf("inline run usage missing: %+v (%v)", totals, err)
	}
	if action == "translate" {
		if _, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: runID, Text: "whole body", ReplaceBody: true}); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("translation accepted full-body replacement: %v", err)
		}
	}
	result, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: runID, Text: "ތާނަ"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Body != expected || result.Version != d.Version+1 {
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
	if action == "insert" {
		request.Target.Selection = nil
		if _, err := service.StartInlineAction(ctx, request); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("insertion without a caret accepted: %v", err)
		}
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
	harness := os.Getenv("FUSEDOCS_TEST_LIVE_HARNESS")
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
	project, err := db.CreateProject(ctx, model.Project{Name: "Live"})
	if err != nil {
		t.Fatal(err)
	}
	loop, err := mcp.StartLoopback(workspace, app.NewExports(workspace, dir), plugins.NewManager(dir, nil), skills.NewManager(dir, workspace.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	events := make(chan ai.Event, 512)
	runner := ai.NewRunner(dir, loop.Grant, func(e ai.Event) { events <- e }, db)
	defer runner.Close()
	request := ai.Request{Harness: harness, Prompt: "Call the Fusedocs MCP tool fusedocs_create_document with projectId " + project.ID +
		", kind note and title Fusedocs live verification, then reply with the word READY. Use the MCP tool before responding."}
	if harness == "codex" {
		var pngData bytes.Buffer
		if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
			t.Fatal(err)
		}
		picture, err := runner.StageAttachmentBytes("picture.png", base64.StdEncoding.EncodeToString(pngData.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		note, err := runner.StageAttachmentBytes("note.html", base64.StdEncoding.EncodeToString([]byte("<p>Live verification marker: tulip</p>")))
		if err != nil {
			t.Fatal(err)
		}
		request.Attachments = []ai.ChatAttachment{picture, note}
		request.Prompt += " Also use fusedocs_read_attachment to read the attached note.html and include its marker word in the reply."
	}
	runID, err := runner.Start(request)
	if err != nil {
		t.Fatal(err)
	}
	completed := false
	read := harness != "codex"
	for {
		select {
		case event := <-events:
			if event.RunID != runID {
				t.Fatal("unmatched event")
			}
			if event.Kind == "mcp" && event.ToolName == "fusedocs_create_document" && event.Status == "Done" {
				completed = true
			}
			if event.Kind == "mcp" && event.ToolName == "fusedocs_read_attachment" && event.Status == "Done" {
				read = true
			}
			if event.Kind == "status" && event.Status == "failed" {
				t.Fatal(event.Text)
			}
			if event.Kind == "status" && event.Status == "done" {
				run, err := runner.Get(runID)
				if err != nil || !completed || !read || run.SessionID == "" || !strings.Contains(run.Text, "READY") ||
					(harness == "codex" && !strings.Contains(strings.ToLower(run.Text), "tulip")) {
					t.Fatal("missing successful tool activity, session, or confirmation")
				}
				documents, err := workspace.ListDocuments(ctx, project.ID, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, document := range documents {
					if document.Title == "Fusedocs live verification" {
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

func TestInlineHTMLDesignAppliesOnlyReviewedCSS(t *testing.T) {
	binaries := t.TempDir()
	if err := os.WriteFile(filepath.Join(binaries, "codex"), []byte(`#!/bin/sh
prompt=$(cat)
case "$prompt" in
  *"Return only self-contained CSS"*"@page"*"teal ministry letterhead") ;;
  *) exit 1 ;;
esac
printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"main { color: teal; }"}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binaries+":/usr/bin:/bin")
	ctx, dir := t.Context(), t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := app.NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Kind: model.DocumentNote,
		Title: "Publication", Body: "# Original text"})
	if err != nil {
		t.Fatal(err)
	}
	designOn := true
	w.SetHTMLDesign(func() bool { return designOn })
	events := make(chan ai.Event, 16)
	runner := ai.NewRunner(dir, func(_ context.Context, readOnly bool, _ []ai.AttachedFile, _ func(ai.Event)) (ai.Access, func()) {
		if !readOnly {
			t.Error("design generation granted workspace write access")
		}
		return ai.Access{URL: "http://127.0.0.1:1/mcp", Token: ai.NewToken()}, func() {}
	}, func(e ai.Event) { events <- e }, db)
	defer runner.Close()
	service := app.NewAI(w, runner)
	id, err := service.StartInlineAction(ctx, app.InlineRequest{
		Harness: "codex", Action: "design_html", Instruction: "teal ministry letterhead",
		Target: app.InlineTarget{DocumentID: d.ID, Version: d.Version},
	})
	if err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	var run ai.Run
	for run.Status != "done" {
		select {
		case e := <-events:
			if e.RunID != id {
				t.Fatal("unmatched run event")
			}
			if e.Status == "failed" {
				t.Fatalf("design failed: %s", e.Text)
			}
			if e.Status == "done" {
				run, err = service.GetRun(id)
				if err != nil {
					t.Fatal(err)
				}
			}
		case <-timer.C:
			t.Fatal("design did not finish")
		}
	}
	current, err := w.GetDocument(ctx, d.ID)
	if err != nil || current.HTMLCSS != nil || current.Body != d.Body || current.Version != d.Version {
		t.Fatalf("generation modified the document: %+v, %v", current, err)
	}
	// With the HTML Design plugin off, the action neither starts nor applies.
	designOn = false
	if _, err := service.StartInlineAction(ctx, app.InlineRequest{Harness: "codex", Action: "design_html", Instruction: "teal",
		Target: app.InlineTarget{DocumentID: d.ID, Version: d.Version}}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("design started while HTML Design is off: %v", err)
	}
	if _, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: id, Text: run.Text}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("design applied while HTML Design is off: %v", err)
	}
	designOn = true
	if _, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: id, Text: "</style>"}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("unsafe design accepted: %v", err)
	}
	applied, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: id, Text: run.Text})
	if err != nil || applied.HTMLCSS == nil || *applied.HTMLCSS != "main { color: teal; }" || applied.Body != d.Body || applied.Version != d.Version+1 {
		t.Fatalf("unexpected design apply: %+v, %v", applied, err)
	}
	if _, err := service.ApplyInlineAction(ctx, app.ApplyInlineRequest{RunID: id, Text: "main { color: purple; }"}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale design accepted: %v", err)
	}
}
