package remote

import (
	"encoding/json"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/store"
)

type historyAssistant struct {
	assistant
	run ai.Run
}

func (a *historyAssistant) GetRun(string) (ai.Run, error) { return a.run, nil }

func TestChatHistoryActions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w := app.NewWorkspace(db, nil)
	other := openFolder(t, w)
	f := openFolder(t, w)
	assistant := &historyAssistant{}
	s, m := phoneSession(t, w, f, assistant)
	makeThread := func(project, parent, doc string) string {
		t.Helper()
		thread, err := db.CreateChatThread(ctx, chat.Thread{ProjectID: project, ParentThreadID: parent, DocumentID: doc, Harness: "synthetic"})
		if err != nil {
			t.Fatal(err)
		}
		return thread.ID
	}
	id := makeThread(s.testProjectID(), "", "")
	child := makeThread(s.testProjectID(), id, "")
	foreign := makeThread(other.Workspace.ID, "", "")
	call := func(op, thread, message string, want bool) phoneReply {
		t.Helper()
		return phoneCall(t, s, command{request: request{Op: op}, Thread: thread, Message: message}, want)
	}
	for _, target := range []string{foreign, child, "missing"} {
		call("chatRename", target, "Denied", false)
		call("chatArchive", target, "", false)
	}
	var reply phoneReply
	if err := json.Unmarshal(s.Handle(ctx, encode(command{request: request{ProjectID: other.Workspace.ID, Op: "chatArchive"}, Thread: id})), &reply); err != nil || reply.Error != "denied" {
		t.Fatal("wrong project accepted")
	}
	call("chatRename", id, "  ", false)
	call("chatRename", id, "  ސިޓީ  ", true)
	call("chatRestore", id, "", false)
	s.access.runs[id] = ""
	if call("chatArchive", id, "", false).Error != "busy" {
		t.Fatal("send reservation ignored")
	}
	s.access.runs[id] = "phone"
	assistant.run = ai.Run{RunID: "phone", Scope: ai.Scope{ProjectID: s.testProjectID()}, Status: chat.StatusQueued}
	if call("chatRename", id, "Busy", false).Error != "busy" {
		t.Fatal("queued turn ignored")
	}
	assistant.run.Status = chat.StatusDone
	assistant.run.Scope.ProjectID = other.Workspace.ID
	call("chatArchive", id, "", false)
	assistant.run.Scope.ProjectID = s.testProjectID()
	call("chatArchive", id, "", true)
	call("chatRename", id, "Archived", false)
	call("chatArchive", id, "", false)
	items := call("chatArchived", "", "", true).Items
	if len(items) != 1 || len(items[0]) != 7 || items[0]["at"] == "" || items[0]["count"] == "" || items[0]["title"] != "ސިޓީ" || items[0]["id"] != id || items[0]["harness"] != "synthetic" {
		t.Fatal("unexpected archived projection")
	}
	call("chatRestore", id, "", true)
	if len(call("chatArchived", "", "", true).Items) != 0 {
		t.Fatal("restored thread still archived")
	}
	if _, err := db.AppendChatMessages(ctx, id, []chat.Message{{Role: "user", Text: "Hello", RunID: "desktop"}}); err != nil {
		t.Fatal(err)
	}
	assistant.run.RunID, assistant.run.Status = "desktop", chat.StatusRunning
	if call("chatArchive", id, "", false).Error != "busy" {
		t.Fatal("desktop turn ignored")
	}
	assistant.run.Status = chat.StatusDone
	m.Stop()
	call("chatArchive", id, "", false)
	s, _ = phoneSession(t, w, f, assistant)
	openFolder(t, w)
	call("chatArchive", id, "", false)
}

func TestChatHistoryPagination(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	s, _ := phoneSession(t, w, f, &historyAssistant{})
	doc := create(t, w, s.testProjectID(), model.DocumentNote, "Example")
	want := map[string]bool{}
	for i := range 41 + chat.MaxPageSize {
		req := chat.CreateThreadRequest{ProjectID: s.testProjectID(), Harness: "synthetic"}
		if i == 0 {
			req.DocumentID = doc.ID
		}
		thread, err := s.access.chats.CreateThread(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if i < 41 {
			if _, err := s.access.chats.ArchiveThread(ctx, thread.ID, true); err != nil {
				t.Fatal(err)
			}
			want[thread.ID] = true
		}
	}
	q := command{request: request{Op: "chatArchived"}}
	first := phoneCall(t, s, q, true)
	q.Cursor = first.Cursor
	second := phoneCall(t, s, q, true)
	if len(first.Items) != 40 || first.Cursor == "" || len(second.Items) != 1 || second.Cursor != "" {
		t.Fatal("incorrect archived pagination")
	}
	for _, item := range append(first.Items, second.Items...) {
		if !want[item["id"]] || item["title"] != "New chat" {
			t.Fatal("unexpected or duplicate archived chat")
		}
		delete(want, item["id"])
	}
	q.Cursor = "invalid"
	phoneCall(t, s, q, false)
	q.Cursor, q.DocumentID = "", doc.ID
	if page := phoneCall(t, s, q, true); len(page.Items) != 1 || page.Cursor != "" {
		t.Fatal("incorrect document filter")
	}
	q.DocumentID = "missing"
	phoneCall(t, s, q, false)
}
