package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/skills"
)

func TestChatThreadsCreateListRenameArchiveDelete(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx := t.Context()
	project := b.folder.Workspace.ID
	doc, err := b.w.CreateDocument(ctx, model.Document{ProjectID: project, Title: "Letter", Kind: model.DocumentNote})
	if err != nil {
		t.Fatal(err)
	}

	thread, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: doc.ID, Harness: "claude", Model: "haiku"})
	if err != nil {
		t.Fatal(err)
	}
	// Sub-agents are on by default and skills start in Manual mode with none.
	if !thread.SubagentsOn || thread.SkillMode != ai.SkillModeManual || thread.SkillNames == nil || len(*thread.SkillNames) != 0 ||
		thread.Relation != chat.RelationChat || thread.Title != "" || thread.Harness != "claude" {
		t.Fatalf("new thread = %+v", thread)
	}
	if event := <-b.changed; event.Operation != "created" || event.ThreadID != thread.ID || event.DocumentID != doc.ID || event.Relation != chat.RelationChat {
		t.Fatalf("created event = %+v", event)
	}
	off := false
	quiet, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: doc.ID, SubagentsOn: &off, SkillMode: "auto"})
	if err != nil || quiet.SubagentsOn || quiet.SkillMode != ai.SkillModeAuto || quiet.SkillNames != nil {
		t.Fatalf("thread with settings = %+v, %v", quiet, err)
	}

	// Scope refusals.
	other := createProject(t, b.w, "Not in the sidebar")
	for name, req := range map[string]chat.CreateThreadRequest{
		"no project":       {},
		"unknown project":  {ProjectID: "missing"},
		"hidden project":   {ProjectID: other.ID},
		"unknown document": {ProjectID: project, DocumentID: "missing"},
		"long title":       {ProjectID: project, Title: strings.Repeat("a", 201)},
		"control in title": {ProjectID: project, Title: "a\x00b"},
		"bad skill mode":   {ProjectID: project, SkillMode: "sometimes"},
		"bad harness":      {ProjectID: project, Harness: "has spaces"},
		"bad effort":       {ProjectID: project, Effort: "extreme"},
	} {
		if _, err := b.chats.CreateThread(ctx, req); err == nil {
			t.Errorf("%s: thread created", name)
		}
	}
	if _, err := b.w.DeleteDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: doc.ID}); err == nil {
		t.Error("a chat was created for a trashed document")
	}
	// The chats of a trashed document stay readable.
	if _, err := b.chats.GetThread(ctx, thread.ID); err != nil {
		t.Fatal(err)
	}

	for i := range 5 {
		if _, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, Title: fmt.Sprint("Folder chat ", i)}); err != nil {
			t.Fatal(err)
		}
	}
	seen, cursor := map[string]bool{}, ""
	for {
		page, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, Cursor: cursor, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			seen[item.ID] = true
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
		// A chat created between pages does not repeat or hide older ones.
		late, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, Title: "Late"})
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if seen[late.ID] {
				t.Error("a chat created while paging appeared on a later page")
			}
		}()
	}
	if len(seen) != 5 {
		t.Fatalf("paged %d folder chats", len(seen))
	}
	if page, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, DocumentID: doc.ID}); err != nil || len(page.Items) != 2 {
		t.Fatalf("document scope = %+v, %v", page, err)
	}
	if page, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, AllDocuments: true, Query: "chat 3"}); err != nil || len(page.Items) != 1 {
		t.Fatalf("search = %+v, %v", page, err)
	}
	for _, bad := range []chat.ListThreadsRequest{{}, {ProjectID: project, Limit: 101}, {ProjectID: project, Limit: -1}, {ProjectID: project, Cursor: "junk!"}} {
		if _, err := b.chats.ListThreads(ctx, bad); !errors.Is(err, model.ErrValidation) {
			t.Errorf("list %+v: %v", bad, err)
		}
	}

	renamed, err := b.chats.RenameThread(ctx, thread.ID, "  ސިޓީ  ")
	if err != nil || renamed.Title != "ސިޓީ" {
		t.Fatalf("renamed = %+v, %v", renamed, err)
	}
	if _, err := b.chats.RenameThread(ctx, thread.ID, " "); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("empty title: %v", err)
	}
	archived, err := b.chats.ArchiveThread(ctx, thread.ID, true)
	if err != nil || archived.ArchivedAt == "" {
		t.Fatalf("archived = %+v, %v", archived, err)
	}
	if page, _ := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, DocumentID: doc.ID}); len(page.Items) != 1 {
		t.Fatalf("archived chat still listed: %d", len(page.Items))
	}
	if page, _ := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, DocumentID: doc.ID, IncludeArchived: true}); len(page.Items) != 2 {
		t.Fatalf("archived chat not listed on request: %d", len(page.Items))
	}
	if restored, err := b.chats.ArchiveThread(ctx, thread.ID, false); err != nil || restored.ArchivedAt != "" {
		t.Fatalf("restored = %+v, %v", restored, err)
	}

	auto := "auto"
	names := []string{"writing-assistant"}
	updated, err := b.chats.UpdateSettings(ctx, thread.ID, chat.ThreadSettings{SkillMode: &auto, SetSkillNames: true, SkillNames: &names, SubagentsOn: &off})
	if err != nil || updated.SkillMode != "auto" || updated.SubagentsOn || updated.SkillNames == nil || (*updated.SkillNames)[0] != "writing-assistant" || updated.Harness != "claude" {
		t.Fatalf("settings = %+v, %v", updated, err)
	}
	// A patch without the skills flag keeps them; with it, nil means every skill.
	if kept, _ := b.chats.UpdateSettings(ctx, thread.ID, chat.ThreadSettings{}); kept.SkillNames == nil {
		t.Fatal("an empty patch cleared the skills")
	}
	if every, _ := b.chats.UpdateSettings(ctx, thread.ID, chat.ThreadSettings{SetSkillNames: true}); every.SkillNames != nil {
		t.Fatal("skills were not reset to every skill")
	}

	deleted, err := b.chats.DeleteThread(ctx, thread.ID)
	if err != nil || deleted.ThreadID != thread.ID || deleted.SubagentThreads != 0 {
		t.Fatalf("deleted = %+v, %v", deleted, err)
	}
	if _, err := b.chats.GetThread(ctx, thread.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted thread: %v", err)
	}
	if _, err := b.chats.ListMessages(ctx, thread.ID, "", 10); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("messages of a deleted thread: %v", err)
	}
}

