package store

import (
	"testing"
	"time"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func TestSchedulesUpgradeAndRestart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	project, err := s.CreateProject(ctx, model.Project{Name: "Folder"})
	if err != nil {
		t.Fatal(err)
	}
	thread := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "Follow-up"})
	if _, err := s.db.ExecContext(ctx, "DROP TRIGGER chat_cancel_on_archive; DROP TABLE chat_schedules; PRAGMA user_version=14"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, dir)
	due := time.Now().Add(time.Minute)
	item, err := s.ScheduleChat(ctx, thread.ID, "Check result", due)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, dir)
	got, err := s.GetChatThread(ctx, thread.ID)
	if err != nil || got.Schedule == nil || *got.Schedule != item {
		t.Fatalf("lost schedule: %+v %v", got, err)
	}
	if ids, err := s.DueChats(ctx, due.Add(-time.Nanosecond)); err != nil || len(ids) != 0 {
		t.Fatal("early dispatch")
	}
	if ids, err := s.DueChats(ctx, due); err != nil || len(ids) != 1 || ids[0] != thread.ID {
		t.Fatal("missing due chat")
	}
	got.ArchivedAt = ArchiveTimestamp()
	if got, err = s.UpdateChatThread(ctx, got); err != nil || got.Schedule != nil {
		t.Fatal("archive did not cancel")
	}
	got.ArchivedAt = ""
	if _, err = s.UpdateChatThread(ctx, got); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ScheduleChat(ctx, thread.ID, "Check again", due); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeleteChatThread(ctx, thread.ID); err != nil {
		t.Fatal(err)
	}
	if next, err := s.NextSchedule(ctx); err != nil || !next.IsZero() {
		t.Fatal("deleted thread retained schedule")
	}
}

func TestScheduleDocumentMigrationPreservesPendingFile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	project, err := s.CreateProject(ctx, model.Project{Name: "Project"})
	if err != nil {
		t.Fatal(err)
	}
	thread := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "original"})
	if _, err := s.db.ExecContext(ctx, "ALTER TABLE chat_schedules DROP COLUMN document_id; PRAGMA user_version=15"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO chat_schedules(thread_id,id,due_at,task) VALUES (?, 'pending', ?, 'Check')", thread.ID, timestamp()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, dir)
	thread.DocumentID = "other"
	if _, err := s.UpdateChatThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	if doc, ok, err := s.ClaimSchedule(ctx, thread.ID, "pending"); err != nil || !ok || doc != "original" {
		t.Fatalf("migrated file = %q, %v, %v", doc, ok, err)
	}
}

