package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	capabilitiesToolName = "edzet_orchestrator_capabilities"
	delegateToolName     = "edzet_delegate_task"
	taskStatusToolName   = "edzet_task_status"
	taskCancelToolName   = "edzet_task_cancel"

	// A thread read returns at most this much text per message and per page.
	threadMessageBytes = 8 << 10
	threadPageBytes    = 64 << 10
)

// delegationTools are the tools that start and manage sub-agents. Only a chat
// run of a thread with sub-agents on has them; a sub-agent never does.
var delegationTools = []string{capabilitiesToolName, delegateToolName, taskStatusToolName, taskCancelToolName}

// delegationRefusal says why the run may not use a sub-agent tool, or returns
// an empty reason when it may.
func (cat *toolCatalog) delegationRefusal(name string) (reason, message string) {
	if !slices.Contains(delegationTools, name) {
		return "", ""
	}
	switch {
	case cat.run != nil && cat.run.Depth >= chat.MaxDepth:
		return chat.ReasonDepthLimit, "tool " + name + " is unavailable: a sub-agent cannot start or manage other sub-agents"
	case cat.run == nil || !cat.run.Delegation || cat.run.ThreadID == "":
		return chat.ReasonNotEnabled, "tool " + name + " is unavailable: sub-agents belong to a chat with sub-agents turned on"
	}
	return "", ""
}

// reasonResult is a tool error with the same shape as every Edzet tool error,
// plus the reason.
func reasonResult(code model.ErrorCode, reason, message string) *sdk.CallToolResult {
	data, _ := json.Marshal(chat.Error{Code: code, Message: message, Reason: reason})
	return toolErrorResult(string(data))
}

// delegationError keeps the reason of a sub-agent refusal in the tool error.
func delegationError(err error) *sdk.CallToolResult {
	var refused *chat.Error
	if errors.As(err, &refused) {
		return reasonResult(refused.Code, refused.Reason, refused.Message)
	}
	return toolErrorResult(domainError(err).Error())
}

// taskCaller describes the calling run from its grant.
func (cat *toolCatalog) taskCaller(ctx context.Context) app.TaskCaller {
	options, _ := ai.GrantOptionsFromContext(ctx)
	id, _ := ctx.Value(delegationIDKey{}).(string)
	return app.TaskCaller{
		DelegationID: id,
		ThreadID:     options.ThreadID,
		RunID:        options.RunID,
		Depth:        options.Depth,
		Delegation:   options.Delegation,
		ReadOnly:     cat.readOnly,
		LoadedSkills: slices.Clone(options.AllowedSkills),
	}
}

type delegateTarget struct {
	Harness string `json:"harness,omitempty" jsonschema:"Provider id from edzet_orchestrator_capabilities, such as codex, claude, antigravity or grok. Omit for this chat's own provider."`
	Model   string `json:"model,omitempty" jsonschema:"Exact model id from capabilities. Omit target to inherit this chat's provider and model. Harness alone selects its default."`
	Effort  string `json:"effort,omitempty" jsonschema:"Thinking level the model lists, such as low or high"`
}

type delegateInput struct {
	Task            string               `json:"task,omitempty" jsonschema:"Complete instructions. The sub-agent sees no conversation history. Up to 16 KiB. Optional when images is provided for role image."`
	Title           string               `json:"title,omitempty" jsonschema:"Short label shown to the user, up to 120 characters"`
	Role            string               `json:"role,omitempty" jsonschema:"general (default), research or review (document reads only, can browse when permitted), image (raster image generation), or illustration (vector SVG fallback)"`
	Target          *delegateTarget      `json:"target,omitempty"`
	Mode            string               `json:"mode,omitempty" jsonschema:"async (default) returns at once and you are given the result when it is ready. wait blocks up to timeoutMs."`
	TimeoutMs       int                  `json:"timeoutMs,omitempty" jsonschema:"wait mode only: 1000 to 45000, default 30000. A timeout does not cancel the sub-agent."`
	ClientRequestID string               `json:"clientRequestId,omitempty" jsonschema:"Your own id for this request. Repeating it returns the same task."`
	Images          []app.ImageBatchItem `json:"images,omitempty" jsonschema:"Batch of up to 6 images to generate for role image"`
	Style           string               `json:"style,omitempty" jsonschema:"Shared visual style line merged into each image prompt for role image"`
	Skills          []string             `json:"skills,omitempty" jsonschema:"Optional subset of the parent chat's loaded skills to pass to the child. Ignored for role image."`
}

