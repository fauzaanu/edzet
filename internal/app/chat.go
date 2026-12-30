package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/store"
)

// maxLegacyBatch is how many localStorage transcripts one import call takes.
const maxLegacyBatch = 50

// Chats owns the chat threads kept in SQLite: their messages, provider
// sessions and settings. The desktop and the MCP server both go through it.
type Chats struct {
	workspace *Workspace
	emit      func(chat.Changed)
	// beforeDelete stops the live sub-agents of a thread about to be deleted.
	beforeDelete func(ctx context.Context, threadID string)
	// defaultSkillsForKind returns the enabled skills that default on for a
	// document kind (e.g. "presentation").
	defaultSkillsForKind func(kind string) []string
	// onScheduleCancelled notifies AI when a pending schedule is explicitly cancelled.
	onScheduleCancelled func(threadID string)
	// isThreadBusy reports whether a thread currently has an active, starting, or steering turn.
	isThreadBusy func(threadID string) bool
}

// NewChats returns the chat service of a workspace. emit may be nil.
func NewChats(workspace *Workspace, emit func(chat.Changed)) *Chats {
	return &Chats{workspace: workspace, emit: emit}
}

// SetDefaultSkillsForKind supplies a lookup for enabled skills that should be
// preselected once when a new thread is created for a given document kind.
func (c *Chats) SetDefaultSkillsForKind(fn func(kind string) []string) {
	c.defaultSkillsForKind = fn
}

func (c *Chats) store() *store.Store { return c.workspace.store }

func (c *Chats) changed(t chat.Thread, operation, runID string) {
	if c.emit != nil {
		c.emit(chat.Changed{ThreadID: t.ID, ProjectID: t.ProjectID, DocumentID: t.DocumentID, Relation: t.Relation,
			Operation: operation, RunID: runID, UpdatedAt: t.UpdatedAt})
	}
}

// visibleProject accepts a project the user can see: the open folder or a
// sidebar card. Without an open vault any registered project is accepted, as
// for the MCP create tools.
func (c *Chats) visibleProject(ctx context.Context, projectID string) error {
	if projectID == "" {
		return invalid("projectId is required")
	}
	if c.workspace.OpenVaultPath() == "" {
		_, err := c.workspace.GetProject(ctx, projectID)
		return err
	}
	if _, err := c.workspace.SidebarFolder(ctx, projectID); errors.Is(err, model.ErrNotFound) {
		return invalid("the project is not a folder in the Edzet sidebar")
	} else if err != nil {
		return err
	}
	return nil
}

func (c *Chats) CreateThread(ctx context.Context, req chat.CreateThreadRequest) (chat.Thread, error) {
	return c.CreateThreadForKind(ctx, req, "")
}

// CreateThreadForKind creates a chat thread and, when SkillNames is omitted
// (nil) in manual mode, preselects enabled skills whose DefaultFor matches
// either the scoped document's kind or scopeKind (for folder-scoped chats).
func (c *Chats) CreateThreadForKind(ctx context.Context, req chat.CreateThreadRequest, scopeKind string) (chat.Thread, error) {
	if req.Unlinked {
		if req.ProjectID != "" {
			return chat.Thread{}, invalid("unlinked chats cannot specify a projectId")
		}
		if req.DocumentID != "" {
			return chat.Thread{}, invalid("unlinked chats cannot be tied to a document")
		}
	} else if err := c.visibleProject(ctx, req.ProjectID); err != nil {
		return chat.Thread{}, err
	}
	kind := strings.TrimSpace(scopeKind)
	if req.DocumentID != "" {
		doc, err := c.workspace.GetDocument(ctx, req.DocumentID)
		if err != nil {
			return chat.Thread{}, err
		}
		if doc.ProjectID != req.ProjectID || doc.DeletedAt != nil {
			return chat.Thread{}, invalid("the document is not in this project")
		}
		kind = string(doc.Kind)
	}
	title, err := chat.CleanTitle(req.Title)
	if err != nil {
		return chat.Thread{}, err
	}
	thread := chat.Thread{ProjectID: req.ProjectID, DocumentID: req.DocumentID, Title: title,
		SkillMode: req.SkillMode, SkillNames: &[]string{}, SubagentsOn: true}
	if req.SkillNames != nil {
		thread.SkillNames = req.SkillNames
	} else if chat.SkillMode(req.SkillMode) == ai.SkillModeAuto {
		thread.SkillNames = nil
	} else if kind != "" && c.defaultSkillsForKind != nil {
		if defaults := c.defaultSkillsForKind(kind); len(defaults) > 0 {
			names := slices.Clone(defaults)
			thread.SkillNames = &names
		}
	}
	if req.SubagentsOn != nil {
		thread.SubagentsOn = *req.SubagentsOn
	}
	settings := chat.ThreadSettings{Harness: &req.Harness, Model: &req.Model, Effort: &req.Effort}
	if req.SkillMode != "" {
		settings.SkillMode = &req.SkillMode
	}
	if err := applySettings(&thread, settings); err != nil {
		return chat.Thread{}, err
	}
	created, err := c.store().CreateChatThread(ctx, thread)
	if err != nil {
		return chat.Thread{}, err
	}
	c.changed(created, "created", "")
	return created, nil
}

