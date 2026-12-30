package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const toolTestToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// recorder collects the events a stream emits.
type recorder struct{ events []Event }

func (r *recorder) emit(event Event) { r.events = append(r.events, event) }

// tools lists "kind name status" for every tool and MCP event.
func (r *recorder) tools() []string {
	var rows []string
	for _, event := range r.events {
		if event.Kind == "tool" || event.Kind == "mcp" {
			rows = append(rows, event.Kind+" "+event.ToolName+" "+event.Status)
		}
	}
	return rows
}

func (r *recorder) leaks(t *testing.T, secrets ...string) {
	t.Helper()
	data, _ := json.Marshal(r.events)
	for _, secret := range secrets {
		if strings.Contains(string(data), secret) {
			t.Fatalf("events leak %q: %s", secret, data)
		}
	}
}

func lines(t *testing.T, values ...any) [][]byte {
	t.Helper()
	var out [][]byte
	for _, value := range values {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, data)
	}
	return out
}

func sameRows(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("tool rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestClaudeNativeToolActivity(t *testing.T) {
	t.Parallel()
	var r recorder
	s := newStream("claude", toolTestToken, r.emit)
	assistant := func(blocks ...map[string]any) map[string]any {
		return map[string]any{"type": "assistant", "message": map[string]any{"model": "claude-fable-5-2", "content": blocks}}
	}
	user := func(blocks ...map[string]any) map[string]any {
		return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": blocks}}
	}
	for _, line := range lines(t,
		assistant(map[string]any{"type": "tool_use", "id": "t1", "name": "WebSearch", "input": map[string]any{"query": "ދިވެހި news"}}),
		// Edzet's own calls are reported by Edzet's MCP server, never here.
		assistant(map[string]any{"type": "tool_use", "id": "t2", "name": "mcp__edzet__edzet_get_document", "input": map[string]any{"id": "d1"}}),
		assistant(map[string]any{"type": "tool_use", "id": "t3", "name": "Bash",
			"input": map[string]any{"command": "curl -H 'Authorization: Bearer " + toolTestToken + "' https://example.com", "apiKey": "sk-secret"}}),
		assistant(map[string]any{"type": "server_tool_use", "id": "srv1", "name": "web_search", "input": map[string]any{"query": "Malé weather"}}),
		assistant(map[string]any{"type": "tool_use", "id": "t4", "name": "mcp__github__search_issues", "input": map[string]any{"q": "edzet"}}),
		user(map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": "results"}),
		user(map[string]any{"type": "tool_result", "tool_use_id": "t2", "content": "doc"}),
		user(map[string]any{"type": "tool_result", "tool_use_id": "t3", "is_error": true, "content": "exit 1"}),
		assistant(map[string]any{"type": "web_search_tool_result", "tool_use_id": "srv1",
			"content": map[string]any{"type": "web_search_tool_result_error", "error_code": "unavailable"}}),
		user(map[string]any{"type": "tool_result", "tool_use_id": "t4", "content": "[]"}),
		// A repeated result changes nothing.
		user(map[string]any{"type": "tool_result", "tool_use_id": "t4", "content": "[]"}),
	) {
		s.consume(line)
	}
	sameRows(t, r.tools(),
		"tool WebSearch Running", "tool Bash Running", "tool web_search Running", "tool mcp__github__search_issues Running",
		"tool WebSearch Done", "tool Bash Failed", "tool web_search Failed", "tool mcp__github__search_issues Done")
	r.leaks(t, toolTestToken, "sk-secret")
	for _, event := range r.events {
		if event.Kind == "tool" && event.ToolName == "WebSearch" && !strings.Contains(event.Arguments, "ދިވެހި news") {
			t.Fatalf("web search query missing: %q", event.Arguments)
		}
		if event.Kind == "tool" && event.ToolName == "WebSearch" && event.Status == "Done" && event.CallID != "tool-t1" {
			t.Fatalf("result did not keep the call ID: %+v", event)
		}
	}
}

func TestClaudeSubagentToolsStayOut(t *testing.T) {
	t.Parallel()
	var r recorder
	s := newStream("claude", toolTestToken, r.emit)
	for _, line := range lines(t, map[string]any{"type": "assistant", "parent_tool_use_id": "task1",
		"message": map[string]any{"content": []map[string]any{{"type": "tool_use", "id": "x", "name": "Read", "input": map[string]any{}}}}}) {
		s.consume(line)
	}
	sameRows(t, r.tools())
}

func TestClaudeToolCallEndsNarration(t *testing.T) {
	t.Parallel()
	var r recorder
	s := newStream("claude", toolTestToken, r.emit)
	s.updateReply("Let me search. ", "")
	for _, line := range lines(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []map[string]any{
		{"type": "tool_use", "id": "t1", "name": "WebFetch", "input": map[string]any{"url": "https://example.com"}}}}}) {
		s.consume(line)
	}
	if s.replyText() != "" || !strings.Contains(s.thinkingText(), "Let me search.") {
		t.Fatalf("narration stayed in the reply: reply=%q thinking=%q", s.replyText(), s.thinkingText())
	}
}