type taskInput struct {
	TaskID string `json:"taskId"`
}

type taskStatusInput struct {
	TaskID string `json:"taskId"`
	Full   bool   `json:"full,omitempty" jsonschema:"Return the whole stored result, up to 256 KiB, again"`
}

// registerDelegationTools adds the sub-agent tools. They exist only where a
// sub-agent runtime does: the desktop's loopback server.
func registerDelegationTools(cat *toolCatalog, subagents *app.Subagents) {
	if subagents == nil {
		return
	}
	toolRaw(cat, "delegation", "orchestrator_capabilities", "List the AI providers and models a sub-agent can run on, with the sub-agent limits and roles. Use query to filter by provider or model name or id. Copy the exact harness and model ids from an available match.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
			Query  string `json:"query,omitempty" jsonschema:"Provider or model name or id, e.g. 5.6 Luna"`
			Search string `json:"search,omitempty" jsonschema:"Alias for query"`
		}) (*sdk.CallToolResult, app.Capabilities, error) {
			if in.Query == "" {
				in.Query = in.Search
			}
			out, err := subagents.Capabilities(ctx, cat.taskCaller(ctx), in.Query)
			if err != nil {
				return delegationError(err), out, nil
			}
			return nil, out, nil
		})
	toolRaw(cat, "delegation", "delegate_task", "Start one sub-agent: another AI run, on this chat's provider or any other available one, that works on a self-contained task in this folder and reports back. It gets only task, no conversation history. Returns a taskId at once; you are given the result when it is ready. Up to 3 run at a time. For a named model call edzet_orchestrator_capabilities once and reuse exact ids across tasks. Ask if ambiguous or unavailable.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in delegateInput) (*sdk.CallToolResult, app.TaskStatus, error) {
			request := app.DelegateRequest{
				Task:            in.Task,
				Title:           in.Title,
				Role:            in.Role,
				Mode:            in.Mode,
				TimeoutMs:       in.TimeoutMs,
				ClientRequestID: in.ClientRequestID,
				Images:          in.Images,
				Style:           in.Style,
				Skills:          in.Skills,
			}
			if in.Target != nil {
				request.Harness, request.Model, request.Effort = in.Target.Harness, in.Target.Model, in.Target.Effort
			}
			out, err := subagents.Delegate(ctx, cat.taskCaller(ctx), request)
			if err != nil {
				return delegationError(err), out, nil
			}
			return nil, out, nil
		})
	toolRaw(cat, "delegation", "task_status", "Read a sub-agent task you started. A running task has no result yet: continue with other work, you are given the result when it is ready. Reading a finished task returns its result and marks it delivered.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in taskStatusInput) (*sdk.CallToolResult, app.TaskStatus, error) {
			out, err := subagents.Status(ctx, cat.taskCaller(ctx), in.TaskID, in.Full)
			if err != nil {
				return delegationError(err), out, nil
			}
			return nil, out, nil
		})
	toolRaw(cat, "delegation", "task_cancel", "Cancel a sub-agent task you started. Returns status cancelled when the cancellation won, else the status the task had already reached.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in taskInput) (*sdk.CallToolResult, app.TaskCancel, error) {
			out, err := subagents.Cancel(ctx, cat.taskCaller(ctx), in.TaskID)
			if err != nil {
				return delegationError(err), out, nil
			}
			return nil, out, nil
		})
}