// A turn of a stored thread saves both messages and the provider session, and
// the next turn gets its history and session from the thread.
func TestChatTurnsArePersistedOnTheirThread(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	first := b.send(thread.ID, "Write a letter\nto the council")
	ended := b.end(first)
	messages := b.messages(thread.ID)
	if len(messages) != 2 {
		t.Fatalf("%d messages after one turn", len(messages))
	}
	reply, question := messages[0], messages[1]
	if question.Role != "user" || question.Seq != 1 || question.RunID != first || question.Text != "Write a letter\nto the council" ||
		reply.Role != "assistant" || reply.Seq != 2 || reply.RunID != first || reply.Status != chat.StatusDone || reply.Harness != "fake" ||
		reply.Text != ended.Run.Text || reply.Error != "" {
		t.Fatalf("messages = %+v", messages)
	}
	// The reply's activity is stored redacted, one entry per call.
	var activity []activityItem
	if err := json.Unmarshal(reply.Activity, &activity); err != nil || len(activity) != 1 || activity[0].Kind != "mcp" ||
		activity[0].ToolName != "edzet_get_document" || activity[0].Status != "Done" || strings.Contains(activity[0].Arguments, "hunter2") {
		t.Fatalf("activity = %s, %v", reply.Activity, err)
	}
	stored, err := b.chats.GetThread(ctx, thread.ID)
	if err != nil || stored.Title != "Write a letter to the council" || stored.Sessions["fake"] != "sess-fake" || stored.MessageCount != 2 || stored.LastMessageAt == "" {
		t.Fatalf("thread = %+v, %v", stored, err)
	}
	// The run belongs to the thread and may delegate.
	requests := b.driver.requests()
	if requests[0].ThreadID != thread.ID || !requests[0].Delegation || requests[0].Depth != 0 || len(requests[0].History) != 0 {
		t.Fatalf("first run = %+v", requests[0])
	}

	b.end(b.send(thread.ID, "Shorter"))
	requests = b.driver.requests()
	second := requests[len(requests)-1]
	if second.SessionID != "sess-fake" || len(second.History) != 2 || second.History[0].Role != "user" ||
		second.History[0].Text != "Write a letter\nto the council" || second.History[1].Role != "assistant" {
		t.Fatalf("second run: session %q history %+v", second.SessionID, second.History)
	}
	// A title set by the first message is kept.
	if again, _ := b.chats.GetThread(ctx, thread.ID); again.Title != "Write a letter to the council" || again.MessageCount != 4 {
		t.Fatalf("thread after two turns = %+v", again)
	}

	// A failed run stores its error, not a reply.
	failedID := b.send(thread.ID, "FAIL")
	b.end(failedID)
	messages = b.messages(thread.ID)
	if len(messages) != 6 || messages[1].Role != "user" || messages[1].RunID != failedID || messages[1].Seq != 5 || messages[1].Text != "FAIL" {
		t.Fatalf("messages after failed turn = %+v", messages)
	}
	failed := messages[0]
	if failed.Role != "assistant" || failed.RunID != failedID || failed.Seq != 6 ||
		failed.Status != chat.StatusFailed || !strings.Contains(failed.Error, "Bearer [redacted]") || strings.Contains(failed.Error, "abc.def-123") {
		t.Fatalf("failed reply = %+v", failed)
	}

	// Every message is kept; the prompt history is the last 50.
	var many []chat.Message
	for i := range 130 {
		many = append(many, chat.Message{Role: "user", Text: fmt.Sprint("old message ", i)})
	}
	if _, err := b.w.store.AppendChatMessages(ctx, thread.ID, many); err != nil {
		t.Fatal(err)
	}
	b.end(b.send(thread.ID, "After many"))
	requests = b.driver.requests()
	if latest := requests[len(requests)-1]; len(latest.History) != chat.HistoryWindow || latest.History[chat.HistoryWindow-1].Text != "old message 129" {
		t.Fatalf("history window = %d", len(latest.History))
	}
	if count, _ := b.chats.GetThread(ctx, thread.ID); count.MessageCount != 138 {
		t.Fatalf("stored %d messages", count.MessageCount)
	}

	// Refused turns.
	if _, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: "missing", Harness: "fake", Message: "hi"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown thread: %v", err)
	}
	if _, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: thread.ID, Harness: "fake", Message: "hi", Scope: ai.Scope{ProjectID: "another"}}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("scope mismatch: %v", err)
	}
	task := b.delegate(thread.ID, DelegateRequest{Task: "child", Mode: chat.ModeWait, TimeoutMs: 20000})
	if _, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: b.task(task.TaskID).ChildThreadID, Harness: "fake", Message: "hi"}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("a sub-agent thread took a user turn: %v", err)
	}
	// A chat without a thread still runs, unsaved and without sub-agents.
	run, err := b.ai.chatRun(ctx, ChatRequest{Harness: "fake", Message: "hi"})
	if err != nil || run.ThreadID != "" || run.Delegation || strings.Contains(run.Prompt, "edzet_delegate_task") {
		t.Fatalf("threadless chat = %+v, %v", run, err)
	}
}

