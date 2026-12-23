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

func TestScheduleTimestampNormalizationAndNextSchedule(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	// Whole-second timestamp (e.g. from Settings UI) and fractional-second timestamp.
	whole := time.Now().UTC().Truncate(time.Second).Add(2 * time.Hour)
	frac := whole.Add(500 * time.Millisecond)

	s1, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:  thread.ProjectID,
		TargetMode: chat.ScheduleTargetNewThread,
		Title:      "Whole second",
		Task:       "Check whole second",
		RunAt:      whole.Format(time.RFC3339),
		Harness:    "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:  thread.ProjectID,
		TargetMode: chat.ScheduleTargetNewThread,
		Title:      "Fractional second",
		Task:       "Check fractional second",
		RunAt:      frac.Format(time.RFC3339Nano),
		Harness:    "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := b.chats.store().NextSchedule(ctx)
	if err != nil || !next.Equal(whole) {
		t.Fatalf("NextSchedule = %v, %v; want %v", next, err, whole)
	}

	// Update s2 to an earlier whole-second timestamp and verify NextSchedule updates.
	earlier := whole.Add(-30 * time.Minute)
	earlierStr := earlier.Format(time.RFC3339)
	if _, err := b.ai.UpdateSchedule(ctx, s2.ID, chat.UpdateScheduleRequest{DueAt: &earlierStr}); err != nil {
		t.Fatal(err)
	}
	next, err = b.chats.store().NextSchedule(ctx)
	if err != nil || !next.Equal(earlier) {
		t.Fatalf("NextSchedule after update = %v, %v; want %v", next, err, earlier)
	}
	_ = s1
}

func TestResumeScheduleSkipsPausedOrRescheduledTask(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	sched, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:    thread.ProjectID,
		TargetMode:   chat.ScheduleTargetNewThread,
		Title:        "Race test",
		Task:         "Should not run if paused",
		DelaySeconds: 1,
		Harness:      "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Minute)
	dueList, err := b.chats.store().DueSchedules(ctx, now)
	if err != nil || len(dueList) != 1 {
		t.Fatalf("DueSchedules = %+v, %v", dueList, err)
	}
	// Pause after DueSchedules read it, before resumeSchedule claims it.
	if _, err := b.ai.SetSchedulePaused(ctx, sched.ID, true); err != nil {
		t.Fatal(err)
	}
	b.ai.turnMu.Lock()
	err = b.ai.resumeSchedule(ctx, dueList[0], now)
	b.ai.turnMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(b.driver.requests()) != 0 {
		t.Fatal("paused schedule executed")
	}
	if got, err := b.chats.store().GetSchedule(ctx, sched.ID); err != nil || !got.Paused {
		t.Fatalf("paused schedule was deleted or modified: %+v %v", got, err)
	}
}

func TestScheduleTitleCredentialRedaction(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	release := b.driver.hold("title-sec")
	defer release()
	run := b.send(thread.ID, "HOLD:title-sec")

	for _, secret := range []string{
		"Authorization: Bearer secret-token-12345",
		"api_key=sk-synthetic-1234567890",
		strings.Repeat("a", 201),
	} {
		if _, err := b.ai.Schedule(ctx, thread.ID, run, ScheduleRequest{
			Task:         "Check status",
			Title:        secret,
			DelaySeconds: 60,
			NewThread:    true,
		}); err == nil {
			t.Fatalf("Schedule accepted invalid title %q", secret)
		}
		if _, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
			ProjectID:    thread.ProjectID,
			TargetMode:   chat.ScheduleTargetNewThread,
			Title:        secret,
			Task:         "Check status",
			DelaySeconds: 60,
			Harness:      "fake",
		}); err == nil {
			t.Fatalf("CreateSchedule accepted invalid title %q", secret)
		}
	}
	sched, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:    thread.ProjectID,
		TargetMode:   chat.ScheduleTargetNewThread,
		Title:        "Safe title",
		Task:         "Check status",
		DelaySeconds: 60,
		Harness:      "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	badTitle := "api_key=sk-synthetic-1234567890"
	if _, err := b.ai.UpdateSchedule(ctx, sched.ID, chat.UpdateScheduleRequest{Title: &badTitle}); err == nil {
		t.Fatal("UpdateSchedule accepted secret title")
	}
}

