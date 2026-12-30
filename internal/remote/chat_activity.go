package remote

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type phoneActivity struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

// Only these fields participate in the projection. Even tool names, statuses
// and call IDs are provider-controlled and must never be copied into the reply.
type activityCall struct {
	Kind     string `json:"kind"`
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
	var durations []*float64
	seq := last.Seq
	status := last.Status
	switch last.Role {
	case "assistant":
		if len(last.Activity) > chat.MaxActivityBytes || json.Unmarshal(last.Activity, &calls) != nil {
			return out
		}
		if len(last.Thoughts) <= 16<<10 && json.Unmarshal(last.Thoughts, &durations) != nil {
			durations = nil
		}
	case "user":
		seq++ // the pending assistant reply occupies the next slot
		if run.RunID == "" || run.RunID != last.RunID || run.Scope.ProjectID != projectID {
			return out
		}
		status = run.Status
		calls = liveActivityCalls(run)
	default:
		return out
	}

	// Keep the most recent calls within the messages transport budget.
	const limit = 2048
	for i := len(calls) - 1; i >= 0 && len(out) < limit; i-- {
		call := calls[i]
		id := strconv.Itoa(seq) + "-" + strconv.Itoa(i)
		if call.Kind == "thinking" {
			row := phoneActivity{ID: id, Name: "thinking", Title: "Thought", Status: "done"}
			if i < len(durations) && durations[i] != nil && *durations[i] >= 1 && *durations[i] <= 86400 {
				row.Seconds = int(*durations[i] + 0.5)
			}
			if i == len(calls)-1 && last.Role == "user" && (status == "running" || status == "queued") && run.Text == "" {
				row.Status = "running"
				row.Title = "Thinking…"
			}
			out = append(out, row)
			continue
		}
		if (call.Kind != "tool" && call.Kind != "mcp") || call.ToolName == "" {
			continue
		}
		row := phoneActivity{ID: id, Name: activityName(call.ToolName), Title: activityTitle(call.ToolName)}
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

// livePhoneActivity projects live activity rows for an active run without
// requiring a committed MessagePage (used by chat_delta streaming).
func livePhoneActivity(projectID string, seq int, run ai.Run) []phoneActivity {
	out := []phoneActivity{}
	if projectID == "" || run.RunID == "" || run.Scope.ProjectID != projectID {
		return out
	}
	calls := liveActivityCalls(run)
	const limit = 2048
	start := max(0, len(calls)-limit)
	for i := start; i < len(calls); i++ {
		call := calls[i]
		id := strconv.Itoa(seq) + "-" + strconv.Itoa(i)
		if call.Kind == "thinking" {
			row := phoneActivity{ID: id, Name: "thinking", Title: "Thought", Status: "done"}
			if i == len(calls)-1 && (run.Status == "running" || run.Status == "queued") && run.Text == "" {
				row.Status = "running"
				row.Title = "Thinking…"
			}
			out = append(out, row)
			continue
		}
		if (call.Kind != "tool" && call.Kind != "mcp") || call.ToolName == "" {
			continue
		}
		row := phoneActivity{ID: id, Name: activityName(call.ToolName), Title: activityTitle(call.ToolName)}
		switch call.Status {
		case "Running":
			row.Status, row.Summary = "running", "In progress"
		case "Done":
			row.Status, row.Summary = "done", "Tool completed"
		case "Failed":
			row.Status, row.Summary = "failed", "Tool failed"
		default:
			continue
		}
		out = append(out, row)
	}
	return out
}

// Match desktop Chat's call ordering and ignore stale starts after completion.
func liveActivityCalls(run ai.Run) []activityCall {
	var calls []activityCall
	seen := make(map[string]int)
	var previous string
	for _, e := range run.Events {
		if e.RunID != run.RunID || e.Scope.ProjectID != run.Scope.ProjectID {
			continue
		}
		if e.Kind == "thinking" {
			if text := strings.TrimSpace(e.Text); text == "" || text == "Process step" {
				continue
			}
			segment := strings.TrimPrefix(e.Text, previous)
			previous = e.Text
			if strings.TrimSpace(segment) != "" && (len(calls) == 0 || calls[len(calls)-1].Kind != "thinking") {
				calls = append(calls, activityCall{Kind: "thinking"})
			}
			continue
		}
		if e.Kind != "tool" && e.Kind != "mcp" {
			continue
		}
		if i, ok := seen[e.CallID]; ok && e.CallID != "" {
			if calls[i].Status == "Running" || e.Status != "Running" {
				calls[i].Status = e.Status
			}
			continue
		}
		seen[e.CallID] = len(calls)
		toolName := e.ToolName
		if inner := resolveCallToolName(toolName, e.Arguments); inner != "" {
			toolName = inner
		}
		calls = append(calls, activityCall{Kind: e.Kind, ToolName: toolName, Status: e.Status})
	}
	return calls
}

// resolveCallToolName unwraps edzet_call_tool when the event summary identifies
// a static built-in MCP tool name, keeping provider-controlled inputs scrubbed.
func resolveCallToolName(rawTool, summary string) string {
	norm := strings.TrimPrefix(strings.TrimPrefix(rawTool, "mcp__edzet__"), "mcp_edzet_")
	if norm != "edzet_call_tool" {
		return ""
	}
	for _, field := range strings.Fields(summary) {
		cand := strings.Trim(field, ":,()[]\"'`")
		cand = strings.TrimPrefix(strings.TrimPrefix(cand, "mcp__edzet__"), "mcp_edzet_")
		if suffix, ok := strings.CutPrefix(cand, "edzet_"); ok && slices.Contains(phoneTools, suffix) {
			return cand
		}
	}
	return ""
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
		return activityName(name)
	}
}

// Only static built-in MCP names may cross the boundary. Never trust a
// provider prefix or a dynamically registered plugin tool.
var phoneTools = strings.Fields(`
add_sheet add_slide apply_template batch browser_act browser_add_annotation browser_close
browser_dialog browser_download browser_evaluate browser_extension_trigger browser_extensions_list
browser_list_annotations browser_navigate
browser_open browser_resize browser_set_appearance browser_snapshot browser_status
browser_wait_for call_plugin_tool call_tool cancel_scheduled_task check_dhivehi check_updates
configure_merge convert_to_merge_fields create_document create_folder create_plugin
create_presentation create_skill create_snapshot create_spreadsheet create_template
delegate_task delete_document delete_folder delete_media delete_sheet delete_skill delete_slide
delete_template disable_plugin duplicate_document edit_document_blocks enable_plugin
export_document export_mail_merge export_presentation export_spreadsheet get_document
get_document_blocks get_document_design get_document_meta get_document_report
get_document_syntax get_folder get_mcp_context get_plugin get_presentation get_project
get_revision get_scheduled_task get_settings get_slide get_template get_update_status
get_workspace import_document import_media import_spreadsheet inspect_merge_fields
list_chat_threads list_deck_designs list_document_kinds list_documents list_folders list_fonts
list_media list_open_folders list_plugin_tools list_plugins list_presentations list_projects
list_revisions list_sheets list_skills list_spreadsheets list_templates lookup_dhivehi
move_document move_folder orchestrator_capabilities read_attachment read_chat_thread
read_plugin_file read_range read_skill read_skill_file reload_plugins rename_sheet
reorder_documents reorder_folders reorder_slides restore_revision save_deck_design schedule_task
search_dhivehi_dictionary search_documents search_tools set_document_meta
set_presentation_sections set_sheet_rtl set_slide set_slide_notes task_cancel task_status
toggle_skill update_document update_document_design update_document_layout update_folder
update_plugin_file update_presentation_theme update_project update_settings update_skill
update_template write_range
`)

func activityName(raw string) string {
	name := strings.TrimPrefix(strings.TrimPrefix(raw, "mcp__edzet__"), "mcp_edzet_")
	if suffix, ok := strings.CutPrefix(name, "edzet_"); ok && slices.Contains(phoneTools, suffix) {
		return name
	}
	switch strings.ToLower(raw) {
	case "websearch", "web_search", "search_web", "google_search", "googlesearch":
		return "Web search"
	case "webfetch", "web_fetch", "fetch", "fetch_url", "read_url", "open_page", "openpage", "browse":
		return "Fetch page"
	case "web_find":
		return "Find in page"
	case "bash", "command", "shell", "execute", "run_shell_command", "runshellcommand", "run_terminal_cmd", "terminal", "exec", "exec_command", "local_shell":
		return "Command"
	case "bashoutput", "bash_output", "killshell", "kill_shell", "killbash":
		return "Command output"
	case "read", "read_file", "readfile", "read_many_files", "view", "cat":
		return "Read file"
	case "view_image", "imageview":
		return "View image"
	case "write", "write_file", "writefile", "create_file", "createfile":
		return "Write file"
	case "edit", "multiedit", "multi_edit", "replace", "file_change", "apply_patch", "str_replace", "str_replace_editor", "notebookedit", "notebook_edit", "edit_file", "editfile":
		return "Edit files"
	case "delete", "delete_file":
		return "Delete file"
	case "move", "move_file", "rename_file":
		return "Move file"
	case "grep", "glob", "search", "search_files", "searchfiles", "search_file_content", "find", "list_dir", "listdir", "list_directory", "listdirectory", "ls":
		return "Search files"
	case "task", "agent", "subagent", "agent_spawn", "agent_wait":
		return "Subagent"
	case "todowrite", "todo_write", "update_plan", "plan", "save_memory":
		return "Update plan"
	case "image_generation":
		return "Image"
	}
	return "Tool call"
}

// Historical rows are keyed by their index in the actual, byte-limited
// response, including any synthetic terminal reply. Keep the top-level
// activity array for existing clients and the pending turn.
func projectActivity(answer map[string]any, project string, t chat.Thread, page chat.MessagePage, run ai.Run, latest bool) {
	answer["activity"] = chatActivity(project, t, page, run, latest)
	if project == "" || t.ProjectID != project || t.ID == "" || t.Relation != chat.RelationChat || t.ArchivedAt != "" {
		return
	}
	items := answer["items"].([]map[string]string)
	index := 0
	if latest && len(page.Items) > 0 && page.Items[0].Role == "user" && len(items) > 0 && items[0]["role"] == "assistant" {
		index++
	}
	turns := map[int][]phoneActivity{}
	// Only the worst-case escaped message page needs to drop historical
	// activity. Reserve the unused history and stream budgets for normal pages.
	const overhead = 18 << 10 // current activity, identifiers and JSON framing
	textBytes := 0
	for _, item := range items {
		textBytes += len(item["text"])
	}
	if stream, ok := answer["stream"].(string); ok {
		textBytes += len(stream)
	}
	remaining := (1 << 20) - overhead - 6*textBytes - len(encode(answer["activity"])) - len(encode(answer["filesByItem"]))
	if remaining < 0 {
		// Count real escaping before sacrificing history on a dense turn.
		if data, err := json.Marshal(answer); err == nil {
			remaining = (1 << 20) - overhead - len(data)
			if remaining < 0 {
				for _, item := range items {
					if len(item["text"]) == 0 {
						continue
					}
					before, _ := json.Marshal(item["text"])
					item["text"] = phoneText(item["text"], 512)
					after, _ := json.Marshal(item["text"])
					remaining += len(before) - len(after)
					if remaining >= 0 {
						break
					}
				}
			}
		}
	}
	for i, m := range page.Items {
		if index >= len(items) {
			break
		}
		if m.Role != "assistant" && m.Role != "user" {
			continue
		}
		if m.ThreadID != t.ID {
			return
		}
		item := items[index]
		if _, err := time.Parse(time.RFC3339Nano, m.CreatedAt); len(m.CreatedAt) <= 40 && err == nil {
			item["createdAt"] = m.CreatedAt
		}
		if m.Role == "assistant" {
			if chat.ValidHarness(m.Harness) && activityRedact(m.Harness) == m.Harness {
				item["harness"] = m.Harness
			}
			if (ai.ValidModelID(m.Model, true) || ai.ValidModelID(m.Model, false)) && activityRedact(m.Model) == m.Model {
				item["model"] = m.Model
			}
			if !latest || i != 0 {
				rows := chatActivity(project, t, chat.MessagePage{Items: page.Items[i : i+1]}, ai.Run{}, true)
				if len(rows) > 0 {
					cost := len(encode(rows)) + 8
					if cost <= remaining {
						turns[index] = rows
						remaining -= cost
					}
				}
			}
		}
		index++
	}
	if len(turns) > 0 {
		answer["activityByItem"] = turns
	}
}

var activityRedact = ai.TextRedactor()
