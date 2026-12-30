package chat

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"edzet/internal/model"
)

func TestTitles(t *testing.T) {
	if title, err := CleanTitle("  ސިޓީ draft  "); err != nil || title != "ސިޓީ draft" {
		t.Fatalf("title = %q, %v", title, err)
	}
	for _, bad := range []string{strings.Repeat("a", 201), "line\nbreak", "bad\xff"} {
		if _, err := CleanTitle(bad); !errors.Is(err, model.ErrValidation) {
			t.Errorf("CleanTitle(%q) = %v", bad, err)
		}
	}
	if got := TitleFromMessage("  \n\t "); got != "New chat" {
		t.Errorf("empty title = %q", got)
	}
	long := TitleFromMessage(strings.Repeat("ހ", 80) + "\nsecond line")
	if utf8.RuneCountInString(long) != 60 || !utf8.ValidString(long) {
		t.Errorf("auto title has %d characters", utf8.RuneCountInString(long))
	}
	if got := TitleFromMessage("Write\n a   letter"); got != "Write a letter" {
		t.Errorf("auto title = %q", got)
	}
}

func TestCleanTask(t *testing.T) {
	task, err := CleanTask(Task{Text: "Find sources"})
	if err != nil || task.Role != "general" || task.Mode != ModeAsync || task.TimeoutMs != DefaultWaitMs || task.Title != "Find sources" {
		t.Fatalf("defaults = %+v, %v", task, err)
	}
	for name, bad := range map[string]Task{
		"empty":      {Text: "  "},
		"too long":   {Text: strings.Repeat("a", MaxTaskBytes+1)},
		"role":       {Text: "x", Role: "implementation"},
		"mode":       {Text: "x", Mode: "later"},
		"short wait": {Text: "x", TimeoutMs: 999},
		"long wait":  {Text: "x", TimeoutMs: MaxWaitMs + 1},
		"request id": {Text: "x", ClientRequestID: "has space"},
		"long id":    {Text: "x", ClientRequestID: strings.Repeat("a", 65)},
		"title":      {Text: "x", Title: strings.Repeat("a", 121)},
	} {
		if _, err := CleanTask(bad); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := CleanTask(Task{Text: strings.Repeat("a", MaxTaskBytes), Role: "image", Mode: ModeWait, TimeoutMs: MaxWaitMs, ClientRequestID: "req-1:a.b"}); err != nil {
		t.Fatal(err)
	}
}

func TestClipSummaryAndCursor(t *testing.T) {
	text := strings.Repeat("ހ", 2000) // two bytes each
	clipped, cut := Clip(text, 1001)
	if !cut || len(clipped) != 1000 || !utf8.ValidString(clipped) {
		t.Fatalf("clip kept %d bytes, cut=%v", len(clipped), cut)
	}
	if summary := Summary(text); len(summary) > MaxSummaryBytes || !strings.HasSuffix(summary, "...") || !utf8.ValidString(summary) {
		t.Fatalf("summary is %d bytes", len(summary))
	}
	if Summary(" short ") != "short" {
		t.Fatal("short summary changed")
	}
	parts, err := DecodeCursor(EncodeCursor("2026-01-01", "id"), 2)
	if err != nil || parts[0] != "2026-01-01" || parts[1] != "id" {
		t.Fatalf("cursor = %v, %v", parts, err)
	}
	for _, bad := range []string{"***", EncodeCursor("one"), strings.Repeat("a", 600)} {
		if _, err := DecodeCursor(bad, 2); !errors.Is(err, model.ErrValidation) {
			t.Errorf("DecodeCursor(%q) = %v", bad, err)
		}
	}
}

func TestErrorKeepsCodeAndReason(t *testing.T) {
	var err error = Refuse(model.ErrValidation, ReasonDepthLimit, "no")
	var domain *model.Error
	if !errors.Is(err, model.ErrValidation) || !errors.As(err, &domain) || domain.Message != "no" {
		t.Fatalf("error does not read as a model error: %v", err)
	}
	var refused *Error
	if !errors.As(err, &refused) || refused.Reason != ReasonDepthLimit {
		t.Fatal("reason lost")
	}
	if WorkState(StatusRunning) != WorkWorking || WorkState(StatusFailed) != WorkResultAvailable {
		t.Fatal("work state")
	}
	if n, err := PageSize(0, 25, 100); n != 25 || err != nil {
		t.Fatal("default page size")
	}
	if _, err := PageSize(101, 25, 100); err == nil {
		t.Fatal("oversized page accepted")
	}
}

func TestCleanEditableMessages(t *testing.T) {
	cleaned, err := CleanEditableMessages([]EditableMessage{
		{ID: "  msg-1 ", Role: "user", Text: "  Hello  "},
		{Role: "assistant", Text: "  ސަލާމް  "},
	})
	if err != nil || len(cleaned) != 2 || cleaned[0].ID != "msg-1" || cleaned[0].Text != "Hello" || cleaned[1].Text != "ސަލާމް" {
		t.Fatalf("cleaned = %+v, %v", cleaned, err)
	}
	if empty, err := CleanEditableMessages(nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty = %+v, %v", empty, err)
	}
	for name, bad := range map[string][]EditableMessage{
		"bad role":    {{Role: "system", Text: "hi"}},
		"empty text":  {{Role: "user", Text: "   \n\t  "}},
		"bad utf8":    {{Role: "assistant", Text: "bad\xffutf8"}},
		"too big msg": {{Role: "user", Text: strings.Repeat("a", MaxEditableMessageBytes+1)}},
		"too many":    make([]EditableMessage, MaxEditableMessages+1),
	} {
		if name == "too many" {
			for i := range bad {
				bad[i] = EditableMessage{Role: "user", Text: "ok"}
			}
		}
		if _, err := CleanEditableMessages(bad); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: got %v, want ErrValidation", name, err)
		}
	}
	var huge []EditableMessage
	chunk := strings.Repeat("x", MaxEditableMessageBytes)
	for range 17 {
		huge = append(huge, EditableMessage{Role: "user", Text: chunk})
	}
	if _, err := CleanEditableMessages(huge); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("total over 1 MiB: got %v, want ErrValidation", err)
	}
}
