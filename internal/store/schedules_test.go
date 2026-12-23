package store

import (
	"testing"
	"time"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func TestSchedulesUpgradeAndRestart(t *testing.T) {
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