func (c *Chats) GetThread(ctx context.Context, id string) (chat.Thread, error) {
	return c.store().GetChatThread(ctx, id)
}

// ListThreads pages a project's conversations with AllDocuments, or unlinked
// standalone conversations when req.Unlinked is true. Callers can also filter
// by the most recent document or an empty folder context.
func (c *Chats) ListThreads(ctx context.Context, req chat.ListThreadsRequest) (chat.ThreadPage, error) {
	if req.Unlinked {
		if req.ProjectID != "" {
			return chat.ThreadPage{}, invalid("unlinked list cannot specify a projectId")
		}
	} else if req.ProjectID == "" {
		return chat.ThreadPage{}, invalid("projectId is required")
	}
	var err error
	if req.Query, err = chat.CleanQuery(req.Query); err != nil {
		return chat.ThreadPage{}, err
	}
	if req.Limit, err = chat.PageSize(req.Limit, chat.DefaultPageSize, chat.MaxPageSize); err != nil {
		return chat.ThreadPage{}, err
	}
	return c.store().ListChatThreads(ctx, req)
}

// ListMessages pages a thread newest first.
func (c *Chats) ListMessages(ctx context.Context, threadID, cursor string, limit int) (chat.MessagePage, error) {
	limit, err := chat.PageSize(limit, chat.DefaultPageSize, chat.MaxPageSize)
	if err != nil {
		return chat.MessagePage{}, err
	}
	if _, err := c.store().GetChatThread(ctx, threadID); err != nil {
		return chat.MessagePage{}, err
	}
	return c.store().ListChatMessages(ctx, threadID, cursor, limit)
}

// History returns the latest messages of a thread, oldest first, as the
// history window of its next turn.
func (c *Chats) History(ctx context.Context, threadID string) ([]ai.ChatMessage, error) {
	limit := chat.HistoryWindow
	if c.workspace != nil {
		limit = c.workspace.AgentSettings(ctx).ChatHistoryWindow
	}
	page, err := c.store().ListChatMessages(ctx, threadID, "", limit)
	if err != nil {
		return nil, err
	}
	history := make([]ai.ChatMessage, 0, len(page.Items))
	total := 0
	for _, message := range page.Items {
		if strings.TrimSpace(message.Text) == "" {
			continue
		}
		// The runner takes up to 1 MiB of history. Older messages go first.
		if total += len(message.Text); total > chat.MaxMessageBytes {
			break
		}
		history = append(history, ai.ChatMessage{Role: message.Role, Text: message.Text})
	}
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}
	return history, nil
}

