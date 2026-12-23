package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

func TestSteerChatIdleBehavesLikeStartChat(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	runID, err := b.ai.SteerChat(ctx, ChatRequest{
		ThreadID: thread.ID,
		Harness:  "fake",
		Message:  "Hello on idle thread",
	})
	if err != nil {
		t.Fatalf("SteerChat on idle thread failed: %v", err)
	}
	b.end(runID)

	msgs := b.messages(thread.ID)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "assistant" || msgs[0].Status != chat.StatusDone {
		t.Fatalf("unexpected assistant message: %+v", msgs[0])
	}
	if msgs[1].Role != "user" || msgs[1].Text != "Hello on idle thread" {
		t.Fatalf("unexpected user message: %+v", msgs[1])
	}
}

func TestSteerChatInterruptsActiveRunWithoutStoppingOrCancellingSchedule(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	release := b.driver.hold("steer")
	defer release()
	firstRun := b.send(thread.ID, "HOLD:steer")

	sched, err := b.ai.Schedule(ctx, thread.ID, firstRun, ScheduleRequest{
		Task:         "Keep this pending schedule alive",
		DelaySeconds: 300,
	})
	if err != nil {
		t.Fatalf("Schedule failed: %v", err)
	}

	secondRun, err := b.ai.SteerChat(ctx, ChatRequest{
		ThreadID: thread.ID,
		Harness:  "fake",
		Message:  "Pivot to the new direction",
	})
	if err != nil {
		t.Fatalf("SteerChat on active thread failed: %v", err)
	}
	if secondRun == "" || secondRun == firstRun {
		t.Fatalf("expected a new run ID, got %q (first=%q)", secondRun, firstRun)
	}
	b.end(secondRun)

	b.ai.mu.Lock()
	stopped := b.ai.stopped[thread.ID]
	b.ai.mu.Unlock()
	if stopped {
		t.Fatal("SteerChat must not mark thread as user-stopped")
	}

	updated, err := b.chats.GetThread(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	if updated.Schedule == nil || updated.Schedule.ID != sched.ID {
		t.Fatalf("SteerChat must not cancel pending thread schedule; got %+v", updated.Schedule)
	}

	msgs := b.messages(thread.ID)
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages (user1, cancelled1, user2, done2), got %d: %+v", len(msgs), msgs)
	}
	// Newest first: done2, user2, cancelled1, user1.
	if msgs[0].Role != "assistant" || msgs[0].Status != chat.StatusDone || msgs[0].RunID != secondRun {
		t.Fatalf("unexpected newest reply: %+v", msgs[0])
	}
	if msgs[1].Role != "user" || msgs[1].Text != "Pivot to the new direction" {
		t.Fatalf("unexpected steered user message: %+v", msgs[1])
	}
	if msgs[2].Role != "assistant" || msgs[2].Status != chat.StatusCancelled || msgs[2].RunID != firstRun {
		t.Fatalf("expected first reply to be cancelled, got %+v", msgs[2])
	}
}

func TestChatRunForScheduledContinuationSlimPrompt(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	const skillName = "demo-skill"
	const skillBody = "FULL_SKILL_MD_INSTRUCTIONS_BODY"
	readCalls := 0
	b.ai.SetSkills(func() []ai.SkillSummary {
		return []ai.SkillSummary{{Name: skillName, Description: "Demo skill"}}
	})
	b.ai.SetSkillReader(func(name string) (string, error) {
		readCalls++
		return skillBody, nil
	})

	selected := []string{skillName}
	baseReq := ChatRequest{
		Scope:      ai.Scope{ProjectID: thread.ProjectID},
		Harness:    "fake",
		SkillMode:  ai.SkillModeManual,
		SkillNames: &selected,
		Message:    "Check status and report back",
	}

	// Resumed scheduled session: slim prompt, no SKILL.md body read or injected, no folderBlock.
	contReq := baseReq
	contReq.SessionID = "sess-existing"
	contRun, err := b.ai.chatRunFor(ctx, contReq, threadTurn{
		threadID:   thread.ID,
		delegation: true,
		origin:     chat.OriginScheduled,
	})
	if err != nil {
		t.Fatalf("chatRunFor continuation failed: %v", err)
	}
	if readCalls != 0 {
		t.Fatalf("expected loadSkillBodies to be skipped for scheduled continuation, got %d reads", readCalls)
	}
	if !strings.Contains(contRun.Prompt, "Active folder:") || !strings.Contains(contRun.Prompt, "Scheduled task:\nCheck status and report back") {
		t.Fatalf("unexpected slim scheduled prompt: %q", contRun.Prompt)
	}
	if strings.Contains(contRun.Prompt, skillBody) {
		t.Fatalf("scheduled continuation prompt must not contain skill body: %q", contRun.Prompt)
	}
	if strings.Contains(contRun.Prompt, "You are the Edzet writing assistant.") || strings.Contains(contRun.Prompt, "edzet_schedule_task") {
		t.Fatalf("scheduled continuation prompt must omit full workspace preamble: %q", contRun.Prompt)
	}

	// Fresh scheduled session (empty SessionID): full workspace scoping & skill bodies intact.
	freshRun, err := b.ai.chatRunFor(ctx, baseReq, threadTurn{
		threadID:   thread.ID,
		delegation: true,
		origin:     chat.OriginScheduled,
	})
	if err != nil {
		t.Fatalf("chatRunFor fresh scheduled session failed: %v", err)
	}
	if readCalls != 1 {
		t.Fatalf("expected loadSkillBodies to run for fresh scheduled session, got %d reads", readCalls)
	}
	if !strings.Contains(freshRun.Prompt, "You are the Edzet writing assistant.") {
		t.Fatalf("fresh scheduled prompt missing assistant preamble: %q", freshRun.Prompt)
	}
	if !strings.Contains(freshRun.Prompt, skillBody) {
		t.Fatalf("fresh scheduled prompt missing skill body: %q", freshRun.Prompt)
	}
	if !strings.Contains(freshRun.Prompt, "Scheduled task:\nCheck status and report back") {
		t.Fatalf("fresh scheduled prompt missing scheduled task block: %q", freshRun.Prompt)
	}
}

