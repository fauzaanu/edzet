package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeEdzetMCP serves a tool search catalog like Edzet's loopback server.
// Each call emits Running and Done activity through the run's grant, as the
// real server's observer does.
type fakeEdzetMCP struct {
	server   *httptest.Server
	token    string
	mu       sync.Mutex
	calls    []string
	readOnly []bool
	emit     func(Event)
	block    chan struct{}
	release  chan struct{}
}

func newFakeEdzetMCP(t *testing.T) *fakeEdzetMCP {
	t.Helper()
	f := &fakeEdzetMCP{token: NewToken(), release: make(chan struct{})}
	server := sdk.NewServer(&sdk.Implementation{Name: "edzet", Version: "test"}, nil)
	schema := map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "arguments": map[string]any{"type": "object"}}}
	server.AddTool(&sdk.Tool{Name: "edzet_search_tools", Description: "Search Edzet tools.", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: `{"tools":["edzet_update_document"]}`}}}, nil
		})
	server.AddTool(&sdk.Tool{Name: "edzet_call_tool", Description: "Call an Edzet tool.", InputSchema: schema},
		func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var input struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &input)
			f.mu.Lock()
			f.calls = append(f.calls, input.Name+" "+string(input.Arguments))
			emit, block := f.emit, f.block
			f.mu.Unlock()
			event := Event{Kind: "mcp", CallID: uuid.NewString(), ToolName: input.Name, Status: "Running", Arguments: RedactArguments(input.Arguments, TextRedactor(f.token))}
			emit(event)
			if block != nil {
				close(block)
				select {
				case <-ctx.Done():
				case <-f.release:
				}
				return nil, context.Canceled
			}
			event.Status = "Done"
			emit(event)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Updated paragraph 2."}}}, nil
		})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+f.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(f.server.Close)
	t.Cleanup(func() { close(f.release) })
	return f
}

func (f *fakeEdzetMCP) grant(_ context.Context, readOnly bool, _ []AttachedFile, emit func(Event)) (Access, func()) {
	f.mu.Lock()
	f.readOnly = append(f.readOnly, readOnly)
	f.emit = emit
	f.mu.Unlock()
	return Access{URL: f.server.URL + "/mcp", Token: f.token}, func() {}
}

type recordedEvents struct {
	mu     sync.Mutex
	events []Event
}

func (r *recordedEvents) add(event Event) {
	r.mu.Lock()
	r.events = append(r.events, event)
	r.mu.Unlock()
}

func (r *recordedEvents) all() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