// appendMessages stores the messages of a run and names an untitled chat
// after its first user message.
func (c *Chats) appendMessages(ctx context.Context, threadID, runID string, messages ...chat.Message) error {
	var thread chat.Thread
	stored := 0
	err := c.store().Atomic(ctx, func(tx *store.Store) error {
		added, err := tx.AppendChatMessages(ctx, threadID, messages)
		if err != nil {
			return err
		}
		stored = len(added)
		if thread, err = tx.GetChatThread(ctx, threadID); err != nil || thread.Title != "" {
			return err
		}
		for _, message := range added {
			if message.Role == "user" {
				thread.Title = chat.TitleFromMessage(message.Text)
				thread, err = tx.UpdateChatThread(ctx, thread)
				return err
			}
		}
		return nil
	})
	if err == nil && stored != 0 {
		c.changed(thread, "messages", runID)
	}
	return err
}

func (c *Chats) setSession(ctx context.Context, threadID, harness, sessionID string) error {
	if !chat.ValidHarness(harness) || !chat.ValidSession(sessionID) {
		return nil
	}
	return c.store().SetChatSession(ctx, threadID, harness, sessionID)
}

func applySettings(thread *chat.Thread, patch chat.ThreadSettings) error {
	if patch.SkillMode != nil {
		if !chat.ValidSkillMode(*patch.SkillMode) {
			return invalid("skill mode must be manual or auto")
		}
		thread.SkillMode = *patch.SkillMode
	}
	if patch.SetSkillNames {
		thread.SkillNames = patch.SkillNames
	}
	if patch.SubagentsOn != nil {
		if thread.Relation == chat.RelationSubagent && *patch.SubagentsOn {
			return chat.Refuse(model.ErrValidation, chat.ReasonDepthLimit, "a sub-agent cannot start sub-agents")
		}
		thread.SubagentsOn = *patch.SubagentsOn
	}
	if patch.Harness != nil {
		if *patch.Harness != "" && !chat.ValidHarness(*patch.Harness) {
			return invalid("invalid AI provider")
		}
		thread.Harness = *patch.Harness
	}
	if patch.Model != nil {
		if len(*patch.Model) > 200 || !utf8.ValidString(*patch.Model) {
			return invalid("invalid model")
		}
		thread.Model = *patch.Model
	}
	if patch.Effort != nil {
		if !ai.ValidEffort(*patch.Effort) {
			return invalid("invalid thinking level")
		}
		thread.Effort = *patch.Effort
	}
	return nil
}

func (c *Chats) update(ctx context.Context, threadID string, change func(*chat.Thread) error) (chat.Thread, error) {
	var thread chat.Thread
	err := c.store().Atomic(ctx, func(tx *store.Store) error {
		current, err := tx.GetChatThread(ctx, threadID)
		if err != nil {
			return err
		}
		if err := change(&current); err != nil {
			return err
		}
		thread, err = tx.UpdateChatThread(ctx, current)
		return err
	})
	if err == nil {
		c.changed(thread, "updated", "")
	}
	return thread, err
}

// UpdateSettings patches a thread's skills, sub-agent switch and model choice.
func (c *Chats) UpdateSettings(ctx context.Context, threadID string, patch chat.ThreadSettings) (chat.Thread, error) {
	return c.update(ctx, threadID, func(thread *chat.Thread) error { return applySettings(thread, patch) })
}

func (c *Chats) RenameThread(ctx context.Context, threadID, title string) (chat.Thread, error) {
	title, err := chat.CleanTitle(title)
	if err != nil {
		return chat.Thread{}, err
	}
	if title == "" {
		return chat.Thread{}, invalid("enter a chat title")
	}
	return c.update(ctx, threadID, func(thread *chat.Thread) error {
		thread.Title = title
		return nil
	})
}

func topLevel(thread chat.Thread) error {
	if thread.Relation != chat.RelationChat {
		return invalid("a sub-agent thread belongs to its chat; archive or delete the chat instead")
	}
	return nil
}

func (c *Chats) ArchiveThread(ctx context.Context, threadID string, archived bool) (chat.Thread, error) {
	return c.update(ctx, threadID, func(thread *chat.Thread) error {
		if err := topLevel(*thread); err != nil {
			return err
		}
		switch {
		case !archived:
			thread.ArchivedAt = ""
		case thread.ArchivedAt == "":
			thread.ArchivedAt = store.ArchiveTimestamp()
		}
		return nil
	})
}