func TestSteerChatReservationBlocksCompetingTurnsAndCleansUp(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	release := b.driver.hold("steer-race")
	defer release()
	firstRun := b.send(thread.ID, "HOLD:steer-race")

	// Schedule a due task on the same thread.
	if _, err := b.ai.Schedule(ctx, thread.ID, firstRun, ScheduleRequest{
		Task:         "Competing scheduled task",
		DelaySeconds: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// Start SteerChat; while it is steering, a competing StartChat, runDue, or wake must not steal the thread.
	steerDone := make(chan struct {
		runID string
		err   error
	}, 1)
	go func() {
		id, err := b.ai.SteerChat(ctx, ChatRequest{
			ThreadID: thread.ID,
			Harness:  "fake",
			Message:  "Steered message wins",
		})
		steerDone <- struct {
			runID string
			err   error
		}{id, err}
	}()

	// Race runDue and wake concurrently while SteerChat is in flight.
	_ = b.ai.runDue(ctx, time.Now().Add(time.Minute))
	b.ai.wake(thread.ID)

	res := <-steerDone
	if res.err != nil || res.runID == "" {
		t.Fatalf("SteerChat failed: %q %v", res.runID, res.err)
	}
	b.end(res.runID)

	// Verify steering reservation is cleared after SteerChat finishes.
	b.ai.mu.Lock()
	stillSteering := b.ai.steering[thread.ID]
	b.ai.mu.Unlock()
	if stillSteering {
		t.Fatal("steering reservation was not cleared after SteerChat")
	}

	// Verify steering reservation is also cleared if SteerChat fails (e.g. cancelled ctx).
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := b.ai.SteerChat(cancelCtx, ChatRequest{
		ThreadID: thread.ID,
		Harness:  "nonexistent-harness",
		Message:  "Should fail cleanly",
	}); err == nil {
		t.Fatal("expected SteerChat to fail with nonexistent harness")
	}
	b.ai.mu.Lock()
	stillSteering = b.ai.steering[thread.ID]
	b.ai.mu.Unlock()
	if stillSteering {
		t.Fatal("steering reservation leaked after failed SteerChat")
	}
}

func TestSteerChatConcurrentStartChatRace(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	thread := b.thread()

	for i := 0; i < 10; i++ {
		startRes := make(chan struct {
			id  string
			err error
		}, 1)
		steerRes := make(chan struct {
			id  string
			err error
		}, 1)
		go func() {
			id, err := b.ai.StartChat(ctx, ChatRequest{
				ThreadID: thread.ID,
				Harness:  "fake",
				Message:  "concurrent start",
			})
			startRes <- struct {
				id  string
				err error
			}{id, err}
		}()
		go func() {
			id, err := b.ai.SteerChat(ctx, ChatRequest{
				ThreadID: thread.ID,
				Harness:  "fake",
				Message:  "concurrent steer",
			})
			steerRes <- struct {
				id  string
				err error
			}{id, err}
		}()
		sr := <-startRes
		tr := <-steerRes
		if tr.err != nil {
			t.Fatalf("iter %d: SteerChat should always succeed when racing StartChat, got %v", i, tr.err)
		}
		if sr.id != "" {
			b.end(sr.id)
		}
		if tr.id != "" {
			b.end(tr.id)
		}
		b.ai.mu.Lock()
		leaked := b.ai.steering[thread.ID] || b.ai.active[thread.ID] != ""
		b.ai.mu.Unlock()
		if leaked {
			t.Fatalf("iter %d: leaked steering or active state", i)
		}
	}
}