func TestImportLegacyChats(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx := t.Context()
	project := b.folder.Workspace.ID
	var messages []chat.LegacyMessage
	for i := range 60 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		messages = append(messages, chat.LegacyMessage{Role: role, Text: fmt.Sprint("message ", i), At: float64(1767225600000 + i*1000)})
	}
	messages[0].Text = "  ދިވެހި ސިޓީއެއް ލިޔެދީ\n please  "
	messages[1].Harness, messages[1].Model = "claude", "haiku"
	messages[1].Activity = json.RawMessage(`[{"kind":"mcp","callId":"c","toolName":"edzet_update_document","arguments":"{\"password\":\"hunter2\",\"id\":\"d\"}","status":"Done"},
		{"kind":"thinking","text":"planning with token=abc123"},{"kind":"script","text":"dropped"}]`)
	messages[1].Thoughts = json.RawMessage(`[1.5,null]`)
	messages = append(messages, chat.LegacyMessage{Role: "system", Text: "dropped"}, chat.LegacyMessage{Role: "user", Text: "bad\xffutf8", Thoughts: json.RawMessage(`["x"]`)})
	skills := []string{"dhivehi-thaana"}
	items := []chat.LegacyConversation{
		{SourceKey: `edzet.chat.v1.["p","d"]`, ProjectID: project, DocumentID: "trashed-doc", Messages: messages, Skills: &skills, SkillMode: "auto",
			Sessions: map[string]string{"claude": "session-1", "antigravity": "agy-session", "bad harness": "x", "codex": "not a session!"}},
		{SourceKey: "edzet.chat.v1.acp", ProjectID: project, Messages: messages[:2], AntigravityProtocol: "acp", SkillMode: "whatever",
			Sessions: map[string]string{"antigravity": "agy-session"}},
		{SourceKey: "edzet.chat.v1.gone", ProjectID: "missing-project", Messages: messages[:2]},
		{SourceKey: "edzet.chat.v1.empty", ProjectID: project},
	}
	result, err := b.chats.ImportLegacyChats(ctx, items)
	if err != nil || result.Imported != 2 || result.Skipped != 2 || len(result.Items) != 4 ||
		result.Items[2].Outcome != "project_missing" || result.Items[2].ThreadID != "" || result.Items[3].Outcome != "empty" {
		t.Fatalf("import = %+v, %v", result, err)
	}
	thread, err := b.chats.GetThread(ctx, result.Items[0].ThreadID)
	if err != nil || thread.Title != "ދިވެހި ސިޓީއެއް ލިޔެދީ please" || thread.DocumentID != "trashed-doc" || thread.SkillMode != "auto" ||
		thread.SkillNames == nil || (*thread.SkillNames)[0] != "dhivehi-thaana" || !thread.SubagentsOn || thread.MessageCount != 61 {
		t.Fatalf("imported thread = %+v, %v", thread, err)
	}
	// Only a valid session of a valid harness is kept, and an Antigravity
	// session only from an ACP transcript.
	if len(thread.Sessions) != 1 || thread.Sessions["claude"] != "session-1" {
		t.Fatalf("sessions = %v", thread.Sessions)
	}
	second, err := b.chats.GetThread(ctx, result.Items[1].ThreadID)
	if err != nil || second.Sessions["antigravity"] != "agy-session" || second.SkillMode != "manual" || second.SkillNames != nil {
		t.Fatalf("second thread = %+v, %v", second, err)
	}
	// All 61 valid messages are stored, in order, with their times.
	page, err := b.chats.ListMessages(ctx, thread.ID, "", 100)
	if err != nil || len(page.Items) != 61 {
		t.Fatalf("%d messages, %v", len(page.Items), err)
	}
	oldest, reply, last := page.Items[60], page.Items[59], page.Items[0]
	if oldest.Seq != 1 || oldest.CreatedAt != "2026-01-01T00:00:00.000000000Z" || last.Text != "badutf8" || string(last.Thoughts) != "[]" {
		t.Fatalf("oldest = %+v, last = %+v", oldest, last)
	}
	if reply.Harness != "claude" || reply.Model != "haiku" || string(reply.Thoughts) != "[1.5,null]" {
		t.Fatalf("reply = %+v", reply)
	}
	var activity []activityItem
	if err := json.Unmarshal(reply.Activity, &activity); err != nil || len(activity) != 2 || strings.Contains(string(reply.Activity), "hunter2") ||
		strings.Contains(string(reply.Activity), "abc123") || activity[0].ToolName != "edzet_update_document" {
		t.Fatalf("activity = %s, %v", reply.Activity, err)
	}

	// Importing again changes nothing, for the skipped keys too.
	again, err := b.chats.ImportLegacyChats(ctx, items)
	if err != nil || again.Imported != 0 || again.Skipped != 4 || again.Items[0].Outcome != "already_imported" || again.Items[2].Outcome != "already_imported" {
		t.Fatalf("second import = %+v, %v", again, err)
	}
	if page, _ := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, AllDocuments: true}); len(page.Items) != 2 {
		t.Fatalf("%d threads after importing twice", len(page.Items))
	}
	// A deleted import does not come back.
	if _, err := b.chats.DeleteThread(ctx, thread.ID); err != nil {
		t.Fatal(err)
	}
	if third, err := b.chats.ImportLegacyChats(ctx, items[:1]); err != nil || third.Imported != 0 {
		t.Fatalf("import after delete = %+v, %v", third, err)
	}
	if _, err := b.chats.ImportLegacyChats(ctx, make([]chat.LegacyConversation, 51)); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("oversized batch: %v", err)
	}
	if _, err := b.chats.ImportLegacyChats(ctx, []chat.LegacyConversation{{ProjectID: project}}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("missing key: %v", err)
	}
}

