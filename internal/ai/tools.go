package ai

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Native tool activity: the provider's own tools (web search, URL fetch,
// shell commands, file reads and edits, subagents) and MCP servers other than
// Edzet's. Edzet's MCP server reports its own calls as "mcp" events, so these
// "tool" events never name an Edzet tool and never map to document presence.

const (
	toolEventKind = "tool"
	// toolValueLimit bounds each string shown in a native tool's arguments.
	toolValueLimit = 600
)

// nativeTool is what a stream remembers about a native tool call so later
// status updates keep its name and arguments.
type nativeTool struct {
	name, args, status string
}

// ToolArguments redacts a tool's input for display and shortens long string
// values. Redaction runs before shortening so no part of a secret survives.
func ToolArguments(raw json.RawMessage, redact func(string) string) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	clean := redactValue(value, redact, toolValueLimit)
	if object, ok := clean.(map[string]any); ok && len(object) == 0 {
		return ""
	}
	formatted, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return ""
	}
	if len(formatted) > 8192 {
		return `{"notice":"Arguments exceeded the display limit"}`
	}
	return string(formatted)
}

func redactValue(value any, redact func(string) string, limit int) any {
	switch x := value.(type) {
	case map[string]any:
		clean := make(map[string]any, len(x))
		for key, item := range x {
			name := strings.NewReplacer("_", "", "-", "").Replace(key)
			if secretField.MatchString(name) {
				clean[redact(key)] = "[redacted]"
			} else {
				clean[redact(key)] = redactValue(item, redact, limit)
			}
		}
		return clean
	case []any:
		clean := make([]any, len(x))
		for i, item := range x {
			clean[i] = redactValue(item, redact, limit)
		}
		return clean
	case string:
		text := redact(x)
		if limit > 0 && len(text) > limit {
			text = bounded(text, limit) + "…"
		}
		return text
	}
	return value
}

// toolArgs builds display arguments from a map, dropping empty values.
func toolArgs(fields map[string]any, redact func(string) string) string {
	clean := map[string]any{}
	for key, value := range fields {
		switch v := value.(type) {
		case nil:
			continue
		case string:
			if strings.TrimSpace(v) == "" {
				continue
			}
		case []string:
			if len(v) == 0 {
				continue
			}
		case json.RawMessage:
			if !hasJSONValue(v) {
				continue
			}
			var decoded any
			if json.Unmarshal(v, &decoded) != nil {
				continue
			}
			value = decoded
		}
		clean[key] = value
	}
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return ToolArguments(raw, redact)
}

// toolStatus maps provider statuses onto Running, Done and Failed.
func toolStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "pending", "inprogress", "in_progress", "running", "started":
		return "Running"
	case "completed", "complete", "done", "success", "succeeded":
		return "Done"
	default:
		// failed, declined, interrupted, cancelled, error
		return "Failed"
	}
}

// tool emits one native tool event. Name and arguments left empty keep what
// an earlier event of the same call reported; a finished call stays finished.
func (s *stream) tool(id, name, status, args string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	if s.tools == nil {
		s.tools = map[string]*nativeTool{}
	}
	known := s.tools[id]
	if known == nil {
		if name == "" || len(s.tools) >= eventLimit {
			return
		}
		known = &nativeTool{}
		s.tools[id] = known
		// Text before a tool call is narration, not the reply.
		s.commentary()
	}
	if name != "" {
		known.name = bounded(s.redact(name), 128)
	}
	if args != "" {
		known.args = args
	}
	if known.status == "Done" || known.status == "Failed" {
		if status == "Running" || status == known.status {
			return
		}
	}
	if status == known.status && name == "" && args == "" {
		return
	}
	known.status = status
	s.emit(Event{Kind: toolEventKind, CallID: "tool-" + bounded(id, 128), ToolName: known.name,
		Status: status, Arguments: known.args})
}

