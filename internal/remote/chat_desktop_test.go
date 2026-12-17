package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/mcp"
	"edzet/internal/model"
	"edzet/internal/store"
)

type desktopDriver struct {
	target, other string
	proceed       chan struct{}
	stage         chan string
}

func (d *desktopDriver) pause(ctx context.Context, stage string) error {
	select {
	case d.stage <- stage:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-d.proceed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *desktopDriver) Call(ctx context.Context, _, _ string, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	switch op {
	case "models":
		return encode([]ai.Model{{ID: "survey", Label: "Survey", Efforts: []string{"low", "high"}}}), nil
	case "status":
		return json.RawMessage(`{"configured":true}`), nil
	case "run":
	default:
		return nil, errors.New("unexpected provider operation")
	}
	var request struct{ Model, Effort, Prompt string }
	if json.Unmarshal(encode(payload), &request) != nil || request.Model != "survey" || request.Effort != "high" {
		return nil, errors.New("unexpected provider selection")
	}
	if err := d.pause(ctx, "working"); err != nil {
		return nil, err
	}
	sink.Thinking("Checking the field notes.")
	if err := d.pause(ctx, "thinking"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Prompt) == "Fail this turn" {
		return nil, errors.New("Test provider unavailable")
	}
	if ok, _, _ := sink.CallTool(ctx, "edzet_update_document", encode(map[string]any{"id": d.target, "version": 1, "body": "The reef survey is complete."})); !ok {
		return nil, errors.New("update failed")
	}
	if err := d.pause(ctx, "edited"); err != nil {
		return nil, err
	}
	if ok, _, _ := sink.CallTool(ctx, "edzet_get_document", encode(map[string]any{"id": d.other})); !ok {
		return nil, errors.New("read failed")
	}
	sink.Text("I updated the survey")
	if err := d.pause(ctx, "stream"); err != nil {
		return nil, err
	}
	sink.Text(" and opened the tide chart.")
	return nil, nil
}

// Set EDZET_DESKTOP_CHAT_TEST=1 with playwright-core available to check each
// live checkpoint in Chromium while the actual tool or provider is paused.
func TestPhoneDesktopChat(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	type event struct {
		Name string `json:"name"`
		Data any    `json:"data"`
	}
	events := make(chan event, 100)
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w := app.NewWorkspace(db, app.EventPublisher(func(e app.WorkspaceChangedEvent) {
		if e.Operation == "update_document" {
			events <- event{app.WorkspaceChanged, e}
		}
	}))
	f := openFolder(t, w)
	project := f.Workspace.ID
	var files []model.Document
	for _, note := range []struct{ title, body string }{{"Field journal", "The tide turned near noon."}, {"Reef survey", "Survey pending."}, {"Tide chart", "High tide at noon."}} {
		doc, err := w.CreateDocument(ctx, model.Document{ProjectID: project, Kind: model.DocumentNote, Title: note.title, Body: note.body})
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, doc)
	}
	loop, err := mcp.StartLoopback(w, app.NewExports(w, t.TempDir()), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	driver := &desktopDriver{target: files[1].ID, other: files[2].ID, stage: make(chan string, 1), proceed: make(chan struct{}, 1)}
	loop.SetFollow(func(e ai.Event) {
		events <- event{mcp.FollowEvent, e}
		if e.Status == "Running" {
			_ = driver.pause(ctx, e.ToolName)
		}
	})
	runner := ai.NewRunner(t.TempDir(), loop.Grant, func(e ai.Event) { events <- event{ai.RunEvent, e} }, nil)
	defer func() { cancel(); runner.Close() }()
	runner.SetProviderHost(driver, nil)
	runner.SyncPluginProviders([]ai.ProviderInfo{{PluginID: "synthetic", ID: "test", HarnessID: "synthetic", Name: "Test provider"}})
	service := app.NewAI(w, runner)
	s, _ := phoneSession(t, w, f, phoneAI{service})
	chats := app.NewChats(w, func(e chat.Changed) { events <- event{chat.ChangedEvent, e} })
	s.access.chats = chats
	service.SetChats(chats, nil)
	ended := make(chan ai.Terminal, 1)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })
	modelID, effort := "survey", "high"
	thread := phoneCall(t, s, command{Model: &modelID, Effort: &effort, request: request{Op: "newChat", DocumentID: files[1].ID}, Harness: "synthetic"}, true).Thread
	var js *json.Encoder
	var lines *bufio.Scanner
	if os.Getenv("EDZET_DESKTOP_CHAT_TEST") == "1" {
		cmd := exec.CommandContext(ctx, "node", "tests/remote/desktop.mjs")
		cmd.Dir = "../../frontend"
		cmd.Stderr = os.Stderr
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			stdin.Close()
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
		}()
		js, lines = json.NewEncoder(stdin), bufio.NewScanner(stdout)
		if js.Encode(map[string]any{"testChat": true, "projectId": project, "projectName": "Fieldwork", "files": files}) != nil || !lines.Scan() || lines.Text() != "READY" {
			t.Fatal("desktop unavailable")
		}
	}
	var runID string
	var start time.Time
	check := func(stage string) {
		t.Helper()
		var batch []event
		for len(events) > 0 {
			e := <-events
			batch = append(batch, e)
			if c, ok := e.Data.(chat.Changed); ok && c.Operation == "remote" {
				if c.ThreadID != thread || c.ProjectID != project || c.DocumentID != files[1].ID || c.RunID == "" || runID != "" {
					t.Fatal("wrong desktop turn")
				}
				runID = c.RunID
			}
		}
		run, err := service.GetRun(runID)
		if err != nil {
			t.Fatal(err)
		}
		messages, err := chats.ListMessages(ctx, thread, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := chats.GetThread(ctx, thread)
		if err != nil {
			t.Fatal(err)
		}
		phone := phoneCall(t, s, command{request: request{Op: "messages"}, Thread: thread}, true)
		if len(phone.Items) != len(messages.Items) || len(phone.Items) == 0 || phone.Running != (run.Status == "running") ||
			phone.Running && phone.Stream != run.Text ||
			!phone.Running && (phone.Items[0]["status"] != stage || messages.Items[0].Status != stage || run.Status != stage || phone.Items[0]["text"] != run.Text) {
			t.Fatalf("divergent state at %s", stage)
		}
		if js != nil {
			files[1], err = w.GetDocument(ctx, files[1].ID)
			if err != nil {
				t.Fatal(err)
			}
			if js.Encode(map[string]any{"stage": stage, "events": batch, "run": run, "messages": messages, "thread": stored, "files": files}) != nil || !lines.Scan() || lines.Text() != "OK" {
				t.Fatalf("desktop failed at %s", stage)
			}
		}
		if stage == "working" || stage == "stream" {
			t.Logf("%s after %s", stage, time.Since(start))
		}
	}
	for _, task := range []struct{ prompt, status string }{{"Update the survey and open the tide chart", "done"}, {"Cancel this turn", "cancelled"}, {"Fail this turn", "failed"}} {
		runID = ""
		start = time.Now()
		if js != nil {
			if js.Encode(map[string]string{"stage": "prepare"}) != nil || !lines.Scan() || lines.Text() != "OK" {
				t.Fatal("desktop refused turn")
			}
		}
		phoneCall(t, s, command{request: request{Op: "send"}, Thread: thread, Message: task.prompt}, true)
		for {
			stage := phoneReceive(t, driver.stage)
			check(stage)
			if stage == "thinking" && task.status == "cancelled" {
				phoneCall(t, s, command{request: request{Op: "stop"}, Thread: thread}, true)
				break
			}
			driver.proceed <- struct{}{}
			if stage == "stream" || stage == "thinking" && task.status == "failed" {
				break
			}
		}
		if end := phoneReceive(t, ended); end.Run.RunID != runID || end.Run.Status != task.status {
			t.Fatal("incorrect terminal state")
		}
		check(task.status)
	}
	data := s.Handle(ctx, encode(request{Op: "preview", ProjectID: project, DocumentID: files[1].ID}))
	if !strings.Contains(string(data), "The reef survey is complete.") {
		t.Fatal("stale saved preview")
	}
	for _, i := range []int{0, 2} {
		doc, err := w.GetDocument(ctx, files[i].ID)
		if err != nil || doc.Version != 1 || doc.Body != files[i].Body {
			t.Fatal("unintended edit")
		}
	}
}
