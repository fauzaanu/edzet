package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/mcp"
	"edzet/internal/model"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Use the real desktop runner, thread persistence and document tools. Only
// provider discovery and inference are synthetic.
type phoneDriver struct {
	client  *sdk.ClientSession
	started chan ai.Request
	finish  chan struct{}
}

func (*phoneDriver) ID() string                                     { return "synthetic" }
func (*phoneDriver) Label() string                                  { return "Synthetic" }
func (*phoneDriver) Available(context.Context) bool                 { return true }
func (*phoneDriver) ListModels(context.Context) ([]ai.Model, error) { return nil, nil }
func (d *phoneDriver) Run(ctx context.Context, r ai.Request, emit func(ai.Event)) error {
	emit(ai.Event{Kind: "status", Status: "running"})
	emit(ai.Event{Kind: "session", SessionID: "synthetic-session"})
	emit(ai.Event{Kind: "response", Text: "Working"})
	if strings.HasSuffix(strings.TrimSpace(r.Prompt), "Change the note") {
		result, err := d.client.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_update_document", Arguments: map[string]any{"id": r.Scope.DocumentID, "version": 1, "body": "Edited by tool"}})
		if err != nil || result.IsError {
			return errors.New("document tool failed")
		}
	}
	d.started <- r
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-d.finish:
		emit(ai.Event{Kind: "response", Text: "Finished"})
		return nil
	}
}

type alternateDriver struct{ *phoneDriver }

func (alternateDriver) ID() string { return "alternate" }

type phoneAI struct{ *app.AI }

func (phoneAI) GetUsage(context.Context) ([]ai.HarnessUsage, error) { return nil, nil }

func (phoneAI) ListHarnesses() []ai.Harness {
	return []ai.Harness{{ID: "synthetic", Label: "Synthetic", Available: true}, {ID: "alternate", Label: "Alternate", Available: true}, {ID: "offline"}}
}

type phoneReply struct {
	OK                                     bool
	Error, Thread, Cursor, Stream, Harness string
	Running                                bool
	Items                                  []map[string]string
	Providers                              []chatProvider
}

func phoneCall(t *testing.T, s *Session, q command, want bool) phoneReply {
	t.Helper()
	q.ProjectID = s.testProjectID()
	data := s.Handle(t.Context(), encode(q))
	var r phoneReply
	if json.Unmarshal(data, &r) != nil || r.OK != want || strings.Contains(string(data), "synthetic-session") {
		t.Fatalf("%s returned ok=%t error=%q", q.Op, r.OK, r.Error)
	}
	return r
}

func phoneReceive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for test provider")
	}
	var zero T
	return zero
}

func phoneSession(t *testing.T, w *app.Workspace, f model.OpenFolder, assistant assistant) (*Session, *Manager) {
	t.Helper()
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{chats: app.NewChats(w, nil), ai: assistant}
	s.access.enabled.Store(true)
	m := NewManager(w, s.navigate, false, nil, NewPairingStore(t.TempDir()))
	m.current = &grant{session: s, access: s.access, pairing: pairing{}, cancel: func() {}}
	m.status.State = "connected"
	t.Cleanup(m.Close)
	return s, m
}