func openRouterSSE(w http.ResponseWriter, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, chunk := range chunks {
		fmt.Fprint(w, "data: "+chunk+"\n\n")
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

type openRouterToolRequest struct {
	Model    string
	Tools    []openRouterTool
	Messages []struct {
		Role             string
		Content          json.RawMessage
		ToolCalls        []openRouterToolCall `json:"tool_calls"`
		ToolCallID       string               `json:"tool_call_id"`
		ReasoningDetails []map[string]any     `json:"reasoning_details"`
	}
}

func catalogHandler(w http.ResponseWriter, req *http.Request) bool {
	switch req.URL.Path {
	case "/models":
		fmt.Fprint(w, `{"data":[
		{"id":"test/tools","name":"Tools","supported_parameters":["tools","reasoning"],"architecture":{"output_modalities":["text"]}},
		{"id":"test/plain","name":"Plain","supported_parameters":["temperature"],"architecture":{"output_modalities":["text"]}}
		]}`)
		return true
	case "/images/models":
		fmt.Fprint(w, `{"data":[]}`)
		return true
	}
	return false
}

func TestOpenRouterToolLoop(t *testing.T) {
	mcp := newFakeEdzetMCP(t)
	var mu sync.Mutex
	var requests []openRouterToolRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if catalogHandler(w, req) {
			return
		}
		if req.Header.Get("Authorization") != "Bearer "+openRouterTestKey {
			t.Error("missing OpenRouter key")
		}
		var body openRouterToolRequest
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		requests = append(requests, body)
		round := len(requests)
		mu.Unlock()
		switch round {
		case 1:
			openRouterSSE(w,
				`{"choices":[{"delta":{"reasoning_details":[{"type":"reasoning.text","text":"Find ","index":0}]}}]}`,
				`{"choices":[{"delta":{"reasoning_details":[{"type":"reasoning.text","text":"the tool","index":0,"signature":"sig"}]}}]}`,
				`{"choices":[{"delta":{"content":"Let me edit it."}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"edzet_call_tool","arguments":"{\"name\":\"edzet_update_document\","}}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"arguments\":{\"id\":\"d1\",\"apiKey\":\"`+openRouterTestKey+`\"}}"}}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"edzet_missing","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
		default:
			openRouterSSE(w, `{"choices":[{"delta":{"content":"Done editing."},"finish_reason":"stop"}]}`)
		}
	}))
	defer server.Close()

	var events recordedEvents
	runner := NewRunner(t.TempDir(), mcp.grant, events.add, nil)
	defer runner.Close()
	runner.openRouter.baseURL = server.URL
	if err := runner.SetOpenRouterKey(openRouterTestKey); err != nil {
		t.Fatal(err)
	}
	id, err := runner.Start(Request{Harness: openRouterID, Model: "test/tools", Prompt: "Edit paragraph 2.", Scope: Scope{DocumentID: "d1"}})
	if err != nil {
		t.Fatal(err)
	}
	run := finishedOpenRouterRun(t, runner, id)
	if run.Status != "done" || run.Text != "Done editing." {
		t.Fatalf("run = %s %q", run.Status, run.Text)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	var names []string
	for _, tool := range requests[0].Tools {
		names = append(names, tool.Function.Name)
	}
	slices.Sort(names)
	if strings.Join(names, ",") != "edzet_call_tool,edzet_search_tools" {
		t.Fatalf("tools = %v", names)
	}
	second := requests[1].Messages
	if len(second) != 4 || second[1].Role != "assistant" || len(second[1].ToolCalls) != 2 ||
		second[1].ToolCalls[0].ID != "call_a" || second[1].ToolCalls[0].Function.Name != "edzet_call_tool" ||
		second[2].Role != "tool" || second[2].ToolCallID != "call_a" || !strings.Contains(string(second[2].Content), "Updated paragraph 2.") ||
		second[3].ToolCallID != "call_b" || !strings.Contains(string(second[3].Content), "unknown tool") {
		t.Fatalf("tool turn messages = %+v", second)
	}
	if details := second[1].ReasoningDetails; len(details) != 1 || details[0]["text"] != "Find the tool" || details[0]["signature"] != "sig" {
		t.Fatalf("reasoning_details = %+v", details)
	}
	mcp.mu.Lock()
	calls, readOnly := mcp.calls, mcp.readOnly
	mcp.mu.Unlock()
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "edzet_update_document ") || len(readOnly) != 1 || readOnly[0] {
		t.Fatalf("MCP calls = %v read-only = %v", calls, readOnly)
	}
	var activity []string
	thinking := ""
	for _, event := range events.all() {
		data, _ := json.Marshal(event)
		if strings.Contains(string(data), openRouterTestKey) || strings.Contains(string(data), mcp.token) {
			t.Fatalf("secret leaked into event %s", data)
		}
		switch event.Kind {
		case "mcp":
			activity = append(activity, event.ToolName+" "+event.Status)
		case "thinking":
			thinking = event.Text
		case "response":
			if strings.Contains(event.Text, "Let me edit") && event.Text != "" && run.Text == event.Text {
				t.Fatal("narration became the reply")
			}
		}
	}
	if strings.Join(activity, ",") != "edzet_update_document Running,edzet_update_document Done,edzet_missing Failed" {
		t.Fatalf("activity = %v", activity)
	}
	if !strings.Contains(thinking, "Let me edit it.") {
		t.Fatalf("narration not moved to thinking: %q", thinking)
	}
}

func TestOpenRouterToolSupport(t *testing.T) {
	mcp := newFakeEdzetMCP(t)
	var mu sync.Mutex
	var bodies []openRouterToolRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if catalogHandler(w, req) {
			return
		}
		var body openRouterToolRequest
		_ = json.NewDecoder(req.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if body.Model == "test/unknown" {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprintf(w, `{"error":{"code":404,"message":"No endpoints found that support tool use. Key %s"}}`, openRouterTestKey)
			return
		}
		openRouterSSE(w, `{"choices":[{"delta":{"content":"Polished."},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()
	runner := NewRunner(t.TempDir(), mcp.grant, nil, nil)
	defer runner.Close()
	runner.openRouter.baseURL = server.URL
	if err := runner.SetOpenRouterKey(openRouterTestKey); err != nil {
		t.Fatal(err)
	}
	start := func(model string, readOnly bool) Run {
		t.Helper()
		id, err := runner.Start(Request{Harness: openRouterID, Model: model, Prompt: "Polish.", ReadOnly: readOnly})
		if err != nil {
			t.Fatal(err)
		}
		return finishedOpenRouterRun(t, runner, id)
	}
	// The catalog says the model takes no tools: chat fails clearly before
	// any completion request.
	if run := start("test/plain", false); run.Status != "failed" || !strings.Contains(eventText(run), errOpenRouterNoTools) {
		t.Fatalf("chat without tools = %s %q", run.Status, eventText(run))
	}
	mu.Lock()
	if len(bodies) != 0 {
		t.Fatal("sent a chat request to a model without tools")
	}
	mu.Unlock()
	// Inline actions carry their source text and run without tools.
	if run := start("test/plain", true); run.Status != "done" || run.Text != "Polished." {
		t.Fatalf("inline without tools = %s %q", run.Status, run.Text)
	}
	// A provider rejection of tools is explained, redacted.
	run := start("test/unknown", false)
	text := eventText(run)
	if run.Status != "failed" || !strings.HasPrefix(text, strings.TrimSuffix(errOpenRouterNoTools, ".")) ||
		strings.Contains(text, openRouterTestKey) || !strings.Contains(text, "No endpoints found") {
		t.Fatalf("tool rejection = %s %q", run.Status, text)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || len(bodies[0].Tools) != 0 || len(bodies[1].Tools) != 2 {
		t.Fatalf("tool fields = %d", len(bodies))
	}
}

func TestOpenRouterToolLoopCancel(t *testing.T) {
	mcp := newFakeEdzetMCP(t)
	mcp.block = make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if catalogHandler(w, req) {
			return
		}
		openRouterSSE(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","type":"function","function":{"name":"edzet_call_tool","arguments":"{\"name\":\"edzet_get_document\",\"arguments\":{}}"}}]},"finish_reason":"tool_calls"}]}`)
	}))
	defer server.Close()
	runner := NewRunner(t.TempDir(), mcp.grant, nil, nil)
	defer runner.Close()
	runner.openRouter.baseURL = server.URL
	if err := runner.SetOpenRouterKey(openRouterTestKey); err != nil {
		t.Fatal(err)
	}
	id, err := runner.Start(Request{Harness: openRouterID, Model: "test/tools", Prompt: "Read it."})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-mcp.block:
	case <-time.After(3 * time.Second):
		t.Fatal("tool call did not start")
	}
	if err := runner.Cancel(id); err != nil {
		t.Fatal(err)
	}
	if run := finishedOpenRouterRun(t, runner, id); run.Status != "cancelled" {
		t.Fatalf("status = %s", run.Status)
	}
}

func eventText(run Run) string {
	for i := len(run.Events) - 1; i >= 0; i-- {
		if run.Events[i].Kind == "status" && run.Events[i].Text != "" {
			return run.Events[i].Text
		}
	}
	return ""
}
