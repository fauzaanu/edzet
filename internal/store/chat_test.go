package store

import (
	"fmt"
	"testing"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func chatFixture(t *testing.T) (*Store, model.Project) {
	t.Helper()
	s := openTestStore(t, t.TempDir())
	project, err := s.CreateProject(t.Context(), model.Project{Name: "Vault"})
	if err != nil {
		t.Fatal(err)
	}
	return s, project
}

func newThread(t *testing.T, s *Store, thread chat.Thread) chat.Thread {
	t.Helper()
	created, err := s.CreateChatThread(t.Context(), thread)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func TestChatThreadsMessagesAndPaging(t *testing.T) {
	t.Parallel()
	s, project := chatFixture(t)
	ctx := t.Context()
	names := []string{"writing-assistant"}
	thread := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "doc-1", Title: "ސިޓީ", SkillMode: "auto", SkillNames: &names, SubagentsOn: true, Harness: "claude"})
	if thread.Relation != chat.RelationChat || thread.RootThreadID != thread.ID || thread.Depth != 0 || thread.SkillMode != "auto" ||
		thread.SkillNames == nil || len(*thread.SkillNames) != 1 || !thread.SubagentsOn || thread.MessageCount != 0 {
		t.Fatalf("thread = %+v", thread)
	}
	all := newThread(t, s, chat.Thread{ProjectID: project.ID})
	if all.SkillNames != nil || all.SkillMode != "manual" {
		t.Fatalf("defaults = %+v", all)
	}

	// The database keeps every message: 120 is past the 50 message window.
	var messages []chat.Message
	for i := 1; i <= 120; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		messages = append(messages, chat.Message{Role: role, Text: fmt.Sprint("message ", i)})
	}
	stored, err := s.AppendChatMessages(ctx, thread.ID, messages)
	if err != nil || len(stored) != 120 || stored[119].Seq != 120 {
		t.Fatalf("stored %d messages, %v", len(stored), err)
	}
	seen, cursor := 0, ""
	for {
		page, err := s.ListChatMessages(ctx, thread.ID, cursor, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range page.Items {
			if m.Seq != 120-seen {
				t.Fatalf("message %d has seq %d", seen, m.Seq)
			}
			seen++
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
		// A message added while paging does not shift the older pages.
		if _, err := s.AppendChatMessages(ctx, thread.ID, []chat.Message{{Role: "user", Text: "late"}}); err != nil {
			t.Fatal(err)
		}
	}
	if seen != 120 {
		t.Fatalf("paged %d messages", seen)
	}
	if _, err := s.ListChatMessages(ctx, thread.ID, "not a cursor", 10); err == nil {
		t.Fatal("a bad cursor was accepted")
	}

	// One reply per run.
	reply := chat.Message{Role: "assistant", Text: "done", RunID: "run-1", Status: "done", Activity: []byte(`[{"kind":"mcp"}]`)}
	for range 2 {
		if _, err := s.AppendChatMessages(ctx, thread.ID, []chat.Message{reply}); err != nil {
			t.Fatal(err)
		}
	}
	var replies int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM chat_messages WHERE run_id = 'run-1'").Scan(&replies); err != nil || replies != 1 {
		t.Fatalf("replies = %d, %v", replies, err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO chat_messages (id, thread_id, seq, role, created_at) VALUES ('dup', ?, 1, 'user', 'now')`, thread.ID); err == nil {
		t.Fatal("a duplicate seq was stored")
	}

	if err := s.SetChatSession(ctx, thread.ID, "claude", "session-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatSession(ctx, thread.ID, "claude", "session-2"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetChatThread(ctx, thread.ID)
	if err != nil || got.Sessions["claude"] != "session-2" || got.MessageCount != 123 || got.LastMessageAt == "" {
		t.Fatalf("thread = %+v, %v", got, err)
	}
	if _, err := s.GetChatThread(ctx, "missing"); errorCode(err) != model.ErrNotFound {
		t.Fatalf("missing thread: %v", err)
	}
}

func TestChatThreadListScopesSearchAndCursor(t *testing.T) {
	t.Parallel()
	s, project := chatFixture(t)
	ctx := t.Context()
	for i := range 7 {
		newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "doc", Title: fmt.Sprint("Draft 100%_", i)})
	}
	other := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "Folder chat"})
	child := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "doc", ParentThreadID: other.ID, Title: "Child"})
	if child.Relation != chat.RelationSubagent || child.Depth != 1 || child.RootThreadID != other.ID {
		t.Fatalf("child = %+v", child)
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{ProjectID: project.ID, DocumentID: "doc", Cursor: cursor, Limit: 3})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if seen[item.ID] || item.Relation != chat.RelationChat {
				t.Fatalf("unexpected item %+v", item)
			}
			seen[item.ID] = true
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if len(seen) != 7 {
		t.Fatalf("listed %d threads", len(seen))
	}
	count := func(req chat.ListThreadsRequest) int {
		t.Helper()
		req.ProjectID, req.Limit = project.ID, 50
		page, err := s.ListChatThreads(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Items)
	}
	// LIKE wildcards in a search are literal.
	if n := count(chat.ListThreadsRequest{DocumentID: "doc", Query: "100%_"}); n != 7 {
		t.Fatalf("literal search found %d", n)
	}
	if n := count(chat.ListThreadsRequest{DocumentID: "doc", Query: "1_0"}); n != 0 {
		t.Fatalf("wildcard search found %d", n)
	}
	if n := count(chat.ListThreadsRequest{}); n != 1 {
		t.Fatalf("folder scope has %d", n)
	}
	if n := count(chat.ListThreadsRequest{AllDocuments: true, IncludeSubagents: true}); n != 9 {
		t.Fatalf("project has %d", n)
	}
	other.ArchivedAt = ArchiveTimestamp()
	if _, err := s.UpdateChatThread(ctx, other); err != nil {
		t.Fatal(err)
	}
	if count(chat.ListThreadsRequest{}) != 0 || count(chat.ListThreadsRequest{IncludeArchived: true}) != 1 {
		t.Fatal("archived threads are not filtered")
	}
}

func TestChatConstraintsAndCascade(t *testing.T) {
	t.Parallel()
	s, project := chatFixture(t)
	ctx := t.Context()
	parent := newThread(t, s, chat.Thread{ProjectID: project.ID})
	child := newThread(t, s, chat.Thread{ProjectID: project.ID, ParentThreadID: parent.ID})
	for name, statement := range map[string]string{
		"chat with a parent":     `INSERT INTO chat_threads (id, project_id, parent_thread_id, relation, root_thread_id, depth, created_at, updated_at) VALUES ('a', ?1, ?2, 'chat', ?2, 0, 'n', 'n')`,
		"subagent without one":   `INSERT INTO chat_threads (id, project_id, relation, root_thread_id, depth, created_at, updated_at) VALUES ('b', ?1, 'subagent', 'b', 1, 'n', 'n')`,
		"depth two":              `INSERT INTO chat_threads (id, project_id, parent_thread_id, relation, root_thread_id, depth, created_at, updated_at) VALUES ('c', ?1, ?2, 'subagent', ?2, 2, 'n', 'n')`,
		"unknown project":        `INSERT INTO chat_threads (id, project_id, root_thread_id, created_at, updated_at) VALUES ('d', 'nope', 'd', 'n', 'n')`,
		"subagent at depth zero": `INSERT INTO chat_threads (id, project_id, parent_thread_id, relation, root_thread_id, depth, created_at, updated_at) VALUES ('e', ?1, ?2, 'subagent', ?2, 0, 'n', 'n')`,
	} {
		if _, err := s.db.ExecContext(ctx, statement, project.ID, parent.ID); err == nil {
			t.Errorf("%s was stored", name)
		}
	}

	task, err := s.CreateChatSubagent(ctx, chat.Subagent{ParentThreadID: parent.ID, ChildThreadID: child.ID, Role: "general", Mode: "async",
		Title: "Research", Task: "Find it", Harness: "codex", ClientRequestID: "req-1"})
	if err != nil || task.Status != chat.StatusQueued || task.WorkState != chat.WorkWorking {
		t.Fatalf("task = %+v, %v", task, err)
	}
	// The same request id cannot start a second task, and empty ids may repeat.
	second := newThread(t, s, chat.Thread{ProjectID: project.ID, ParentThreadID: parent.ID})
	if _, err := s.CreateChatSubagent(ctx, chat.Subagent{ParentThreadID: parent.ID, ChildThreadID: second.ID, Role: "general", Mode: "async", Task: "x", Harness: "codex", ClientRequestID: "req-1"}); errorCode(err) != model.ErrValidation {
		t.Fatalf("duplicate request id: %v", err)
	}
	for range 2 {
		thread := newThread(t, s, chat.Thread{ProjectID: project.ID, ParentThreadID: parent.ID})
		if _, err := s.CreateChatSubagent(ctx, chat.Subagent{ParentThreadID: parent.ID, ChildThreadID: thread.ID, Role: "image", Mode: "wait", Task: "x", Harness: "codex"}); err != nil {
			t.Fatal(err)
		}
	}
	if found, ok, err := s.ChatSubagentByRequest(ctx, parent.ID, "req-1"); err != nil || !ok || found.TaskID != task.TaskID {
		t.Fatalf("by request = %+v, %v, %v", found, ok, err)
	}
	if _, ok, err := s.ChatSubagentByRequest(ctx, parent.ID, "other"); err != nil || ok {
		t.Fatal("found a task for an unused request id")
	}
	if live, total, err := s.CountChatSubagents(ctx, parent.ID); err != nil || live != 3 || total != 3 {
		t.Fatalf("counts = %d, %d, %v", live, total, err)
	}

	if err := s.StartChatSubagent(ctx, task.TaskID, "child-run"); err != nil {
		t.Fatal(err)
	}
	if settled, err := s.FinishChatSubagent(ctx, task.TaskID, chat.StatusDone, "result", false, "", false); err != nil || !settled {
		t.Fatalf("finish = %v, %v", settled, err)
	}
	// A task settles once.
	if settled, err := s.FinishChatSubagent(ctx, task.TaskID, chat.StatusFailed, "", false, "late", false); err != nil || settled {
		t.Fatalf("second finish = %v, %v", settled, err)
	}
	pending, err := s.PendingChatSubagents(ctx, parent.ID)
	if err != nil || len(pending) != 1 || pending[0].Result != "result" || pending[0].Delivered {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if n, err := s.MarkChatSubagentsDelivered(ctx, task.TaskID); err != nil || n != 1 {
		t.Fatalf("marked %d, %v", n, err)
	}
	if n, err := s.MarkChatSubagentsDelivered(ctx, task.TaskID); err != nil || n != 0 {
		t.Fatalf("marked twice: %d, %v", n, err)
	}
	if failed, err := s.FailLiveChatSubagents(ctx, "closed"); err != nil || failed != 2 {
		t.Fatalf("failed %d, %v", failed, err)
	}

	if _, err := s.AppendChatMessages(ctx, child.ID, []chat.Message{{Role: "user", Text: "task"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordChatImport(ctx, "edzet.chat.v1.x", parent.ID); err != nil {
		t.Fatal(err)
	}
	deleted, err := s.DeleteChatThread(ctx, parent.ID)
	if err != nil || deleted.SubagentThreads != 4 || deleted.Messages != 1 {
		t.Fatalf("deleted = %+v, %v", deleted, err)
	}
	for _, table := range []string{"chat_threads", "chat_messages", "chat_subagents", "chat_thread_sessions"} {
		var rows int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&rows); err != nil || rows != 0 {
			t.Fatalf("%s keeps %d rows, %v", table, rows, err)
		}
	}
	// A deleted thread's import is not offered again.
	if imported, err := s.ChatImported(ctx, "edzet.chat.v1.x"); err != nil || !imported {
		t.Fatalf("imported = %v, %v", imported, err)
	}
	if _, err := s.DeleteChatThread(ctx, parent.ID); errorCode(err) != model.ErrNotFound {
		t.Fatalf("second delete: %v", err)
	}
}

func TestListChatThreadsMatchesMessageBody(t *testing.T) {
	t.Parallel()
	s, project := chatFixture(t)
	ctx := t.Context()
	t1 := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "General chat"})
	t2 := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "Other chat"})
	if _, err := s.AppendChatMessages(ctx, t1.ID, []chat.Message{{Role: "user", Text: "Discuss quarterly budget forecast"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendChatMessages(ctx, t2.ID, []chat.Message{{Role: "user", Text: "Unrelated topic"}}); err != nil {
		t.Fatal(err)
	}
	page, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{
		ProjectID:    project.ID,
		AllDocuments: true,
		Query:        "budget forecast",
		Limit:        10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != t1.ID {
		t.Fatalf("expected message body match for %s, got %+v", t1.ID, page.Items)
	}
}

func TestUnlinkedChatThreadsAndProjectCascade(t *testing.T) {
	s, project := chatFixture(t)
	ctx := t.Context()

	linked := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "Linked chat"})
	unlinked := newThread(t, s, chat.Thread{Title: "Cross-folder chat", SubagentsOn: true})
	if unlinked.ProjectID != "" || unlinked.DocumentID != "" || unlinked.Relation != chat.RelationChat {
		t.Fatalf("unlinked = %+v", unlinked)
	}
	child := newThread(t, s, chat.Thread{ParentThreadID: unlinked.ID, Title: "Unlinked child"})
	if child.ProjectID != "" || child.Relation != chat.RelationSubagent || child.RootThreadID != unlinked.ID {
		t.Fatalf("unlinked child = %+v", child)
	}

	// Project list returns only linked threads; unlinked list returns only unlinked top-level threads.
	projPage, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{ProjectID: project.ID, AllDocuments: true, Limit: 50})
	if err != nil || len(projPage.Items) != 1 || projPage.Items[0].ID != linked.ID {
		t.Fatalf("project threads = %+v, %v", projPage, err)
	}
	unlinkedPage, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{Unlinked: true, Limit: 50})
	if err != nil || len(unlinkedPage.Items) != 1 || unlinkedPage.Items[0].ID != unlinked.ID {
		t.Fatalf("unlinked threads = %+v, %v", unlinkedPage, err)
	}
	withChildren, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{Unlinked: true, IncludeSubagents: true, Limit: 50})
	if err != nil || len(withChildren.Items) != 2 {
		t.Fatalf("unlinked with children = %+v, %v", withChildren, err)
	}

	// Deleting the project cascades to linked threads but leaves unlinked threads untouched.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM projects WHERE id = ?", project.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetChatThread(ctx, linked.ID); errorCode(err) != model.ErrNotFound {
		t.Fatalf("linked thread survived project delete: %v", err)
	}
	if got, err := s.GetChatThread(ctx, unlinked.ID); err != nil || got.ProjectID != "" {
		t.Fatalf("unlinked thread lost on project delete: %+v, %v", got, err)
	}
}

func TestReplaceChatHistoryResetsSessionsAndPreservesUnchanged(t *testing.T) {
	s, project := chatFixture(t)
	ctx := t.Context()

	thread := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "New chat"})
	orig, err := s.AppendChatMessages(ctx, thread.ID, []chat.Message{
		{Role: "user", Text: "Original question", RunID: "run-1"},
		{Role: "assistant", Text: "Original answer", Harness: "claude", Model: "sonnet", RunID: "run-1", Status: chat.StatusDone},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatSession(ctx, thread.ID, "claude", "sess-claude-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatSession(ctx, thread.ID, "codex", "sess-codex-1"); err != nil {
		t.Fatal(err)
	}

	// Keep the first message unchanged, edit the second, and append a synthetic pair.
	replaced, err := s.ReplaceChatHistory(ctx, thread.ID, []chat.EditableMessage{
		{ID: orig[0].ID, Role: "user", Text: "Original question"},
		{ID: orig[1].ID, Role: "assistant", Text: "Hand-edited answer"},
		{Role: "user", Text: "ދިވެހި ސުވާލު"},
		{Role: "assistant", Text: "ދިވެހި ޖަވާބު"},
	})
	if err != nil || len(replaced) != 4 {
		t.Fatalf("replaced = %+v, %v", replaced, err)
	}
	if replaced[0].ID != orig[0].ID || replaced[0].Seq != 1 || replaced[0].Origin != "" || replaced[0].RunID != "run-1" {
		t.Fatalf("unchanged message lost metadata: %+v", replaced[0])
	}
	if replaced[1].ID == orig[1].ID || replaced[1].Seq != 2 || replaced[1].Origin != chat.OriginSynthetic || replaced[1].Status != chat.StatusDone {
		t.Fatalf("edited message not marked synthetic: %+v", replaced[1])
	}
	if replaced[2].Seq != 3 || replaced[2].Origin != chat.OriginSynthetic || replaced[3].Seq != 4 || replaced[3].Origin != chat.OriginSynthetic {
		t.Fatalf("new messages = %+v %+v", replaced[2], replaced[3])
	}

	got, err := s.GetChatThread(ctx, thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sessions) != 0 {
		t.Fatalf("cached sessions were not cleared: %+v", got.Sessions)
	}
	if got.MessageCount != 4 || got.Title != "Original question" {
		t.Fatalf("thread after replace = %+v", got)
	}

	// Clearing all messages leaves an empty history.
	cleared, err := s.ReplaceChatHistory(ctx, thread.ID, nil)
	if err != nil || len(cleared) != 0 {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
	got, err = s.GetChatThread(ctx, thread.ID)
	if err != nil || got.MessageCount != 0 || got.LastMessageAt != "" {
		t.Fatalf("thread after clear = %+v, %v", got, err)
	}
}