func TestAccessChatToolStreamHistoryAndStop(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	doc := create(t, w, f.Workspace.ID, model.DocumentNote, "Original")
	serverSide, clientSide := sdk.NewInMemoryTransports()
	server, err := mcp.NewServer(w, app.NewExports(w, t.TempDir()), nil, nil).Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	client, err := sdk.NewClient(&sdk.Implementation{Name: "Edzet", Version: "test"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	driver := &phoneDriver{client: client, started: make(chan ai.Request, 8), finish: make(chan struct{}, 1)}
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(driver)
	runner.RegisterHarness(alternateDriver{driver})
	service := app.NewAI(w, runner)
	s, m := phoneSession(t, w, f, phoneAI{service})
	service.SetChats(s.access.chats, nil)
	ended := make(chan ai.Terminal, 8)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })

	threads := command{request: request{Op: "threads", DocumentID: doc.ID}}

	list := phoneCall(t, s, threads, true)
	if len(list.Providers) != 3 || list.Providers[0].ID != "synthetic" || !list.Providers[0].Available || list.Providers[2].Available || list.Providers[2].Reason == "" {
		t.Fatal("wrong providers")
	}
	newChat := command{request: request{Op: "newChat", DocumentID: doc.ID}, Harness: "offline"}
	phoneCall(t, s, newChat, false)
	newChat.Harness = "synthetic"
	thread := phoneCall(t, s, newChat, true).Thread
	send := command{request: request{Op: "send"}, Thread: thread, Message: "Change the note"}
	phoneCall(t, s, send, true)
	req := phoneReceive(t, driver.started)
	if req.ThreadID != thread || req.Scope.DocumentID != doc.ID || req.Scope.ProjectID != s.testProjectID() || req.Dir != f.Path {
		t.Fatal("incorrect desktop scope")
	}
	edited, err := w.GetDocument(ctx, doc.ID)
	if err != nil || edited.Body != "Edited by tool" {
		t.Fatal("MCP edit missing")
	}
	if phoneCall(t, s, send, false).Error != "busy" {
		t.Fatal("duplicate turn accepted")
	}
	messages := command{request: request{Op: "messages"}, Thread: thread}
	stream := phoneCall(t, s, messages, true)
	if !stream.Running || stream.Stream != "Working" || len(stream.Items) != 1 || stream.Items[0]["text"] != send.Message {
		t.Fatal("stream missing")
	}
	driver.finish <- struct{}{}
	phoneReceive(t, ended)
	history := phoneCall(t, s, messages, true)
	if history.Running || len(history.Items) != 2 || history.Items[0]["text"] != "Finished" || history.Items[0]["status"] != "done" {
		t.Fatal("missing persisted reply")
	}
	if items := phoneCall(t, s, threads, true).Items; len(items) != 1 || items[0]["title"] != send.Message {
		t.Fatal("thread not named after message")
	}
	send.Message = "Continue"
	phoneCall(t, s, send, true)
	req = phoneReceive(t, driver.started)
	if req.SessionID != "synthetic-session" || len(req.History) != 2 {
		t.Fatal("conversation was not resumed")
	}
	stop := command{request: request{Op: "stop"}, Thread: thread}
	phoneCall(t, s, stop, true)
	if phoneReceive(t, ended).Run.Status != "cancelled" {
		t.Fatal("stop failed")
	}
	phoneCall(t, s, stop, false)
	modelID, effort := "synthetic-model", "high"
	if _, err := s.access.chats.UpdateSettings(ctx, thread, chat.ThreadSettings{Model: &modelID, Effort: &effort}); err != nil {
		t.Fatal(err)
	}
	send.Harness = "offline"
	phoneCall(t, s, send, false)
	send.Harness = "alternate"
	phoneCall(t, s, send, true)
	req = phoneReceive(t, driver.started)
	if req.Harness != "alternate" || req.Model != "" || req.Effort != "" || req.SessionID != "" || phoneCall(t, s, messages, true).Harness != "alternate" {
		t.Fatal("provider change carried over unrelated settings")
	}
	m.Stop()
	if phoneReceive(t, ended).Run.Status != "cancelled" {
		t.Fatal("revocation failed")
	}
	phoneCall(t, s, messages, false)
}