func TestCreateThreadDefaultSkillsForKind(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx := t.Context()
	project := b.folder.Workspace.ID

	mgr := skills.NewManager(t.TempDir(), nil, nil)
	if _, err := mgr.Create(skills.CreateInput{
		Name:        "slide-helper",
		Description: "Helps with slides",
		Metadata:    map[string]string{"edzet-default-for": "presentation"},
		Body:        "Slide rules.",
	}); err != nil {
		t.Fatal(err)
	}
	b.chats.SetDefaultSkillsForKind(mgr.DefaultSkillsForKind)

	deck, err := b.w.CreateDocument(ctx, model.Document{ProjectID: project, Title: "Q4 Deck", Kind: model.DocumentPresentation})
	if err != nil {
		t.Fatal(err)
	}
	note, err := b.w.CreateDocument(ctx, model.Document{ProjectID: project, Title: "Memo", Kind: model.DocumentNote})
	if err != nil {
		t.Fatal(err)
	}

	// New presentation thread gets defaultFor: presentation skills preselected.
	deckThread, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: deck.ID})
	if err != nil {
		t.Fatal(err)
	}
	if deckThread.SkillNames == nil || !slices.Contains(*deckThread.SkillNames, "slide-helper") {
		t.Fatalf("presentation thread SkillNames = %v, want slide-helper included", deckThread.SkillNames)
	}

	// Unchecking skills persists as empty and is never re-added.
	empty := []string{}
	updated, err := b.chats.UpdateSettings(ctx, deckThread.ID, chat.ThreadSettings{SetSkillNames: true, SkillNames: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if updated.SkillNames == nil || len(*updated.SkillNames) != 0 {
		t.Fatalf("after unchecking, SkillNames = %v, want empty", updated.SkillNames)
	}
	reloaded, err := b.chats.GetThread(ctx, deckThread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SkillNames == nil || len(*reloaded.SkillNames) != 0 {
		t.Fatalf("reloaded SkillNames = %v, want empty", reloaded.SkillNames)
	}

	// Explicit empty slice on creation stays empty.
	explicitEmpty := []string{}
	emptyThread, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: deck.ID, SkillNames: &explicitEmpty})
	if err != nil {
		t.Fatal(err)
	}
	if emptyThread.SkillNames == nil || len(*emptyThread.SkillNames) != 0 {
		t.Fatalf("explicit empty SkillNames = %v, want empty", emptyThread.SkillNames)
	}

	// Folder-scoped thread started in presentation mode gets defaultFor: presentation.
	folderDeckThread, err := b.chats.CreateThreadForKind(ctx, chat.CreateThreadRequest{ProjectID: project}, string(model.DocumentPresentation))
	if err != nil {
		t.Fatal(err)
	}
	if folderDeckThread.SkillNames == nil || !slices.Contains(*folderDeckThread.SkillNames, "slide-helper") {
		t.Fatalf("folder presentation thread SkillNames = %v, want slide-helper", folderDeckThread.SkillNames)
	}

	// Regular document thread does NOT get presentation default skills.
	noteThread, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: note.ID})
	if err != nil {
		t.Fatal(err)
	}
	if noteThread.SkillNames == nil || len(*noteThread.SkillNames) != 0 {
		t.Fatalf("note thread SkillNames = %v, want empty", noteThread.SkillNames)
	}

	// Disabled skill is omitted on new presentation threads.
	if _, err := mgr.Toggle("slide-helper", false); err != nil {
		t.Fatal(err)
	}
	afterDisable, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: deck.ID})
	if err != nil {
		t.Fatal(err)
	}
	if afterDisable.SkillNames != nil && slices.Contains(*afterDisable.SkillNames, "slide-helper") {
		t.Fatalf("disabled skill was preselected: %v", *afterDisable.SkillNames)
	}
}

