package remote

import (
	"encoding/json"
	"slices"
	"strconv"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type phoneActivity struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

// Only these fields participate in the projection. Even tool names, statuses
// and call IDs are provider-controlled and must never be copied into the reply.
type activityCall struct {
	Kind     string `json:"kind"`
	CallID   string `json:"callId"`
	ToolName string `json:"toolName"`
	Status   string `json:"status"`
}

// chatActivity accompanies the newest turn. The persisted reply supersedes
// the runner snapshot as soon as Chats commits it.
func chatActivity(projectID string, thread chat.Thread, page chat.MessagePage, run ai.Run, latest bool) []phoneActivity {
	out := []phoneActivity{}
	if !latest || projectID == "" || thread.ProjectID != projectID || thread.ID == "" ||
		thread.Relation != chat.RelationChat || thread.ArchivedAt != "" || len(page.Items) == 0 {
		return out
	}
	last := page.Items[0]
	if last.ThreadID != thread.ID {
		return out
	}
	var calls []activityCall
	status := last.Status
	switch last.Role {
	case "assistant":
		if len(last.Activity) > chat.MaxActivityBytes || json.Unmarshal(last.Activity, &calls) != nil {
			return out
		}
	case "user":
		if run.RunID == "" || run.RunID != last.RunID || run.Scope.ProjectID != projectID {
			return out
		}
		status = run.Status
		calls = liveActivityCalls(run)
	default:
		return out
	}

	// Keep the most recent calls within the messages transport budget.
	const limit = 24
	for i := len(calls) - 1; i >= 0 && len(out) < limit; i-- {
		call := calls[i]
		if (call.Kind != "tool" && call.Kind != "mcp") || call.ToolName == "" {
			continue
		}
		row := phoneActivity{ID: strconv.Itoa(last.Seq) + "-" + strconv.Itoa(i), Title: activityTitle(call.ToolName)}
		switch call.Status {
		case "Running":
			switch {
			case last.Role == "user" && (status == "running" || status == "queued"):
				row.Status, row.Summary = "running", "In progress"
			case status == "cancelled":
				row.Status, row.Summary = "cancelled", "Run cancelled"
			case call.Kind == "tool" && (status == chat.StatusDone || status == "completed"):
				// Desktop Chat settles native tools that omit their final event.
				row.Status, row.Summary = "done", "Run completed"
			default:
				row.Status, row.Summary = "failed", "No completion reported"
			}
		case "Done":
			row.Status, row.Summary = "done", "Tool completed"
		case "Failed":
			row.Status, row.Summary = "failed", "Tool failed"
		default:
			continue
		}
		out = append(out, row)
	}
	slices.Reverse(out)
	return out
}

// Match desktop Chat's call ordering and ignore stale starts after completion.
func liveActivityCalls(run ai.Run) []activityCall {
	var calls []activityCall
	seen := make(map[string]int)
	for _, e := range run.Events {
		if e.RunID != run.RunID || e.Scope.ProjectID != run.Scope.ProjectID || (e.Kind != "tool" && e.Kind != "mcp") {
			continue
		}
		if i, ok := seen[e.CallID]; ok && e.CallID != "" {
			if calls[i].Status == "Running" || e.Status != "Running" {
				calls[i].Status = e.Status
			}
			continue
		}
		seen[e.CallID] = len(calls)
		calls = append(calls, activityCall{Kind: e.Kind, ToolName: e.ToolName, Status: e.Status})
	}
	return calls
}

func activityTitle(name string) string {
	switch name {
	case "edzet_get_document", "edzet_get_document_blocks":
		return "Read document"
	case "edzet_search_documents":
		return "Search documents"
	case "edzet_list_documents":
		return "List documents"
	case "edzet_create_document":
		return "Create document"
	case "edzet_update_document", "edzet_edit_document_blocks", "edzet_update_document_layout":
		return "Update document"
	case "edzet_create_presentation":
		return "Create presentation"
	case "edzet_get_presentation":
		return "Read presentation"
	case "edzet_add_slide", "edzet_set_slide", "edzet_update_presentation_theme":
		return "Update presentation"
	case "edzet_create_spreadsheet":
		return "Create spreadsheet"
	case "edzet_list_sheets", "edzet_read_range":
		return "Read spreadsheet"
	case "edzet_write_range":
		return "Update spreadsheet"
	case "edzet_read_attachment":
		return "Read attachment"
	case "edzet_search_tools":
		return "Search tools"
	case "image_generation":
		return "Generate image"
	case "Read":
		return "Read file"
	case "Edit", "Write":
		return "Update file"
	default:
		return "Tool call"
	}
}
