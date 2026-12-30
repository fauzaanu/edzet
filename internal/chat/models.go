// Package chat holds the types and validation of persistent chat threads and
// sub-agent tasks. It imports no storage, Wails or MCP code.
package chat

import (
	"encoding/json"

	"edzet/internal/model"
)

type Relation string

const (
	RelationChat     Relation = "chat"
	RelationSubagent Relation = "subagent"
)

// Sub-agent task states. A task is live while queued or running.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusDone      = "done"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"

	WorkWorking         = "working"
	WorkResultAvailable = "result_available"

	ModeAsync = "async"
	ModeWait  = "wait"

	CancelledByUser  = "user"
	CancelledByAgent = "agent"

	// OriginWake marks the reply of a turn that finished sub-agents started.
	OriginWake      = "wake"
	OriginScheduled = "scheduled"
	// OriginSynthetic marks a human-crafted or edited historical turn.
	OriginSynthetic = "synthetic"
)

// Sub-agent limits. They are constants, not settings.
const (
	MaxDepth              = 1
	MaxConcurrentChildren = 3
	MaxChildrenPerRoot    = 20
	MaxTaskBytes          = 16 << 10
	MaxWaitMs             = 45000
	DefaultWaitMs         = 30000
	MaxResultBytes        = 256 << 10
	MaxSummaryBytes       = 2 << 10
	// HistoryWindow is how many stored messages a turn sends as history. The
	// database keeps every message.
	HistoryWindow           = 50
	MaxMessageBytes         = 1 << 20
	MaxActivityBytes        = 64 << 10
	MaxEditableMessages     = 200
	MaxEditableMessageBytes = 64 << 10
)

var Roles = []string{"general", "research", "review", "image"}

// Reasons an Error carries for sub-agent tools.
const (
	ReasonDepthLimit          = "depth_limit"
	ReasonNotEnabled          = "not_enabled"
	ReasonReadOnly            = "read_only"
	ReasonLimitReached        = "limit_reached"
	ReasonProviderUnavailable = "provider_unavailable"
	ReasonModelInvalid        = "model_invalid"
	ReasonTaskNotFound        = "task_not_found"
	ReasonNotCancellable      = "not_cancellable"
)