func TestProjectChatFollowsEachTurnWithoutLosingHistory(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx := t.Context()
	project := b.folder.Workspace.ID
	makeFile := func(project, title string) model.Document {
		t.Helper()
		doc, err := b.w.store.CreateDocument(ctx, model.Document{ProjectID: project, Title: title, Kind: model.DocumentNote})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	first := makeFile(project, "Initial proposal")
	second := makeFile(project, "Updated draft")
	outside := makeFile(createProject(t, b.w, "Other").ID, "Unrelated")
	// Simulate an existing chat created before project-wide selection.
	thread, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{ProjectID: project, DocumentID: first.ID})
	if err != nil {
		t.Fatal(err)
	}
	send := func(document, message string) (string, error) {
		return b.ai.StartChat(ctx, ChatRequest{ThreadID: thread.ID, Harness: "fake", Message: message,
			Scope: ai.Scope{ProjectID: project, DocumentID: document}})
	}
	b.end(b.send(thread.ID, "First question"))
	run, err := send(second.ID, "Continue here")
	if err != nil {
		t.Fatal(err)
	}
	b.end(run)
	runs := b.driver.requests()
	if len(runs) != 2 || runs[0].Scope.DocumentID != first.ID || runs[1].Scope.DocumentID != second.ID ||
		runs[1].ThreadID != thread.ID || runs[1].SessionID != "sess-fake" || len(runs[1].History) != 2 ||
		!strings.Contains(runs[1].Prompt, second.Title) || strings.Contains(runs[1].Prompt, first.Title) {
		t.Fatal("file switch lost the thread, history or current file context")
	}
	if _, err := send(outside.ID, "Cross project"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("accepted a document from another project: %v", err)
	}
	page, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: project, AllDocuments: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].DocumentID != second.ID || page.Items[0].MessageCount != 4 {
		t.Fatalf("project history changed after invalid request: %+v, %v", page, err)
	}
	run, err = send("", "Now work across the folder")
	if err != nil {
		t.Fatal(err)
	}
	b.end(run)
	if last := b.driver.requests()[2]; last.Scope.DocumentID != "" || last.Scope.ProjectID != project || len(last.History) != 4 {
		t.Fatal("explicit project scope retained a stale document")
	}
}

