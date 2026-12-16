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