func newTestCodexServer(emit func(Event)) *codexServer {
	return &codexServer{stream: newStream("codex", toolTestToken, emit), phases: map[string]string{}, streamed: map[string]bool{}}
}

func codexNotify(t *testing.T, c *codexServer, method string, item map[string]any) {
	t.Helper()
	params, err := json.Marshal(map[string]any{"threadId": "", "item": item})
	if err != nil {
		t.Fatal(err)
	}
	c.handle(codexMessage{Method: method, Params: params})
}

func TestCodexNativeToolActivity(t *testing.T) {
	t.Parallel()
	var r recorder
	c := newTestCodexServer(r.emit)
	codexNotify(t, c, "item/started", map[string]any{"type": "webSearch", "id": "w1", "query": ""})
	codexNotify(t, c, "item/completed", map[string]any{"type": "webSearch", "id": "w1", "query": "ތާނަ",
		"action": map[string]any{"type": "search", "query": "ތާނަ"}})
	codexNotify(t, c, "item/started", map[string]any{"type": "webSearch", "id": "w2", "query": ""})
	codexNotify(t, c, "item/completed", map[string]any{"type": "webSearch", "id": "w2",
		"action": map[string]any{"type": "openPage", "url": "https://example.com/a"}})
	codexNotify(t, c, "item/started", map[string]any{"type": "commandExecution", "id": "c1", "status": "inProgress",
		"command": "echo token=" + toolTestToken, "commandActions": []any{}})
	codexNotify(t, c, "item/completed", map[string]any{"type": "commandExecution", "id": "c1", "status": "failed",
		"command": "echo token=" + toolTestToken, "exitCode": 2})
	codexNotify(t, c, "item/started", map[string]any{"type": "fileChange", "id": "f1", "status": "inProgress",
		"changes": []any{map[string]any{"path": "notes.md", "kind": map[string]any{"type": "update"}, "diff": "+x"}}})
	codexNotify(t, c, "item/completed", map[string]any{"type": "fileChange", "id": "f1", "status": "completed",
		"changes": []any{map[string]any{"path": "notes.md", "kind": map[string]any{"type": "update"}, "diff": "+x"}}})
	// Edzet's own MCP calls are reported by Edzet's MCP server.
	codexNotify(t, c, "item/started", map[string]any{"type": "mcpToolCall", "id": "m1", "server": "edzet", "tool": "edzet_get_document",
		"status": "inProgress", "arguments": map[string]any{"id": "d1"}})
	codexNotify(t, c, "item/completed", map[string]any{"type": "mcpToolCall", "id": "m1", "server": "edzet", "tool": "edzet_get_document",
		"status": "completed", "arguments": map[string]any{"id": "d1"}})
	codexNotify(t, c, "item/started", map[string]any{"type": "mcpToolCall", "id": "m2", "server": "github", "tool": "search",
		"status": "inProgress", "arguments": map[string]any{"q": "x", "access_token": "ghp_secret"}})
	codexNotify(t, c, "item/completed", map[string]any{"type": "mcpToolCall", "id": "m2", "server": "github", "tool": "search",
		"status": "completed", "error": map[string]any{"message": "denied"}})
	codexNotify(t, c, "item/started", map[string]any{"type": "collabAgentToolCall", "id": "a1", "tool": "spawnAgent",
		"status": "inProgress", "prompt": "Check sources"})
	codexNotify(t, c, "item/completed", map[string]any{"type": "collabAgentToolCall", "id": "a1", "tool": "spawnAgent", "status": "completed"})
	sameRows(t, r.tools(),
		"tool web_search Running", "tool web_search Done",
		"tool web_search Running", "tool web_fetch Done",
		"tool command Running", "tool command Failed",
		"tool file_change Running", "tool file_change Done",
		"tool mcp__github__search Running", "tool mcp__github__search Failed",
		"tool agent_spawnAgent Running", "tool agent_spawnAgent Done")
	r.leaks(t, toolTestToken, "ghp_secret")
	var query, url, files bool
	for _, event := range r.events {
		query = query || strings.Contains(event.Arguments, `"query": "ތާނަ"`)
		url = url || strings.Contains(event.Arguments, `"url": "https://example.com/a"`)
		files = files || strings.Contains(event.Arguments, "update notes.md")
	}
	if !query || !url || !files {
		t.Fatalf("arguments missing (query %v, url %v, files %v): %+v", query, url, files, r.events)
	}
}