// ReplaceHistory replaces a chat thread's stored messages with human-authored
// or edited turns and clears all cached provider sessions so the next turn
// transmits the edited history cleanly.
func (c *Chats) ReplaceHistory(ctx context.Context, threadID string, messages []chat.EditableMessage) ([]chat.Message, error) {
	thread, err := c.store().GetChatThread(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if err := topLevel(thread); err != nil {
		return nil, err
	}
	if c.isThreadBusy != nil && c.isThreadBusy(threadID) {
		return nil, &model.Error{Code: model.ErrConflict, Message: "stop the active reply before editing conversation history"}
	}
	stored, err := c.store().ReplaceChatHistory(ctx, threadID, messages)
	if err != nil {
		return nil, err
	}
	if updated, err := c.store().GetChatThread(ctx, threadID); err == nil {
		c.changed(updated, "messages", "")
	}
	return stored, nil
}

// DeleteThread removes a chat with its messages and its sub-agent threads,
// stopping the sub-agents still running first.
func (c *Chats) DeleteThread(ctx context.Context, threadID string) (chat.DeleteResult, error) {
	thread, err := c.store().GetChatThread(ctx, threadID)
	if err != nil {
		return chat.DeleteResult{}, err
	}
	if err := topLevel(thread); err != nil {
		return chat.DeleteResult{}, err
	}
	if c.beforeDelete != nil {
		c.beforeDelete(ctx, threadID)
	}
	result, err := c.store().DeleteChatThread(ctx, threadID)
	if err == nil {
		thread.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		c.changed(thread, "deleted", "")
	}
	return result, err
}

// ImportLegacyChats stores transcripts the frontend read from localStorage,
// once each. The localStorage entries themselves are left alone.
func (c *Chats) ImportLegacyChats(ctx context.Context, items []chat.LegacyConversation) (chat.ImportResult, error) {
	result := chat.ImportResult{Items: []chat.ImportedChat{}}
	if len(items) > maxLegacyBatch {
		return result, invalid("import up to 50 chats per call")
	}
	for _, item := range items {
		if item.SourceKey == "" || len(item.SourceKey) > 512 || !utf8.ValidString(item.SourceKey) {
			return result, invalid("each chat needs its storage key")
		}
		outcome, thread, err := c.importLegacy(ctx, item)
		if err != nil {
			return result, err
		}
		if outcome == "imported" {
			result.Imported++
			c.changed(thread, "created", "")
		} else {
			result.Skipped++
		}
		result.Items = append(result.Items, chat.ImportedChat{SourceKey: item.SourceKey, ThreadID: thread.ID, Outcome: outcome})
	}
	return result, nil
}

func (c *Chats) importLegacy(ctx context.Context, item chat.LegacyConversation) (string, chat.Thread, error) {
	outcome := "imported"
	var thread chat.Thread
	err := c.store().Atomic(ctx, func(tx *store.Store) error {
		if done, err := tx.ChatImported(ctx, item.SourceKey); err != nil || done {
			outcome = "already_imported"
			return err
		}
		messages := legacyMessages(item.Messages)
		if _, err := tx.GetProject(ctx, item.ProjectID); errors.Is(err, model.ErrNotFound) {
			outcome = "project_missing"
		} else if err != nil {
			return err
		} else if len(messages) == 0 {
			outcome = "empty"
		}
		if outcome != "imported" {
			// Recorded so the entry is not offered again.
			return tx.RecordChatImport(ctx, item.SourceKey, "")
		}
		title := ""
		for _, message := range messages {
			if message.Role == "user" {
				title = chat.TitleFromMessage(message.Text)
				break
			}
		}
		if title == "" {
			title = chat.TitleFromMessage("")
		}
		created, err := tx.CreateChatThread(ctx, chat.Thread{ProjectID: item.ProjectID, DocumentID: item.DocumentID, Title: title,
			SkillMode: chat.SkillMode(item.SkillMode), SkillNames: item.Skills, SubagentsOn: true})
		if err != nil {
			return err
		}
		if _, err := tx.AppendChatMessages(ctx, created.ID, messages); err != nil {
			return err
		}
		for harness, session := range item.Sessions {
			if !chat.ValidHarness(harness) || !chat.ValidSession(session) || (harness == "antigravity" && item.AntigravityProtocol != "acp") {
				continue
			}
			if err := tx.SetChatSession(ctx, created.ID, harness, session); err != nil {
				return err
			}
		}
		if err := tx.RecordChatImport(ctx, item.SourceKey, created.ID); err != nil {
			return err
		}
		thread, err = tx.GetChatThread(ctx, created.ID)
		return err
	})
	return outcome, thread, err
}

func legacyMessages(items []chat.LegacyMessage) []chat.Message {
	messages := make([]chat.Message, 0, len(items))
	for _, item := range items {
		if item.Role != "user" && item.Role != "assistant" {
			continue
		}
		text, _ := chat.Clip(strings.ToValidUTF8(item.Text, ""), chat.MaxMessageBytes)
		failure, _ := chat.Clip(strings.ToValidUTF8(item.Error, ""), chat.MaxSummaryBytes)
		message := chat.Message{Role: item.Role, Text: text, Error: failure, Activity: redactActivity(item.Activity), Thoughts: legacyThoughts(item.Thoughts)}
		if chat.ValidHarness(item.Harness) {
			message.Harness = item.Harness
			message.Model, _ = chat.Clip(strings.ToValidUTF8(item.Model, ""), 200)
		}
		if item.At > 0 && item.At < 1e14 {
			message.CreatedAt = time.UnixMilli(int64(item.At)).UTC().Format("2006-01-02T15:04:05.000000000Z")
		}
		for _, file := range item.Files {
			name, _ := chat.Clip(strings.ToValidUTF8(file.Name, ""), 255)
			kind, _ := chat.Clip(strings.ToValidUTF8(file.Kind, ""), 40)
			message.Attachments = append(message.Attachments, chat.AttachmentRef{Name: name, Kind: kind, Size: max(file.Size, 0)})
		}
		messages = append(messages, message)
	}
	return messages
}

// legacyThoughts keeps thinking seconds: numbers or null.
func legacyThoughts(raw json.RawMessage) json.RawMessage {
	var values []*float64
	if len(raw) == 0 || json.Unmarshal(raw, &values) != nil || len(values) > 1024 {
		return nil
	}
	data, _ := json.Marshal(values)
	return data
}

// activityItem is one entry of a message's stored activity, in the shape the
// chat shows live.
type activityItem struct {
	Kind      string `json:"kind"`
	Text      string `json:"text,omitempty"`
	CallID    string `json:"callId,omitempty"`
	ToolName  string `json:"toolName,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Status    string `json:"status,omitempty"`
}

var activityRedactor = ai.TextRedactor()

func (item activityItem) clean() (activityItem, bool) {
	switch item.Kind {
	case "thinking":
		text, _ := chat.Clip(activityRedactor(strings.ToValidUTF8(item.Text, "")), 8<<10)
		return activityItem{Kind: "thinking", Text: text}, text != ""
	case "mcp", "tool":
		arguments := "{}"
		if strings.TrimSpace(item.Arguments) != "" {
			arguments = ai.RedactArguments(json.RawMessage(item.Arguments), activityRedactor)
		}
		name, _ := chat.Clip(activityRedactor(strings.ToValidUTF8(item.ToolName, "")), 200)
		id, _ := chat.Clip(strings.ToValidUTF8(item.CallID, ""), 128)
		status := item.Status
		if status != "Running" && status != "Done" && status != "Failed" {
			status = "Done"
		}
		return activityItem{Kind: item.Kind, CallID: id, ToolName: name, Arguments: arguments, Status: status}, name != ""
	}
	return activityItem{}, false
}

// boundActivity encodes activity within the stored size, dropping the oldest
// entries first.
func boundActivity(items []activityItem) json.RawMessage {
	for {
		data, err := json.Marshal(items)
		if err != nil || len(items) == 0 {
			return json.RawMessage("[]")
		}
		if len(data) <= chat.MaxActivityBytes {
			return data
		}
		items = items[max(1, len(items)/8):]
	}
}

// redactActivity cleans activity that came from outside the runner, such as a
// transcript saved in localStorage, before it is stored or read back.
func redactActivity(raw json.RawMessage) json.RawMessage {
	var items []activityItem
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return json.RawMessage("[]")
	}
	clean := make([]activityItem, 0, len(items))
	for _, item := range items {
		if item, ok := item.clean(); ok {
			clean = append(clean, item)
		}
	}
	return boundActivity(clean)
}

// RedactActivity returns stored activity with secrets redacted again, for
// readers outside the chat that produced it.
func RedactActivity(raw json.RawMessage) json.RawMessage { return redactActivity(raw) }

// runActivity turns the events of an ended run into a reply's activity: one
// entry per tool call with its last status, and the thinking between them.
func runActivity(run ai.Run) json.RawMessage {
	items := []activityItem{}
	calls := map[string]int{}
	var thinking string
	for _, event := range run.Events {
		switch event.Kind {
		case "thinking":
			// Match the live store. Providers may send cumulative thinking
			// across calls, or reset the text at the start of a new streak.
			if text := strings.TrimSpace(event.Text); text == "" || text == "Process step" {
				continue
			}
			segment, extends := strings.CutPrefix(event.Text, thinking)
			thinking = event.Text
			if n := len(items); n > 0 && items[n-1].Kind == "thinking" {
				if extends {
					segment = items[n-1].Text + segment
				}
				items[n-1].Text = segment
			} else if strings.TrimSpace(segment) != "" {
				items = append(items, activityItem{Kind: "thinking", Text: strings.TrimLeftFunc(segment, unicode.IsSpace)})
			}
		case "mcp", "tool":
			if index, seen := calls[event.CallID]; seen && event.CallID != "" {
				if items[index].Status == "Running" || event.Status != "Running" {
					items[index].Status = event.Status
				}
				if event.Arguments != "" {
					items[index].Arguments = event.Arguments
				}
				continue
			}
			calls[event.CallID] = len(items)
			items = append(items, activityItem{Kind: event.Kind, CallID: event.CallID, ToolName: event.ToolName,
				Arguments: event.Arguments, Status: event.Status})
		}
	}
	clean := make([]activityItem, 0, len(items))
	for _, item := range items {
		// Native tools may omit their final event. Match settleTools in the live store.
		if item.Status == "Running" {
			item.Status = "Failed"
			if item.Kind == "tool" && (run.Status == chat.StatusDone || run.Status == "completed") {
				item.Status = "Done"
			}
		}
		if item, ok := item.clean(); ok {
			clean = append(clean, item)
		}
	}
	return boundActivity(clean)
}

// replyMessage is the stored reply of an ended run.
func replyMessage(ended ai.Terminal, model, effort, origin string) chat.Message {
	text, _ := chat.Clip(ended.Run.Text, chat.MaxMessageBytes)
	failure := ""
	if ended.Run.Status == chat.StatusFailed {
		failure, _ = chat.Clip(activityRedactor(ended.Error), chat.MaxSummaryBytes)
	}
	return chat.Message{Role: "assistant", Text: text, Harness: ended.Run.Harness, Model: model, Effort: effort,
		RunID: ended.Run.RunID, Status: ended.Run.Status, Origin: origin, Error: failure, Activity: runActivity(ended.Run)}
}

func attachmentRefs(files []ai.ChatAttachment) []chat.AttachmentRef {
	refs := make([]chat.AttachmentRef, 0, len(files))
	for _, file := range files {
		ref := chat.AttachmentRef{Name: file.Name, Kind: file.Kind}
		if info, err := os.Stat(file.Path); err == nil && info.Mode().IsRegular() {
			ref.Size = info.Size()
		}
		refs = append(refs, ref)
	}
	return refs
}