func TestAccessIsolation(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	other := openFolder(t, w)
	foreign := create(t, w, other.Workspace.ID, model.DocumentNote, "outside")
	chats := app.NewChats(w, nil)
	thread, err := chats.CreateThread(t.Context(), chat.CreateThreadRequest{ProjectID: other.Workspace.ID, Harness: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	f := openFolder(t, w)
	s, _ := phoneSession(t, w, f, phoneAI{})

	for _, op := range []string{"send", "messages", "stop"} {
		phoneCall(t, s, command{request: request{Op: op}, Thread: thread.ID, Message: "test"}, false)
	}
	for _, op := range []string{"threads", "newChat"} {
		phoneCall(t, s, command{request: request{Op: op, DocumentID: foreign.ID}, Harness: "synthetic"}, false)
	}
	local := phoneCall(t, s, command{request: request{Op: "newChat"}, Harness: "synthetic"}, true)
	if _, err := chats.ArchiveThread(t.Context(), local.Thread, true); err != nil {
		t.Fatal(err)
	}
	phoneCall(t, s, command{request: request{Op: "messages"}, Thread: local.Thread}, false)
	openFolder(t, w)
	phoneCall(t, s, command{request: request{Op: "threads"}}, false)
}

// Simulate a provider that returns its run ID after cancellation. The late
// result must not overwrite the next grant's reservation for the same thread.
type slowPhoneAI struct {
	phoneAI
	started   chan struct{}
	release   chan struct{}
	cancelled chan string
}

func (a *slowPhoneAI) StartChat(ctx context.Context, r app.ChatRequest) (string, error) {
	if r.Message == "old" {
		close(a.started)
		<-a.release
	}
	return r.Message, nil
}

func (a *slowPhoneAI) CancelRun(id string) error {
	a.cancelled <- id
	return nil
}

func TestAccessRevokeDuringStart(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	a := &slowPhoneAI{started: make(chan struct{}), release: make(chan struct{}), cancelled: make(chan string, 4)}
	s, m := phoneSession(t, w, f, a)

	newChat := command{request: request{Op: "newChat"}, Harness: "synthetic"}
	thread := phoneCall(t, s, newChat, true).Thread
	send := command{request: request{Op: "send", ProjectID: s.testProjectID()}, Thread: thread, Message: "old"}
	response := make(chan []byte, 1)
	data := encode(send)
	go func() { response <- s.Handle(t.Context(), data) }()
	phoneReceive(t, a.started)
	if phoneCall(t, s, send, false).Error != "busy" {
		t.Fatal("failed to reserve starting thread")
	}
	m.Stop()
	next, nextManager := phoneSession(t, w, f, a)
	send.Message = "new"
	phoneCall(t, next, send, true)
	close(a.release)
	if string(phoneReceive(t, response)) != string(failure("denied")) || phoneReceive(t, a.cancelled) != "old" {
		t.Fatal("late run survived revoked permission")
	}
	nextManager.Stop()
	if phoneReceive(t, a.cancelled) != "new" {
		t.Fatal("new grant lost its run")
	}
}

func TestAccessMessageProjection(t *testing.T) {
	t.Parallel()
	answer := map[string]any{"ok": true}
	page := chat.MessagePage{Items: []chat.Message{
		{Seq: 3, Role: "user", Text: strings.Repeat("<", 100<<10), RunID: "active"},
		{Seq: 2, Role: "assistant", Text: "Earlier"},
	}}
	run := ai.Run{RunID: "active", Text: strings.Repeat("&", 70<<10), Status: "done"}
	messagePage(answer, page, run, false, true)
	var reply phoneReply
	if json.Unmarshal(encode(answer), &reply) != nil || !reply.OK || reply.Cursor != chat.EncodeCursor("3") || len(reply.Items) != 2 || reply.Items[0]["status"] != "done" {
		t.Fatal("oversized response or missing reply during persistence")
	}
	page.Items = []chat.Message{{Seq: 4, Role: "assistant", Text: "Saved", RunID: "active"}}
	answer = map[string]any{}
	messagePage(answer, page, run, true, true)
	if answer["stream"] != nil || len(answer["items"].([]map[string]string)) != 1 {
		t.Fatal("duplicate reply")
	}
}