func TestStoredDelegationTimeline(t *testing.T) {
	t.Parallel()
	run := ai.Run{Status: chat.StatusDone, Events: []ai.Event{
		{Kind: "thinking", Text: "First"},
		{Kind: "mcp", ToolName: "edzet_delegate_task", CallID: "delegate-a", Status: "Running", Arguments: `{"title":"Review"}`},
		{Kind: "thinking", Text: "First\nThen"},
		{Kind: "tool", ToolName: "Read", CallID: "read", Status: "Running"},
		{Kind: "mcp", ToolName: "edzet_delegate_task", CallID: "delegate-b", Status: "Failed"},
		{Kind: "mcp", ToolName: "edzet_delegate_task", CallID: "delegate-a", Status: "Done"},
		{Kind: "thinking", Text: "First\nThen\nFinally"},
	}}
	var items []activityItem
	if err := json.Unmarshal(RedactActivity(runActivity(run)), &items); err != nil || len(items) != 6 ||
		items[0].Text != "First" || items[1].CallID != "delegate-a" || items[1].Status != "Done" ||
		!strings.Contains(items[1].Arguments, "Review") || items[2].Text != "Then" ||
		items[3].Status != "Done" || items[4].Status != "Failed" || items[5].Text != "Finally" {
		t.Fatalf("stored activity = %+v, %v", items, err)
	}
}