func TestNewThreadScheduleDuplicateAndChainLimit(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	// (a) Repeated NewThread calls in the same turn are idempotent for same task, rejected for different task.
	release := b.driver.hold("dup")
	defer release()
	run := b.send(thread.ID, "HOLD:dup")
	req := ScheduleRequest{Task: "HOLD:chain-1", DelaySeconds: 60, NewThread: true, Title: "Step 1"}
	first, err := b.ai.Schedule(ctx, thread.ID, run, req)
	if err != nil {
		t.Fatal(err)
	}
	same, err := b.ai.Schedule(ctx, thread.ID, run, req)
	if err != nil || same.ID != first.ID {
		t.Fatalf("expected idempotent schedule, got %+v %v", same, err)
	}
	if _, err := b.ai.Schedule(ctx, thread.ID, run, ScheduleRequest{Task: "Different step", DelaySeconds: 60, NewThread: true}); err == nil {
		t.Fatal("expected duplicate new_thread schedule with different task to be rejected")
	}
	release()
	b.end(run)

	// (b) Autonomous chain crossing 10 scheduled turns across new_thread transitions is blocked.
	// Step 1 is already scheduled with ChainDepth=1. Run through turns 1..10.
	currentThreadID := thread.ID
	for step := 1; step <= 10; step++ {
		holdKey := "chain-" + string(rune('0'+step))
		nextKey := "chain-" + string(rune('0'+step+1))
		rel := b.driver.hold(holdKey)
		// Run due schedule.
		if err := b.ai.runDue(ctx, time.Now().Add(time.Duration(step)*time.Hour)); err != nil {
			rel()
			t.Fatalf("step %d runDue: %v", step, err)
		}
		wokeRun := b.wakeRun()
		b.ai.mu.Lock()
		currentThreadID = b.ai.threadRuns[wokeRun].threadID
		depth := b.ai.threadRuns[wokeRun].chainDepth
		b.ai.mu.Unlock()

		_, err := b.ai.Schedule(ctx, currentThreadID, wokeRun, ScheduleRequest{
			Task:         "HOLD:" + nextKey,
			DelaySeconds: 60,
			NewThread:    true,
		})
		if step < 10 {
			if err != nil {
				rel()
				t.Fatalf("step %d (depth=%d) schedule unexpectedly failed: %v", step, depth, err)
			}
		} else {
			if err == nil {
				rel()
				t.Fatal("step 10 schedule should have been blocked by autonomous chain limit")
			}
		}
		rel()
		b.end(wokeRun)
	}
}

func TestNewThreadScheduleFailureHandling(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	// Case 1: missing sidebar folder pauses the schedule instead of deleting it.
	orphan, err := b.chats.store().CreateSchedule(ctx, chat.Schedule{
		ProjectID:  "missing-project-id",
		TargetMode: chat.ScheduleTargetNewThread,
		Title:      "Orphaned",
		Task:       "Check folder",
		DueAt:      time.Now().Add(-time.Minute).UTC().Format(scheduleTimestampFormat),
		Harness:    "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.ai.runDue(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := b.chats.store().GetSchedule(ctx, orphan.ID)
	if err != nil || !got.Paused {
		t.Fatalf("expected orphaned schedule to be paused, got %+v %v", got, err)
	}

	// Case 2: provider startup failure records a failed assistant message on the created thread.
	badHarness, err := b.ai.CreateSchedule(ctx, chat.CreateScheduleRequest{
		ProjectID:    thread.ProjectID,
		TargetMode:   chat.ScheduleTargetNewThread,
		Title:        "Bad provider",
		Task:         "Run with unknown harness",
		DelaySeconds: 1,
		Harness:      "nonexistent-harness",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.ai.runDue(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Find the newly created thread and check it has a failed scheduled assistant message.
	page, err := b.chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: thread.ProjectID, AllDocuments: true})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range page.Items {
		if item.Title == badHarness.Title {
			msgs := b.messages(item.ID)
			if len(msgs) == 1 && msgs[0].Role == "assistant" && msgs[0].Origin == chat.OriginScheduled && msgs[0].Status == chat.StatusFailed {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("expected failed assistant message on newly created thread after provider startup failure")
	}
}

func TestExistingThreadScheduleInheritsCurrentSettings(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	release := b.driver.hold("inherit")
	defer release()
	run := b.send(thread.ID, "HOLD:inherit")
	if _, err := b.ai.Schedule(ctx, thread.ID, run, ScheduleRequest{Task: "Check later", DelaySeconds: 60}); err != nil {
		t.Fatal(err)
	}
	release()
	b.end(run)

	// Update the thread's model before the schedule fires.
	newModel := "updated-model"
	if _, err := b.chats.UpdateSettings(ctx, thread.ID, chat.ThreadSettings{Model: &newModel}); err != nil {
		t.Fatal(err)
	}
	if err := b.ai.runDue(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.end(b.wakeRun())
	runs := b.driver.requests()
	if len(runs) != 2 || runs[1].Model != newModel {
		t.Fatalf("expected scheduled turn to inherit updated model %q, got %+v", newModel, runs)
	}
}
