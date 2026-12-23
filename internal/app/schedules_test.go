package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"edzet/internal/model"
)

func TestScheduledChatRunsOnceAfterCurrentReply(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()
	release := b.driver.hold("image")
	defer release()
	run := b.send(thread.ID, "HOLD:image")
	req := ScheduleRequest{Task: "Check the generated image and finish the slide", DelaySeconds: 1}
	item, err := b.ai.Schedule(ctx, thread.ID, run, req)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := b.ai.Schedule(ctx, thread.ID, run, req); err != nil || same != item {
		t.Fatalf("duplicate: %+v %v", same, err)
	}
	if err := b.ai.runDue(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(b.driver.requests()) > 1 {
		t.Fatal("started while chat was busy")
	}
	release()
	b.end(run)
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); b.ai.RunSchedules(workerCtx) }()
	defer func() { cancel(); <-done }()
	resumed := b.wakeRun()
	b.end(resumed)
	if err := b.ai.runDue(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	runs := b.driver.requests()
	if len(runs) != 2 || !strings.Contains(runs[0].Prompt, "edzet_schedule_task") || !strings.Contains(runs[1].Prompt, req.Task) || runs[1].SessionID != "sess-fake" || len(runs[1].History) != 2 || runs[1].ThreadID != thread.ID || runs[1].Dir != b.folder.Path {
		t.Fatalf("wrong continuation: %+v", runs)
	}
	if msgs := b.messages(thread.ID); len(msgs) != 3 || msgs[0].Origin != chat.OriginScheduled {
		t.Fatalf("messages: %+v", msgs)
	}
	if t1, err := b.chats.GetThread(ctx, thread.ID); err != nil || t1.Schedule != nil {
		t.Fatal("schedule still pending")
	}
}