func acpUpdate(t *testing.T, c *acpClient, kind string, call map[string]any) {
	t.Helper()
	update := map[string]any{"sessionUpdate": kind}
	for key, value := range call {
		update[key] = value
	}
	params, _ := json.Marshal(map[string]any{"sessionId": "s1", "update": update})
	if err := c.handle(context.Background(), acpIncoming{acpMessage: acpMessage{Method: "session/update"}, Params: params}); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityNativeToolsWithoutDuplicateEdzetCalls(t *testing.T) {
	t.Parallel()
	var r recorder
	c := &acpClient{session: "s1", prompting: true, stream: newStream("antigravity", toolTestToken, r.emit)}
	// Edzet calls, however agy names them, stay with the server's own rows.
	edzetCalls := []map[string]any{
		{"toolCallId": "e1", "name": "mcp_edzet_edzet_get_document", "kind": "other", "status": "pending"},
		{"toolCallId": "e2", "title": "edzet_update_document", "status": "pending"},
		{"toolCallId": "e3", "title": "call_mcp_tool", "kind": "other", "status": "pending"},
		{"toolCallId": "e4", "title": "Tool", "_meta": map[string]any{"mcpServerName": "edzet", "mcpToolName": "edzet_search_tools"}},
		{"toolCallId": "e5", "title": "call_mcp_tool", "rawInput": map[string]any{"server_name": "edzet", "tool_name": "edzet_call_tool"}},
	}
	for _, call := range edzetCalls {
		acpUpdate(t, c, "tool_call", call)
		acpUpdate(t, c, "tool_call_update", map[string]any{"toolCallId": call["toolCallId"], "status": "completed"})
	}
	// A progress row is not a tool.
	acpUpdate(t, c, "tool_call", map[string]any{"toolCallId": "p1", "title": "Process step", "status": "pending"})
	acpUpdate(t, c, "tool_call", map[string]any{"toolCallId": "k1", "kind": "think", "title": "Thinking", "status": "pending"})
	// Native calls show with their status.
	acpUpdate(t, c, "tool_call", map[string]any{"toolCallId": "w1", "kind": "fetch", "title": "Searching the web for ދިވެހި",
		"status": "pending", "rawInput": map[string]any{"query": "ދިވެހި"}})
	acpUpdate(t, c, "tool_call_update", map[string]any{"toolCallId": "w1", "status": "in_progress"})
	acpUpdate(t, c, "tool_call_update", map[string]any{"toolCallId": "w1", "status": "completed"})
	acpUpdate(t, c, "tool_call", map[string]any{"toolCallId": "x1", "kind": "execute", "title": "Run ls",
		"status": "pending", "rawInput": map[string]any{"command": "ls", "env": map[string]any{"API_TOKEN": "abc123"}}})
	acpUpdate(t, c, "tool_call_update", map[string]any{"toolCallId": "x1", "status": "failed"})
	acpUpdate(t, c, "tool_call", map[string]any{"toolCallId": "g1", "name": "mcp_github_search", "kind": "other", "status": "pending"})
	acpUpdate(t, c, "tool_call_update", map[string]any{"toolCallId": "g1", "status": "completed"})
	acpUpdate(t, c, "tool_call", map[string]any{"toolCallId": "r1", "kind": "read", "title": "Read notes.md",
		"locations": []any{map[string]any{"path": "/vault/notes.md"}}, "status": "completed"})
	sameRows(t, r.tools(),
		"tool fetch Running", "tool fetch Done",
		"tool execute Running", "tool execute Failed",
		"tool mcp_github_search Running", "tool mcp_github_search Done",
		"tool read Done")
	r.leaks(t, "abc123", toolTestToken)
	for _, event := range r.events {
		if event.Kind == "tool" && event.ToolName == "fetch" && !strings.Contains(event.Arguments, "Searching the web for ދިވެހި") {
			t.Fatalf("web search title missing: %q", event.Arguments)
		}
	}
}

func TestToolArgumentsRedactAndShorten(t *testing.T) {
	t.Parallel()
	redact := TextRedactor(toolTestToken)
	long := strings.Repeat("ދ", 1000)
	raw, _ := json.Marshal(map[string]any{"content": long + toolTestToken, "password": "hunter2",
		"nested": []any{map[string]any{"Authorization": "x"}, "Bearer " + toolTestToken}})
	got := ToolArguments(raw, redact)
	for _, leak := range []string{toolTestToken, "hunter2", toolTestToken[:32]} {
		if strings.Contains(got, leak) {
			t.Fatalf("leaked %q: %s", leak, got)
		}
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if content := parsed["content"].(string); len(content) > toolValueLimit+len("…") || !strings.HasSuffix(content, "…") {
		t.Fatalf("long value not shortened: %d bytes", len(content))
	}
	if ToolArguments(nil, redact) != "" || ToolArguments(json.RawMessage(`{}`), redact) != "" {
		t.Fatal("empty input should show no arguments")
	}
}

func TestNativeToolRowsAreBounded(t *testing.T) {
	t.Parallel()
	var r recorder
	s := newStream("claude", toolTestToken, r.emit)
	for i := range eventLimit + 5 {
		s.tool(fmt.Sprint(i), "Read", "Running", "")
	}
	if len(s.tools) != eventLimit {
		t.Fatalf("tracked %d calls", len(s.tools))
	}
	// A finished call never goes back to running.
	s.tool("0", "", "Done", "")
	s.tool("0", "", "Running", "")
	if last := r.events[len(r.events)-1]; last.Status != "Done" {
		t.Fatalf("finished call reopened: %+v", last)
	}
}

func TestUnknownNativeToolIsToolActivity(t *testing.T) {
	t.Parallel()
	var r recorder
	tools := &edzetTools{names: map[string]bool{"edzet_search_tools": true}}
	redact := TextRedactor("key")
	for _, name := range []string{"web_search", "edzet_missing"} {
		tools.call(context.Background(), name, "{}", redact, r.emit)
	}
	sameRows(t, r.tools(), "tool web_search Failed", "mcp edzet_missing Failed")
}

func TestProviderToolContentSeparatesImagesFromText(t *testing.T) {
	t.Parallel()
	jpeg := &sdk.ImageContent{MIMEType: "image/jpeg", Data: []byte{255, 216, 255, 224}}
	png := &sdk.ImageContent{MIMEType: "image/png", Data: []byte("\x89PNG\r\n\x1a\n")}
	out := &sdk.CallToolResult{Content: []sdk.Content{jpeg, png}, StructuredContent: map[string]string{"base64PNG": base64.StdEncoding.EncodeToString(png.Data)}}
	ok, text, images := providerToolContent(out)
	if !ok || text != "Done." || len(images) != 2 || images[0] != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(jpeg.Data) || images[1] != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png.Data) {
		t.Fatal("image content mixed with structured text")
	}
	out.Content = append(out.Content, &sdk.TextContent{Text: "Page 1"})
	if _, text, images := providerToolContent(out); text != "Page 1" || len(images) != 2 {
		t.Fatal("missing mixed image/text result")
	}
	out.Content = []sdk.Content{&sdk.ImageContent{MIMEType: "image/jpeg", Data: png.Data}}
	if _, text, images := providerToolContent(out); len(images) > 0 || !strings.Contains(text, "omitted") {
		t.Fatal("image with mismatched MIME type was sent")
	}
}