func TestUnlinkedChatCrossFolderOperationAndSubagents(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	second, err := b.w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Reject invalid unlinked thread creation/listing combinations.
	doc, err := b.w.CreateDocument(ctx, model.Document{ProjectID: b.folder.Workspace.ID, Title: "Memo", Kind: model.DocumentNote})
	if err != nil {
		t.Fatal(err)
	}
	for name, req := range map[string]chat.CreateThreadRequest{
		"unlinked with document": {Unlinked: true, DocumentID: doc.ID},
		"unlinked with project":  {Unlinked: true, ProjectID: b.folder.Workspace.ID},
	} {
		if _, err := b.chats.CreateThread(ctx, req); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: got %v, want ErrValidation", name, err)
		}
	}
	if _, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{Unlinked: true, ProjectID: b.folder.Workspace.ID}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("unlinked list with projectId: got %v", err)
	}

	unlinked, err := b.chats.CreateThread(ctx, chat.CreateThreadRequest{Unlinked: true, Harness: "fake"})
	if err != nil || unlinked.ProjectID != "" || unlinked.DocumentID != "" || !unlinked.SubagentsOn {
		t.Fatalf("unlinked thread = %+v, %v", unlinked, err)
	}
	page, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{Unlinked: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != unlinked.ID {
		t.Fatalf("list unlinked = %+v, %v", page, err)
	}

	// Send a turn: scope stays empty while prompt lists all visible folders.
	runID, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: unlinked.ID, Harness: "fake", Message: "Summarize both folders"})
	if err != nil {
		t.Fatal(err)
	}
	b.end(runID)
	reqs := b.driver.requests()
	last := reqs[len(reqs)-1]
	if last.Scope.ProjectID != "" || last.Scope.DocumentID != "" || last.ThreadID != unlinked.ID || !last.Delegation {
		t.Fatalf("unlinked run = %+v", last)
	}
	for _, want := range []string{
		"This chat is unlinked (not tied to one folder)",
		"projectId=" + b.folder.Workspace.ID,
		"projectId=" + second.Workspace.ID,
	} {
		if !strings.Contains(last.Prompt, want) {
			t.Errorf("unlinked run prompt missing %q:\n%s", want, last.Prompt)
		}
	}

	// Sub-agents work cleanly from an unlinked chat.
	sub := b.delegate(unlinked.ID, DelegateRequest{Task: "Compare notes", Role: "research", Mode: chat.ModeWait, TimeoutMs: 20000})
	if sub.Status != chat.StatusDone {
		t.Fatalf("unlinked subagent = %+v", sub)
	}

	// Schedules cleanly reject unlinked chats while live.
	release := b.driver.hold("unlinked-sched")
	defer release()
	liveRun := b.send(unlinked.ID, "HOLD:unlinked-sched")
	if _, err := b.ai.Schedule(ctx, unlinked.ID, liveRun, ScheduleRequest{Task: "Check later", DelaySeconds: 60}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("schedule on unlinked chat: got %v, want ErrValidation", err)
	}
	release()
	b.end(liveRun)
}