// knownTool reports whether a native call with this ID was emitted.
func (s *stream) knownTool(id string) bool {
	return s.tools[id] != nil
}

// claudeEdzetPrefix names Edzet's own MCP tools in Claude Code.
const claudeEdzetPrefix = "mcp__edzet__"

// claudeTools reports Claude Code's native tool calls and their results from
// complete assistant and user messages: tool_use and server_tool_use blocks
// start a call, tool_result and *_tool_result blocks finish it.
func (s *stream) claudeTools(line []byte) {
	var frame struct {
		Message struct {
			Content []struct {
				Type    string          `json:"type"`
				ID      string          `json:"id"`
				Name    string          `json:"name"`
				Input   json.RawMessage `json:"input"`
				UseID   string          `json:"tool_use_id"`
				IsError bool            `json:"is_error"`
				Content json.RawMessage `json:"content"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &frame) != nil {
		return
	}
	for _, block := range frame.Message.Content {
		switch {
		case block.Type == "tool_use" || block.Type == "server_tool_use":
			// Edzet's server reports its own calls.
			if block.Name == "" || strings.HasPrefix(block.Name, claudeEdzetPrefix) {
				continue
			}
			s.tool(block.ID, block.Name, "Running", ToolArguments(block.Input, s.redact))
		case block.Type == "tool_result" || strings.HasSuffix(block.Type, "_tool_result"):
			if !s.knownTool(block.UseID) {
				continue
			}
			status := "Done"
			if block.IsError || claudeResultError(block.Content) {
				status = "Failed"
			}
			s.tool(block.UseID, "", status, "")
		}
	}
}

// claudeResultError reports a server tool result that is an error object,
// such as {"type":"web_search_tool_result_error"}.
func claudeResultError(raw json.RawMessage) bool {
	var object struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(raw, &object) == nil && strings.HasSuffix(object.Type, "_error")
}

// codexToolItem holds the fields of Codex app-server tool items that Edzet
// shows: commandExecution, fileChange, mcpToolCall, dynamicToolCall,
// collabAgentToolCall, webSearch and imageView.
type codexToolItem struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Status    string          `json:"status"`
	Command   string          `json:"command"`
	Cwd       string          `json:"cwd"`
	ExitCode  *int            `json:"exitCode"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Error     json.RawMessage `json:"error"`
	Success   *bool           `json:"success"`
	Query     string          `json:"query"`
	Prompt    string          `json:"prompt"`
	Path      string          `json:"path"`
	Changes   []struct {
		Path string `json:"path"`
		Kind struct {
			Type string `json:"type"`
		} `json:"kind"`
	} `json:"changes"`
	Action *struct {
		Type    string   `json:"type"`
		Query   string   `json:"query"`
		Queries []string `json:"queries"`
		URL     string   `json:"url"`
		Pattern string   `json:"pattern"`
	} `json:"action"`
}

// nativeTool reports one Codex tool item as it starts or completes. Calls to
// Edzet's MCP server are left to the server's own activity.
func (c *codexServer) nativeTool(params json.RawMessage, completed bool) {
	var frame struct {
		Item codexToolItem `json:"item"`
	}
	if json.Unmarshal(params, &frame) != nil || frame.Item.ID == "" {
		return
	}
	name, status, args := codexTool(frame.Item, completed, c.stream.redact)
	if name == "" {
		return
	}
	c.stream.tool(frame.Item.ID, name, status, args)
}

// codexTool names a Codex tool item and builds its display arguments. An
// empty name means the item is not shown.
func codexTool(item codexToolItem, completed bool, redact func(string) string) (name, status, args string) {
	status = toolStatus(item.Status)
	if completed && item.Status == "" {
		status = "Done"
	}
	switch item.Type {
	case "webSearch":
		name = "web_search"
		fields := map[string]any{"query": item.Query}
		if action := item.Action; action != nil {
			switch action.Type {
			case "openPage":
				name = "web_fetch"
				fields = map[string]any{"url": action.URL}
			case "findInPage":
				name = "web_find"
				fields = map[string]any{"url": action.URL, "pattern": action.Pattern}
			case "search":
				fields["query"] = cmpString(action.Query, item.Query)
				if len(action.Queries) > 1 {
					fields["queries"] = action.Queries
				}
			}
		}
		args = toolArgs(fields, redact)
	case "commandExecution":
		name = "command"
		fields := map[string]any{"command": item.Command}
		if item.ExitCode != nil && *item.ExitCode != 0 {
			fields["exitCode"] = *item.ExitCode
		}
		args = toolArgs(fields, redact)
	case "fileChange":
		name = "file_change"
		var files []string
		for _, change := range item.Changes {
			if change.Path == "" || len(files) >= 20 {
				continue
			}
			files = append(files, strings.TrimSpace(change.Kind.Type+" "+change.Path))
		}
		args = toolArgs(map[string]any{"files": files}, redact)
	case "mcpToolCall":
		if item.Server == "edzet" || strings.HasPrefix(item.Tool, "edzet_") {
			return "", "", ""
		}
		name = item.Tool
		if item.Server != "" && item.Tool != "" {
			name = "mcp__" + item.Server + "__" + item.Tool
		}
		args = ToolArguments(item.Arguments, redact)
		if completed && hasJSONValue(item.Error) {
			status = "Failed"
		}
	case "dynamicToolCall":
		if strings.HasPrefix(item.Tool, "edzet_") {
			return "", "", ""
		}
		name = item.Tool
		args = ToolArguments(item.Arguments, redact)
		if completed && item.Success != nil && !*item.Success {
			status = "Failed"
		}
	case "collabAgentToolCall":
		name = "agent_" + cmpString(item.Tool, "task")
		args = toolArgs(map[string]any{"prompt": item.Prompt}, redact)
	case "imageView":
		name = "view_image"
		args = toolArgs(map[string]any{"path": item.Path}, redact)
	}
	if name == "" {
		return "", "", ""
	}
	return name, status, args
}

func cmpString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// acpEdzetName matches how Antigravity or Grok Build names a call to Edzet's
// MCP server: mcp_edzet_<tool>, mcp__edzet__<tool>, edzet__<tool> (Grok
// use_tool proxy), a bare edzet_<tool>, or a title naming any of them.
var acpEdzetName = regexp.MustCompile(`(?i)(^|[^a-z0-9])(mcp_edzet_|mcp__edzet__|edzet__|edzet_[a-z])`)

// acpOtherServer matches mcp_<server>_<tool> and mcp__<server>__<tool>.
var acpOtherServer = regexp.MustCompile(`(?i)^mcp__?[a-z0-9-]+_`)

// acpGenericTitles are progress rows rather than tool calls.
var acpGenericTitles = map[string]bool{"process step": true}

// nativeTool reports an ACP tool call that is not Edzet's. The run-scoped
// Edzet MCP server already publishes Edzet's own calls, so those stay out to
// avoid duplicate rows, including MCP calls that name no server at all.
func (c *acpClient) nativeTool(tool acpToolCall) {
	if tool.ID == "" || c.stream == nil {
		return
	}
	if c.edzetCalls == nil {
		c.edzetCalls = map[string]bool{}
	}
	if c.edzetCalls[tool.ID] {
		return
	}
	if !c.stream.knownTool(tool.ID) {
		if acpEdzetCall(tool) {
			if len(c.edzetCalls) < eventLimit {
				c.edzetCalls[tool.ID] = true
			}
			return
		}
		if tool.ToolKind == "think" || acpGenericTitles[strings.ToLower(strings.TrimSpace(tool.Title))] {
			return
		}
	}
	// Grok Build wraps non-Edzet MCP calls through its `use_tool` built-in as
	// "<server>__<tool>" with rawInput {tool_name, tool_input}. Unwrap them so
	// native tool activity shows the real MCP tool and arguments.
	if server, innerTool, innerArgs, ok := grokUseToolCall(tool); ok {
		c.stream.tool(tool.ID, "mcp__"+server+"__"+innerTool, toolStatus(tool.Status), ToolArguments(innerArgs, c.stream.redact))
		return
	}
	name := cmpString(tool.Name, tool.ToolKind)
	if name == "" && !c.stream.knownTool(tool.ID) {
		name = cmpString(tool.Title, "tool")
	}
	var args string
	if hasJSONValue(tool.RawInput) || tool.Title != "" || len(tool.Locations) > 0 {
		fields := map[string]any{"title": tool.Title, "input": tool.RawInput}
		var paths []string
		for _, location := range tool.Locations {
			if location.Path != "" && len(paths) < 20 {
				paths = append(paths, location.Path)
			}
		}
		fields["paths"] = paths
		args = toolArgs(fields, c.stream.redact)
	}
	c.stream.tool(tool.ID, name, toolStatus(tool.Status), args)
}

// acpEdzetCall reports whether an ACP tool call goes to Edzet's MCP server,
// from its metadata, name, title or raw input. An MCP call that names no
// server is treated as Edzet's, as the server reports its own calls.
func acpEdzetCall(tool acpToolCall) bool {
	var meta struct {
		Server  string `json:"mcpServerName"`
		Server2 string `json:"mcpServer"`
		Name    string `json:"mcpToolName"`
	}
	_ = json.Unmarshal(tool.Meta, &meta)
	server := cmpString(meta.Server, meta.Server2)
	if server != "" {
		return server == "edzet"
	}
	if strings.HasPrefix(meta.Name, "edzet_") {
		return true
	}
	if acpEdzetName.MatchString(tool.Name) || acpEdzetName.MatchString(tool.Title) {
		return true
	}
	var input map[string]json.RawMessage
	_ = json.Unmarshal(tool.RawInput, &input)
	field := func(keys ...string) string {
		for _, key := range keys {
			var text string
			if json.Unmarshal(input[key], &text) == nil && text != "" {
				return text
			}
		}
		return ""
	}
	if server := field("server", "serverName", "server_name", "mcpServer", "mcpServerName", "mcp_server"); server != "" {
		return server == "edzet"
	}
	if toolName := field("tool", "toolName", "tool_name", "name"); strings.HasPrefix(toolName, "edzet_") || strings.HasPrefix(toolName, "edzet__") {
		return true
	}
	// mcp_<server>_<tool> names another server; a bare MCP call names none.
	if acpOtherServer.MatchString(tool.Name) {
		return false
	}
	label := strings.ToLower(tool.Name + " " + tool.Title)
	return strings.Contains(label, "mcp") && (tool.ToolKind == "" || tool.ToolKind == "other")
}

// grokUseToolCall unwraps Grok Build's `use_tool` MCP proxy frame when it
// targets a non-Edzet MCP server (`<server>__<tool>`).
func grokUseToolCall(tool acpToolCall) (server, name string, args json.RawMessage, ok bool) {
	var meta struct {
		XaiTool struct {
			Name string `json:"name"`
		} `json:"x.ai/tool"`
	}
	_ = json.Unmarshal(tool.Meta, &meta)
	if meta.XaiTool.Name != "use_tool" && strings.TrimSpace(tool.Title) != "use_tool" {
		return "", "", nil, false
	}
	var input struct {
		ToolName  string          `json:"tool_name"`
		ToolInput json.RawMessage `json:"tool_input"`
	}
	if json.Unmarshal(tool.RawInput, &input) != nil {
		return "", "", nil, false
	}
	server, name, found := strings.Cut(strings.TrimSpace(input.ToolName), "__")
	if !found || server == "" || name == "" || server == "edzet" {
		return "", "", nil, false
	}
	return server, name, input.ToolInput, true
}