// Error is a domain error with a machine-readable reason.
type Error struct {
	Code    model.ErrorCode `json:"code"`
	Message string          `json:"message"`
	Reason  string          `json:"reason,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Unwrap lets callers that know only model.Error read the code and message.
func (e *Error) Unwrap() error { return &model.Error{Code: e.Code, Message: e.Message} }

func Refuse(code model.ErrorCode, reason, message string) *Error {
	return &Error{Code: code, Message: message, Reason: reason}
}

const (
	ScheduleTargetExisting  = "existing_thread"
	ScheduleTargetNewThread = "new_thread"
)

type Schedule struct {
	ID               string    `json:"id"`
	ProjectID        string    `json:"projectId,omitempty"`
	ThreadID         string    `json:"threadId,omitempty"`
	TargetMode       string    `json:"targetMode,omitempty"`
	DocumentID       string    `json:"documentId,omitempty"`
	Title            string    `json:"title,omitempty"`
	Task             string    `json:"task"`
	DueAt            string    `json:"dueAt"`
	Paused           bool      `json:"paused,omitempty"`
	Harness          string    `json:"harness,omitempty"`
	Model            string    `json:"model,omitempty"`
	Effort           string    `json:"effort,omitempty"`
	SkillMode        string    `json:"skillMode,omitempty"`
	SkillNames       *[]string `json:"skillNames,omitempty"`
	SubagentsEnabled bool      `json:"subagentsEnabled,omitempty"`
	ThreadTitle      string    `json:"threadTitle,omitempty"`
	ProjectName      string    `json:"projectName,omitempty"`
	ChainDepth       int       `json:"-"`
	SourceThreadID   string    `json:"-"`
	CreatedAt        string    `json:"createdAt,omitempty"`
	UpdatedAt        string    `json:"updatedAt,omitempty"`
}

type ListSchedulesRequest struct {
	ProjectID     string `json:"projectId,omitempty"`
	IncludePaused bool   `json:"includePaused,omitempty"`
}

type CreateScheduleRequest struct {
	ProjectID        string    `json:"projectId"`
	ThreadID         string    `json:"threadId,omitempty"`
	TargetMode       string    `json:"targetMode,omitempty"`
	DocumentID       string    `json:"documentId,omitempty"`
	Title            string    `json:"title,omitempty"`
	Task             string    `json:"task"`
	DelaySeconds     int       `json:"delaySeconds,omitempty"`
	RunAt            string    `json:"runAt,omitempty"`
	Harness          string    `json:"harness,omitempty"`
	Model            string    `json:"model,omitempty"`
	Effort           string    `json:"effort,omitempty"`
	SkillMode        string    `json:"skillMode,omitempty"`
	SkillNames       *[]string `json:"skillNames,omitempty"`
	SubagentsEnabled *bool     `json:"subagentsEnabled,omitempty"`
}

type UpdateScheduleRequest struct {
	Title        *string `json:"title,omitempty"`
	Task         *string `json:"task,omitempty"`
	DueAt        *string `json:"dueAt,omitempty"`
	DelaySeconds *int    `json:"delaySeconds,omitempty"`
	Paused       *bool   `json:"paused,omitempty"`
	TargetMode   *string `json:"targetMode,omitempty"`
	Harness      *string `json:"harness,omitempty"`
	Model        *string `json:"model,omitempty"`
	Effort       *string `json:"effort,omitempty"`
}

type Thread struct {
	Schedule       *Schedule `json:"schedule,omitempty"`
	ID             string    `json:"id"`
	ProjectID      string    `json:"projectId"`
	DocumentID     string    `json:"documentId"`
	ParentThreadID string    `json:"parentThreadId"`
	Relation       Relation  `json:"relation"`
	RootThreadID   string    `json:"rootThreadId"`
	Depth          int       `json:"depth"`
	Title          string    `json:"title"`
	SkillMode      string    `json:"skillMode"`
	// SkillNames is nil for every skill and empty for none.
	SkillNames    *[]string `json:"skillNames"`
	SubagentsOn   bool      `json:"subagentsEnabled"`
	Harness       string    `json:"harness"`
	Model         string    `json:"model"`
	Effort        string    `json:"effort"`
	MessageCount  int       `json:"messageCount"`
	CreatedAt     string    `json:"createdAt"`
	UpdatedAt     string    `json:"updatedAt"`
	LastMessageAt string    `json:"lastMessageAt,omitempty"`
	ArchivedAt    string    `json:"archivedAt,omitempty"`
	ChainDepth    int       `json:"-"`
	// Sessions maps a harness to its provider session for this thread.
	Sessions map[string]string `json:"sessions,omitempty"`
}

type AttachmentRef struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

type Message struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
	Seq      int    `json:"seq"`
	Role     string `json:"role"`
	Text     string `json:"text"`
	Harness  string `json:"harness,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
	RunID    string `json:"runId,omitempty"`
	// Status is done, failed or cancelled for a reply.
	Status      string          `json:"status,omitempty"`
	Origin      string          `json:"origin,omitempty"`
	Error       string          `json:"error,omitempty"`
	Attachments []AttachmentRef `json:"attachments"`
	// Activity is a JSON array of redacted activity items, in the shape the
	// chat shows: {kind, callId, toolName, arguments, status} or {kind, text}.
	Activity  json.RawMessage `json:"activity"`
	Thoughts  json.RawMessage `json:"thoughts"`
	CreatedAt string          `json:"createdAt"`
}

type Subagent struct {
	TaskID          string `json:"taskId"`
	ParentThreadID  string `json:"parentThreadId"`
	ChildThreadID   string `json:"childThreadId"`
	ParentRunID     string `json:"parentRunId"`
	ChildRunID      string `json:"childRunId"`
	ClientRequestID string `json:"-"`
	Role            string `json:"role"`
	Mode            string `json:"mode"`
	Title           string `json:"title"`
	Task            string `json:"task"`
	Harness         string `json:"harness"`
	Model           string `json:"model"`
	Effort          string `json:"effort"`
	Status          string `json:"status"`
	WorkState       string `json:"workState"`
	// Summary is the start of the result. Result is the stored result.
	Summary         string `json:"summary"`
	Result          string `json:"-"`
	ResultTruncated bool   `json:"resultTruncated"`
	Error           string `json:"error"`
	CancelledBy     string `json:"cancelledBy,omitempty"`
	Delivered       bool   `json:"delivered"`
	CreatedAt       string `json:"createdAt"`
	StartedAt       string `json:"startedAt,omitempty"`
	FinishedAt      string `json:"finishedAt,omitempty"`
}

// Live reports a task that has not settled.
func (s Subagent) Live() bool { return s.Status == StatusQueued || s.Status == StatusRunning }