func TestReplaceHistoryResetsSessionSeedsNextTurnAndBlocksWhileBusy(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	// Turn 1 establishes a provider session.
	b.end(b.send(thread.ID, "First real turn"))
	stored, err := b.chats.GetThread(ctx, thread.ID)
	if err != nil || stored.Sessions["fake"] != "sess-fake" {
		t.Fatalf("expected stored session before edit, got %+v, %v", stored.Sessions, err)
	}

	// Drain earlier chat:changed events.
	for len(b.changed) > 0 {
		<-b.changed
	}

	// Replace history with human-crafted turns (English + Dhivehi RTL).
	crafted, err := b.chats.ReplaceHistory(ctx, thread.ID, []chat.EditableMessage{
		{Role: "user", Text: "Use a crisp journalistic tone."},
		{Role: "assistant", Text: "Understood — I will write in a crisp journalistic tone."},
		{Role: "user", Text: "ދިވެހިން ޚުލާޞާ ލިޔެދީ"},
	})
	if err != nil || len(crafted) != 3 {
		t.Fatalf("ReplaceHistory = %+v, %v", crafted, err)
	}
	for i, m := range crafted {
		if m.Seq != i+1 || m.Origin != chat.OriginSynthetic || m.Status != chat.StatusDone {
			t.Fatalf("crafted[%d] = %+v", i, m)
		}
	}
	select {
	case ev := <-b.changed:
		if ev.Operation != "messages" || ev.ThreadID != thread.ID || ev.RunID != "" {
			t.Fatalf("unexpected change event: %+v", ev)
		}
	default:
		t.Fatal("ReplaceHistory did not emit chat:changed")
	}

	// Cached provider sessions must be cleared and History() must return crafted turns in order.
	afterEdit, err := b.chats.GetThread(ctx, thread.ID)
	if err != nil || len(afterEdit.Sessions) != 0 {
		t.Fatalf("sessions not cleared after ReplaceHistory: %+v, %v", afterEdit.Sessions, err)
	}
	hist, err := b.chats.History(ctx, thread.ID)
	if err != nil || len(hist) != 3 || hist[0].Role != "user" || hist[1].Role != "assistant" || hist[2].Text != "ދިވެހި ޚުލާޞާ ލިޔެދީ" {
		if len(hist) != 3 || hist[2].Text != "ދިވެހިން ޚުލާޞާ ލިޔެދީ" {
			t.Fatalf("History() = %+v, %v", hist, err)
		}
	}

	// Next turn MUST start with an empty SessionID and pass the exact crafted history.
	b.end(b.send(thread.ID, "Now write the opening paragraph"))
	reqs := b.driver.requests()
	next := reqs[len(reqs)-1]
	if next.SessionID != "" {
		t.Fatalf("next turn reused stale SessionID %q after ReplaceHistory", next.SessionID)
	}
	if len(next.History) != 3 || next.History[0].Text != "Use a crisp journalistic tone." ||
		next.History[1].Text != "Understood — I will write in a crisp journalistic tone." ||
		next.History[2].Text != "ދިވެހިން ޚުލާޞާ ލިޔެދީ" {
		t.Fatalf("next turn history = %+v", next.History)
	}

	// Reject editing while a turn is actively running.
	release := b.driver.hold("busy-edit")
	defer release()
	busyRun := b.send(thread.ID, "HOLD:busy-edit")
	if _, err := b.chats.ReplaceHistory(ctx, thread.ID, []chat.EditableMessage{{Role: "user", Text: "Blocked"}}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("ReplaceHistory while busy: got %v, want ErrConflict", err)
	}
	release()
	b.end(busyRun)

	// Reject editing a sub-agent thread.
	task := b.delegate(thread.ID, DelegateRequest{Task: "child", Mode: chat.ModeWait, TimeoutMs: 20000})
	if _, err := b.chats.ReplaceHistory(ctx, b.task(task.TaskID).ChildThreadID, []chat.EditableMessage{{Role: "user", Text: "No"}}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ReplaceHistory on subagent: got %v, want ErrValidation", err)
	}
}