func TestScheduleCancellationAndValidation(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()
	release := b.driver.hold("busy")
	defer release()
	run := b.send(thread.ID, "HOLD:busy")
	for _, bad := range []ScheduleRequest{{Task: "x"}, {Task: "x", DelaySeconds: -3}, {Task: "x", RunAt: "2020-01-01T00:00:00Z"}, {Task: "x", DelaySeconds: 2, RunAt: "invalid"}, {DelaySeconds: 2}, {Task: "password=private", DelaySeconds: 60}} {
		if _, err := b.ai.Schedule(ctx, thread.ID, run, bad); err == nil {
			t.Fatal("invalid schedule accepted")
		}
	}
	req := ScheduleRequest{Task: "Verify progress", RunAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	other := b.thread()
	if _, err := b.ai.Schedule(ctx, other.ID, run, req); err == nil {
		t.Fatal("cross-thread schedule")
	}
	item, err := b.ai.Schedule(ctx, thread.ID, run, req)
	if err != nil {
		t.Fatal(err)
	}
	if removed, err := b.chats.CancelSchedule(ctx, other.ID, item.ID); err != nil || removed {
		t.Fatal("cross-thread cancellation")
	}
	if removed, err := b.chats.CancelSchedule(ctx, thread.ID, item.ID); err != nil || !removed {
		t.Fatal("cancel failed")
	}
	if _, err := b.ai.Schedule(ctx, thread.ID, run, req); err != nil {
		t.Fatal(err)
	}
	if err := b.ai.CancelRun(run); err != nil {
		t.Fatal(err)
	}
	b.end(run)
	if next, err := b.chats.store().NextSchedule(ctx); err != nil || !next.IsZero() {
		t.Fatal("stopped chat retained schedule")
	}
}

func TestScheduleStaysWithOriginatingFileAcrossProjectTurns(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()
	file, err := b.w.CreateDocument(ctx, model.Document{ProjectID: thread.ProjectID, Title: "Original", Kind: model.DocumentNote})
	if err != nil {
		t.Fatal(err)
	}
	release := b.driver.hold("follow")
	defer release()
	run, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: thread.ID, Harness: "fake", Message: "HOLD:follow",
		Scope: ai.Scope{ProjectID: thread.ProjectID, DocumentID: file.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: thread.ID, Harness: "fake", Message: "Overlapping turn",
		Scope: ai.Scope{ProjectID: thread.ProjectID}}); err == nil {
		t.Fatal("a concurrent turn replaced the live file context")
	}
	if _, err := b.ai.Schedule(ctx, thread.ID, run, ScheduleRequest{Task: "Check progress", DelaySeconds: 60}); err != nil {
		t.Fatal(err)
	}
	release()
	b.end(run)
	next, err := b.ai.StartChat(ctx, ChatRequest{ThreadID: thread.ID, Harness: "fake", Message: "Different task",
		Scope: ai.Scope{ProjectID: thread.ProjectID}})
	if err != nil {
		t.Fatal(err)
	}
	b.end(next)
	if err := b.ai.runDue(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.end(b.wakeRun())
	runs := b.driver.requests()
	if len(runs) != 3 || runs[1].Scope.DocumentID != "" || runs[2].Scope.DocumentID != file.ID || runs[2].ThreadID != thread.ID {
		t.Fatal("scheduled follow-up changed file or thread")
	}
}

func TestScheduleCRUDNewThreadAndRunNow(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	// Create a new_thread schedule via CreateSchedule.
	sched, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:    thread.ProjectID,
		TargetMode:   chat.ScheduleTargetNewThread,
		Title:        "Morning summary",
		Task:         "Summarize open notes",
		DelaySeconds: 3600,
		Harness:      "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sched.TargetMode != chat.ScheduleTargetNewThread || sched.ThreadID != "" {
		t.Fatalf("unexpected schedule: %+v", sched)
	}

	// Pause, update, resume, list.
	if paused, err := b.ai.SetSchedulePaused(ctx, sched.ID, true); err != nil || !paused.Paused {
		t.Fatalf("pause failed: %+v %v", paused, err)
	}
	newTask := "Summarize updated notes"
	unpaused := false
	if updated, err := b.ai.UpdateSchedule(ctx, sched.ID, chat.UpdateScheduleRequest{Task: &newTask, Paused: &unpaused}); err != nil || updated.Task != newTask || updated.Paused {
		t.Fatalf("update failed: %+v %v", updated, err)
	}
	items, err := b.ai.ListSchedules(ctx, chat.ListSchedulesRequest{ProjectID: thread.ProjectID, IncludePaused: true})
	if err != nil || len(items) != 1 || items[0].ID != sched.ID {
		t.Fatalf("list = %+v, %v", items, err)
	}

	// Run due for new_thread creates a fresh thread and runs it.
	if err := b.ai.runDue(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.end(b.wakeRun())
	runs := b.driver.requests()
	if len(runs) != 1 || runs[0].ThreadID == thread.ID || !strings.Contains(runs[0].Prompt, newTask) {
		t.Fatalf("new_thread run = %+v", runs)
	}

	// RunScheduleNow on existing_thread: refuses if busy without deleting schedule, then runs once idle.
	release := b.driver.hold("busy-now")
	defer release()
	busyRun := b.send(thread.ID, "HOLD:busy-now")
	existingSched, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:    thread.ProjectID,
		ThreadID:     thread.ID,
		TargetMode:   chat.ScheduleTargetExisting,
		Task:         "Send when idle",
		DelaySeconds: 3600,
		Harness:      "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ai.RunScheduleNow(ctx, existingSched.ID); err == nil {
		t.Fatal("expected busy error for RunScheduleNow")
	}
	// Schedule must still exist after busy rejection.
	if _, err := b.chats.store().GetSchedule(ctx, existingSched.ID); err != nil {
		t.Fatalf("schedule was lost on busy check: %v", err)
	}
	release()
	b.end(busyRun)

	runID, err := b.ai.RunScheduleNow(ctx, existingSched.ID)
	if err != nil || runID == "" {
		t.Fatalf("RunScheduleNow failed: %q %v", runID, err)
	}
	b.end(runID)
	if _, err := b.chats.store().GetSchedule(ctx, existingSched.ID); err == nil {
		t.Fatal("schedule still present after RunScheduleNow")
	}
}