type ListThreadsRequest struct {
	ProjectID  string `json:"projectId"`
	DocumentID string `json:"documentId"`
	// Unlinked lists standalone chats not tied to a single project folder.
	Unlinked bool `json:"unlinked,omitempty"`
	// AllDocuments lists the whole project instead of one document scope.
	AllDocuments     bool   `json:"allDocuments,omitempty"`
	Query            string `json:"query"`
	IncludeSubagents bool   `json:"includeSubagents"`
	IncludeArchived  bool   `json:"includeArchived"`
	Cursor           string `json:"cursor"`
	Limit            int    `json:"limit"`
}

type ThreadPage struct {
	Items      []Thread `json:"items"`
	NextCursor string   `json:"nextCursor,omitempty"`
}

// MessagePage lists messages newest first. NextCursor pages to older ones.
type MessagePage struct {
	Items      []Message `json:"items"`
	NextCursor string    `json:"nextCursor,omitempty"`
}

type CreateThreadRequest struct {
	ProjectID   string    `json:"projectId"`
	DocumentID  string    `json:"documentId"`
	Unlinked    bool      `json:"unlinked,omitempty"`
	Title       string    `json:"title"`
	SkillMode   string    `json:"skillMode"`
	SkillNames  *[]string `json:"skillNames"`
	SubagentsOn *bool     `json:"subagentsEnabled"`
	Harness     string    `json:"harness"`
	Model       string    `json:"model"`
	Effort      string    `json:"effort"`
}

// EditableMessage is one turn in History Edit Mode.
type EditableMessage struct {
	ID   string `json:"id,omitempty"`
	Role string `json:"role"`
	Text string `json:"text"`
}

// ThreadSettings patches a thread. A nil field is left as it is. SkillNames
// applies only with SetSkillNames, so it can be reset to nil (every skill).
type ThreadSettings struct {
	SkillMode     *string   `json:"skillMode,omitempty"`
	SetSkillNames bool      `json:"setSkillNames,omitempty"`
	SkillNames    *[]string `json:"skillNames,omitempty"`
	SubagentsOn   *bool     `json:"subagentsEnabled,omitempty"`
	Harness       *string   `json:"harness,omitempty"`
	Model         *string   `json:"model,omitempty"`
	Effort        *string   `json:"effort,omitempty"`
}

type DeleteResult struct {
	ThreadID        string `json:"threadId"`
	SubagentThreads int    `json:"subagentThreads"`
	Messages        int    `json:"messages"`
}

// LegacyMessage is one message of a transcript saved in localStorage.
type LegacyMessage struct {
	Role     string          `json:"role"`
	Text     string          `json:"text"`
	Harness  string          `json:"harness,omitempty"`
	Model    string          `json:"model,omitempty"`
	Error    string          `json:"error,omitempty"`
	At       float64         `json:"at,omitempty"`
	Files    []AttachmentRef `json:"files,omitempty"`
	Activity json.RawMessage `json:"activity,omitempty"`
	Thoughts json.RawMessage `json:"thoughts,omitempty"`
}

// LegacyConversation is one edzet.chat.v1.* localStorage entry.
type LegacyConversation struct {
	SourceKey           string            `json:"sourceKey"`
	ProjectID           string            `json:"projectId"`
	DocumentID          string            `json:"documentId"`
	Messages            []LegacyMessage   `json:"messages"`
	Sessions            map[string]string `json:"sessions"`
	AntigravityProtocol string            `json:"antigravityProtocol"`
	Skills              *[]string         `json:"skills"`
	SkillMode           string            `json:"skillMode"`
}

type ImportedChat struct {
	SourceKey string `json:"sourceKey"`
	// ThreadID is empty when the entry was skipped.
	ThreadID string `json:"threadId"`
	// Outcome is imported, already_imported, empty or project_missing.
	Outcome string `json:"outcome"`
}

type ImportResult struct {
	Imported int            `json:"imported"`
	Skipped  int            `json:"skipped"`
	Items    []ImportedChat `json:"items"`
}

const (
	ChangedEvent  = "chat:changed"
	SubagentEvent = "chat:subagent"
)

// Changed is the chat:changed payload. Operation is remote (phone turn started), created, updated,
// deleted, messages or wake. RunID names the run a messages, remote or wake change
// belongs to.
type Changed struct {
	ThreadID   string   `json:"threadId"`
	ProjectID  string   `json:"projectId"`
	DocumentID string   `json:"documentId"`
	Relation   Relation `json:"relation"`
	Operation  string   `json:"operation"`
	RunID      string   `json:"runId,omitempty"`
	UpdatedAt  string   `json:"updatedAt"`
}

// SubagentChanged is the chat:subagent payload, sent on every task transition.
type SubagentChanged struct {
	Subagent
	UpdatedAt string `json:"updatedAt"`
}