type listedThread struct {
	ID             string        `json:"id"`
	ProjectID      string        `json:"projectId"`
	DocumentID     string        `json:"documentId"`
	Relation       chat.Relation `json:"relation"`
	ParentThreadID string        `json:"parentThreadId"`
	Title          string        `json:"title"`
	Harness        string        `json:"harness"`
	Model          string        `json:"model"`
	MessageCount   int           `json:"messageCount"`
	UpdatedAt      string        `json:"updatedAt"`
	SubagentsOn    bool          `json:"subagentsEnabled"`
	Archived       bool          `json:"archived,omitempty"`
	// Current marks the thread of the calling chat.
	Current bool `json:"current,omitempty"`
}

func listThread(t chat.Thread, current string) listedThread {
	return listedThread{ID: t.ID, ProjectID: t.ProjectID, DocumentID: t.DocumentID, Relation: t.Relation, ParentThreadID: t.ParentThreadID,
		Title: t.Title, Harness: t.Harness, Model: t.Model, MessageCount: t.MessageCount, UpdatedAt: t.UpdatedAt,
		SubagentsOn: t.SubagentsOn, Archived: t.ArchivedAt != "", Current: current != "" && t.ID == current}
}

type threadList struct {
	Items      []listedThread `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

type readMessage struct {
	Seq         int             `json:"seq"`
	Role        string          `json:"role"`
	Text        string          `json:"text"`
	Truncated   bool            `json:"truncated"`
	Harness     string          `json:"harness,omitempty"`
	Model       string          `json:"model,omitempty"`
	Status      string          `json:"status,omitempty"`
	Error       string          `json:"error,omitempty"`
	Attachments []string        `json:"attachments,omitempty"`
	CreatedAt   string          `json:"createdAt"`
	Activity    json.RawMessage `json:"activity,omitempty"`
}

type threadRead struct {
	Thread     listedThread  `json:"thread"`
	Messages   []readMessage `json:"messages"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

// threadProject resolves the project a run may read chats of. A chat run
// defaults to its own thread's project, and may also read chats of any other
// visible folder in the Edzet sidebar. Non-sidebar / hidden projects are
// rejected.
func threadProject(ctx context.Context, w *app.Workspace, chats *app.Chats, requested string) (projectID, current string, err error) {
	if options, ok := ai.GrantOptionsFromContext(ctx); ok && options.ThreadID != "" {
		own, err := chats.GetThread(ctx, options.ThreadID)
		if err != nil {
			return "", "", err
		}
		if requested == "" || requested == own.ProjectID {
			return own.ProjectID, own.ID, nil
		}
		if _, err := w.SidebarFolder(ctx, requested); err != nil {
			if !errors.Is(err, model.ErrNotFound) {
				return "", "", err
			}
			return "", "", &model.Error{Code: model.ErrValidation, Message: "chat threads are readable only for the open folder or a folder in the Edzet sidebar"}
		}
		return requested, own.ID, nil
	}
	projectID, err = targetProject(ctx, w, requested)
	if err != nil {
		return "", "", err
	}
	if _, err := w.SidebarFolder(ctx, projectID); err != nil {
		return "", "", &model.Error{Code: model.ErrValidation, Message: "chat threads are readable only for the open folder or a folder in the Edzet sidebar"}
	}
	return projectID, "", nil
}

// registerChatThreadTools adds the read-only chat history tools every catalog
// has.
func registerChatThreadTools(cat *toolCatalog, w *app.Workspace) {
	chats := app.NewChats(w, nil)
	tool(cat, "delegation", "list_chat_threads", "List the stored chat threads of this folder (or another visible Edzet sidebar folder via projectId), most recently updated first. Query matches thread titles and message text. Sub-agent threads are listed only with includeSubagents; archived threads only with includeArchived.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
			ProjectID        string `json:"projectId,omitempty" jsonschema:"Workspace ID; defaults to the current project or can target another visible Edzet sidebar project"`
			DocumentID       string `json:"documentId,omitempty" jsonschema:"Only chats about this document. Omit for every chat of the folder."`
			Query            string `json:"query,omitempty" jsonschema:"Search chat titles and message text"`
			IncludeSubagents bool   `json:"includeSubagents,omitempty"`
			IncludeArchived  bool   `json:"includeArchived,omitempty" jsonschema:"Include archived chat threads"`
			Cursor           string `json:"cursor,omitempty"`
			Limit            int    `json:"limit,omitempty" jsonschema:"Page size, defaults to 25 and cannot exceed 100"`
		}) (threadList, error) {
			projectID, current, err := threadProject(ctx, w, chats, in.ProjectID)
			if err != nil {
				return threadList{}, err
			}
			if in.Limit, err = chat.PageSize(in.Limit, 25, chat.MaxPageSize); err != nil {
				return threadList{}, err
			}
			page, err := chats.ListThreads(ctx, chat.ListThreadsRequest{ProjectID: projectID, DocumentID: in.DocumentID, AllDocuments: in.DocumentID == "",
				Query: in.Query, IncludeSubagents: in.IncludeSubagents, IncludeArchived: in.IncludeArchived, Cursor: in.Cursor, Limit: in.Limit})
			if err != nil {
				return threadList{}, err
			}
			out := threadList{Items: make([]listedThread, 0, len(page.Items)), NextCursor: page.NextCursor}
			for _, item := range page.Items {
				out.Items = append(out.Items, listThread(item, current))
			}
			return out, nil
		})
	tool(cat, "delegation", "read_chat_thread", "Read the messages of a stored chat thread from this project or another visible Edzet sidebar folder, newest first. Long messages are shortened and tool activity is left out unless includeActivity is set.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
			ThreadID        string `json:"threadId"`
			Cursor          string `json:"cursor,omitempty"`
			Limit           int    `json:"limit,omitempty" jsonschema:"Page size, defaults to 20 and cannot exceed 50"`
			IncludeActivity bool   `json:"includeActivity,omitempty" jsonschema:"Include each reply's redacted tool activity"`
		}) (threadRead, error) {
			limit, err := chat.PageSize(in.Limit, 20, 50)
			if err != nil {
				return threadRead{}, err
			}
			thread, err := chats.GetThread(ctx, in.ThreadID)
			if err != nil {
				return threadRead{}, err
			}
			// The thread's own project must be one the caller may read.
			_, current, err := threadProject(ctx, w, chats, thread.ProjectID)
			if err != nil {
				return threadRead{}, err
			}
			page, err := chats.ListMessages(ctx, thread.ID, in.Cursor, limit)
			if err != nil {
				return threadRead{}, err
			}
			out := threadRead{Thread: listThread(thread, current), Messages: []readMessage{}, NextCursor: page.NextCursor}
			used := 0
			for _, m := range page.Items {
				text, clipped := chat.Clip(m.Text, threadMessageBytes)
				item := readMessage{Seq: m.Seq, Role: m.Role, Text: text, Truncated: clipped, Harness: m.Harness, Model: m.Model,
					Status: m.Status, Error: m.Error, CreatedAt: m.CreatedAt}
				for _, file := range m.Attachments {
					item.Attachments = append(item.Attachments, file.Name)
				}
				if in.IncludeActivity {
					item.Activity = app.RedactActivity(m.Activity)
				}
				size := len(item.Text) + len(item.Activity) + 256
				if used+size > threadPageBytes && len(out.Messages) > 0 {
					// The rest of the page continues from the last message kept.
					out.NextCursor = chat.EncodeCursor(strconv.Itoa(out.Messages[len(out.Messages)-1].Seq))
					break
				}
				used += size
				out.Messages = append(out.Messages, item)
			}
			return out, nil
		})
}