func TestSchedulesV2MigrationAndMultiScheduleCRUD(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	project, err := s.CreateProject(ctx, model.Project{Name: "Workspace"})
	if err != nil {
		t.Fatal(err)
	}
	thread := newThread(t, s, chat.Thread{ProjectID: project.ID, DocumentID: "doc-a", Title: "Alpha", Harness: "claude", Model: "sonnet"})
	// Simulate v18 schema with an existing schedule row.
	if _, err := s.db.ExecContext(ctx, `
		DROP TRIGGER IF EXISTS chat_cancel_on_archive;
		DROP TABLE chat_schedules;
		CREATE TABLE chat_schedules (
			thread_id TEXT PRIMARY KEY REFERENCES chat_threads(id) ON DELETE CASCADE,
			id TEXT NOT NULL UNIQUE,
			due_at TEXT NOT NULL,
			task TEXT NOT NULL,
			document_id TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO chat_schedules(thread_id, id, due_at, task, document_id) VALUES (?, 'legacy-1', ?, 'Follow up', 'doc-a');
		PRAGMA user_version = 18;
	`, thread.ID, time.Now().Add(time.Hour).UTC().Format(timestampFormat)); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = openTestStore(t, dir)
	migrated, err := s.GetSchedule(ctx, "legacy-1")
	if err != nil {
		t.Fatalf("migrated schedule missing: %v", err)
	}
	if migrated.ProjectID != project.ID || migrated.ThreadID != thread.ID || migrated.TargetMode != chat.ScheduleTargetExisting ||
		migrated.DocumentID != "doc-a" || migrated.Title != "Alpha" || migrated.Task != "Follow up" || migrated.ProjectName != "Workspace" || migrated.ThreadTitle != "Alpha" {
		t.Fatalf("unexpected migrated schedule: %+v", migrated)
	}

	// Create a second standalone new_thread schedule in the same project.
	due2 := time.Now().Add(2 * time.Hour).UTC().Format(timestampFormat)
	created, err := s.CreateSchedule(ctx, chat.Schedule{
		ProjectID:        project.ID,
		TargetMode:       chat.ScheduleTargetNewThread,
		Title:            "Daily digest",
		Task:             "Summarize notes",
		DueAt:            due2,
		SubagentsEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ThreadID != "" || created.TargetMode != chat.ScheduleTargetNewThread {
		t.Fatalf("unexpected created schedule: %+v", created)
	}

	// Pause/resume and ListSchedules filtering.
	paused, err := s.SetSchedulePaused(ctx, created.ID, true)
	if err != nil || !paused.Paused {
		t.Fatalf("pause failed: %+v %v", paused, err)
	}
	activeList, err := s.ListSchedules(ctx, chat.ListSchedulesRequest{ProjectID: project.ID, IncludePaused: false})
	if err != nil || len(activeList) != 1 || activeList[0].ID != "legacy-1" {
		t.Fatalf("activeList = %+v, %v", activeList, err)
	}
	allList, err := s.ListSchedules(ctx, chat.ListSchedulesRequest{ProjectID: project.ID, IncludePaused: true})
	if err != nil || len(allList) != 2 {
		t.Fatalf("allList = %+v, %v", allList, err)
	}

	// UpdateSchedule.
	paused.Title = "Updated digest"
	paused.Task = "Summarize all notes"
	paused.Paused = false
	updated, err := s.UpdateSchedule(ctx, paused)
	if err != nil || updated.Title != "Updated digest" || updated.Task != "Summarize all notes" || updated.Paused {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
}

func TestClaimDueScheduleConditionalAndMultiScheduleExistingThread(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	project, err := s.CreateProject(ctx, model.Project{Name: "Workspace"})
	if err != nil {
		t.Fatal(err)
	}
	thread := newThread(t, s, chat.Thread{ProjectID: project.ID, Title: "Shared"})

	// Equal due times, whole-second RFC3339 input normalized to fixed-width UTC.
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	wholeSec := base.Format(time.RFC3339) // "2026-12-25T10:00:00Z"
	s1, err := s.CreateSchedule(ctx, chat.Schedule{
		ProjectID:  project.ID,
		ThreadID:   thread.ID,
		TargetMode: chat.ScheduleTargetExisting,
		Title:      "First",
		Task:       "Task 1",
		DueAt:      wholeSec,
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := s.CreateSchedule(ctx, chat.Schedule{
		ProjectID:  project.ID,
		ThreadID:   thread.ID,
		TargetMode: chat.ScheduleTargetExisting,
		Title:      "Second",
		Task:       "Task 2",
		DueAt:      wholeSec,
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.NextSchedule(ctx)
	if err != nil || !next.Equal(base) {
		t.Fatalf("NextSchedule = %v, %v; want %v", next, err, base)
	}

	// Pausing s1 prevents ClaimDueSchedule from claiming or deleting it.
	if _, err := s.SetSchedulePaused(ctx, s1.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimDueSchedule(ctx, s1.ID, s1.DueAt, base.Add(time.Minute)); err != nil || ok {
		t.Fatalf("paused schedule was claimed: ok=%v err=%v", ok, err)
	}
	if still, err := s.GetSchedule(ctx, s1.ID); err != nil || !still.Paused {
		t.Fatalf("paused schedule lost: %+v %v", still, err)
	}

	// Rescheduling s2 prevents ClaimDueSchedule with stale expectedDueAt.
	s2.DueAt = base.Add(2 * time.Hour).Format(time.RFC3339)
	if _, err := s.UpdateSchedule(ctx, s2); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimDueSchedule(ctx, s2.ID, s1.DueAt, base.Add(time.Minute)); err != nil || ok {
		t.Fatalf("rescheduled task was claimed with stale due_at: ok=%v err=%v", ok, err)
	}

	// Archiving the thread cleans up all existing_thread schedules on it (including paused).
	thread.ArchivedAt = ArchiveTimestamp()
	if _, err := s.UpdateChatThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	remaining, err := s.ListSchedules(ctx, chat.ListSchedulesRequest{ProjectID: project.ID, IncludePaused: true})
	if err != nil || len(remaining) != 0 {
		t.Fatalf("archive did not clean up all existing_thread schedules: %+v %v", remaining, err)
	}
}

func TestSchemaV19UpgradeMissingColumnsAndUserMessageResetsScheduleDepth(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	project, err := s.CreateProject(ctx, model.Project{Name: "Upgrade"})
	if err != nil {
		t.Fatal(err)
	}
	thread, err := s.CreateChatThread(ctx, chat.Thread{ProjectID: project.ID, Title: "Chat"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetThreadChainDepth(ctx, thread.ID, 9); err != nil {
		t.Fatal(err)
	}
	sched, err := s.CreateSchedule(ctx, chat.Schedule{
		ProjectID:      project.ID,
		ThreadID:       thread.ID,
		SourceThreadID: thread.ID,
		TargetMode:     chat.ScheduleTargetExisting,
		Task:           "Pending follow-up",
		DueAt:          time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		ChainDepth:     10,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Appending a user message resets both the thread chain depth and any pending schedule's chain depth.
	if _, err := s.AppendChatMessages(ctx, thread.ID, []chat.Message{{Role: "user", Text: "User intervention"}}); err != nil {
		t.Fatal(err)
	}
	reloadedThread, err := s.GetChatThread(ctx, thread.ID)
	if err != nil || reloadedThread.ChainDepth != 0 {
		t.Fatalf("expected thread ChainDepth=0 after user message, got %d (err=%v)", reloadedThread.ChainDepth, err)
	}
	reloadedSched, err := s.GetSchedule(ctx, sched.ID)
	if err != nil || reloadedSched.ChainDepth != 0 {
		t.Fatalf("expected pending schedule ChainDepth=0 after user message, got %d (err=%v)", reloadedSched.ChainDepth, err)
	}

	// Simulate an earlier pre-release v19 database missing scheduled_chain_depth.
	if _, err := s.db.ExecContext(ctx, "ALTER TABLE chat_threads DROP COLUMN scheduled_chain_depth"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openTestStore(t, dir)
	if _, err := reopened.GetChatThread(ctx, thread.ID); err != nil {
		t.Fatalf("GetChatThread failed after v19 in-place column upgrade: %v", err)
	}
}
