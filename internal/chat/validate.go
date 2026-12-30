package chat

import (
	"encoding/base64"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/model"
)

const (
	maxTitleRunes   = 200
	autoTitleRunes  = 60
	maxQueryRunes   = 200
	maxTaskTitle    = 120
	maxRequestID    = 64
	DefaultPageSize = 50
	MaxPageSize     = 100
)

var (
	harnessID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,120}$`)
	sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	requestID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
)

func invalid(message string) error {
	return &model.Error{Code: model.ErrValidation, Message: message}
}

// CleanTitle trims a thread title and rejects control characters and titles
// over 200 characters.
func CleanTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if !utf8.ValidString(title) || utf8.RuneCountInString(title) > maxTitleRunes || strings.ContainsFunc(title, unicode.IsControl) {
		return "", invalid("chat titles are up to 200 characters without control characters")
	}
	return title, nil
}

// TitleFromMessage names a thread after its first message.
func TitleFromMessage(text string) string {
	line := strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if runes := []rune(line); len(runes) > autoTitleRunes {
		line = strings.TrimSpace(string(runes[:autoTitleRunes]))
	}
	if line == "" {
		return "New chat"
	}
	return line
}

// SkillMode normalizes a skills mode. Anything but auto is manual.
func SkillMode(mode string) string {
	if strings.TrimSpace(mode) == "auto" {
		return "auto"
	}
	return "manual"
}

func ValidSkillMode(mode string) bool { return mode == "manual" || mode == "auto" }

func ValidHarness(id string) bool { return harnessID.MatchString(id) }

func ValidSession(id string) bool { return sessionID.MatchString(id) }

func ValidRole(role string) bool { return slices.Contains(Roles, role) }

// CleanQuery trims a title search.
func CleanQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxQueryRunes {
		return "", invalid("search text is up to 200 characters")
	}
	return query, nil
}

// PageSize applies the default and the bounds of a list limit.
func PageSize(limit, fallback, maximum int) (int, error) {
	if limit == 0 {
		return fallback, nil
	}
	if limit < 0 || limit > maximum {
		return 0, invalid("limit is out of range")
	}
	return limit, nil
}

// Task is a validated sub-agent request.
type Task struct {
	Text, Title, Role, Mode, ClientRequestID string
	TimeoutMs                                int
}

// CleanTask validates what a model passes to start a sub-agent and fills in
// the defaults.
func CleanTask(task Task) (Task, error) {
	if strings.TrimSpace(task.Text) == "" || len(task.Text) > MaxTaskBytes || !utf8.ValidString(task.Text) {
		return Task{}, invalid("task is required, up to 16 KiB of text")
	}
	title, err := CleanTitle(task.Title)
	if err != nil || utf8.RuneCountInString(title) > maxTaskTitle {
		return Task{}, invalid("title is up to 120 characters without control characters")
	}
	if title == "" {
		title = TitleFromMessage(task.Text)
	}
	task.Title = title
	if task.Role == "" {
		task.Role = "general"
	}
	if !ValidRole(task.Role) {
		return Task{}, invalid("role must be general, research, review or image")
	}
	switch task.Mode {
	case "":
		task.Mode = ModeAsync
	case ModeAsync, ModeWait:
	default:
		return Task{}, invalid("mode must be async or wait")
	}
	if task.TimeoutMs == 0 {
		task.TimeoutMs = DefaultWaitMs
	}
	if task.TimeoutMs < 1000 || task.TimeoutMs > MaxWaitMs {
		return Task{}, invalid("timeoutMs must be 1000 to 45000")
	}
	if task.ClientRequestID != "" && !requestID.MatchString(task.ClientRequestID) {
		return Task{}, invalid("clientRequestId is up to 64 letters, digits, dots, colons, dashes or underscores")
	}
	return task, nil
}

// Clip cuts text to at most limit bytes on a character boundary.
func Clip(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}

// Summary is the start of a result, small enough for a status reply.
func Summary(result string) string {
	summary, clipped := Clip(strings.TrimSpace(result), MaxSummaryBytes-3)
	if clipped {
		summary += "..."
	}
	return summary
}

// WorkState maps a task status to what the parent can do with it.
func WorkState(status string) string {
	if status == StatusQueued || status == StatusRunning {
		return WorkWorking
	}
	return WorkResultAvailable
}

// EncodeCursor and DecodeCursor carry a list position as an opaque string.
func EncodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "\x00")))
}

func DecodeCursor(cursor string, parts int) ([]string, error) {
	if len(cursor) > 512 {
		return nil, invalid("invalid cursor")
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, invalid("invalid cursor")
	}
	values := strings.Split(string(data), "\x00")
	if len(values) != parts {
		return nil, invalid("invalid cursor")
	}
	return values, nil
}

// CleanEditableMessages validates a human-authored conversation history before
// replacing a thread's stored messages.
func CleanEditableMessages(messages []EditableMessage) ([]EditableMessage, error) {
	if len(messages) > MaxEditableMessages {
		return nil, invalid("conversation history can contain at most 200 messages")
	}
	cleaned := make([]EditableMessage, 0, len(messages))
	total := 0
	for _, msg := range messages {
		if msg.Role != "user" && msg.Role != "assistant" {
			return nil, invalid("each message role must be user or assistant")
		}
		if !utf8.ValidString(msg.Text) {
			return nil, invalid("message text must be valid UTF-8")
		}
		text := strings.TrimSpace(msg.Text)
		if text == "" {
			return nil, invalid("each message must contain text")
		}
		if len(text) > MaxEditableMessageBytes {
			return nil, invalid("each message can be at most 64 KiB")
		}
		total += len(text)
		if total > MaxMessageBytes {
			return nil, invalid("edited conversation history exceeds 1 MiB")
		}
		cleaned = append(cleaned, EditableMessage{
			ID:   strings.TrimSpace(msg.ID),
			Role: msg.Role,
			Text: text,
		})
	}
	return cleaned, nil
}
