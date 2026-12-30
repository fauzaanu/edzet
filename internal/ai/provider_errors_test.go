package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// claudeLines feeds stream-json lines to a Claude stream and returns the
// events it emitted.
func claudeLines(lines ...string) (*stream, []Event) {
	var events []Event
	s := newStream("claude", fakeACPToken, func(event Event) { events = append(events, event) })
	for _, line := range lines {
		s.consume([]byte(line))
	}
	return s, events
}

// Claude Code reports API errors as synthetic assistant text (#17).
func TestClaudeSyntheticErrorIsNeverAReply(t *testing.T) {
	s, events := claudeLines(
		`{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"There's an issue with the selected model (x)."}]},"error":"model_not_found","is_api_error_message":true,"api_error_status":404}`,
		`{"type":"result","subtype":"success","is_error":true,"terminal_reason":"api_error","result":"There's an issue with the selected model (x)."}`,
	)
	for _, event := range events {
		if event.Kind == "response" {
			t.Fatal("synthetic API error was emitted as a reply")
		}
	}
	if !s.failed || s.failure("Claude Code") != "Claude Code: There's an issue with the selected model (x)." {
		t.Fatalf("failure = %q", s.failure("Claude Code"))
	}
	s, _ = claudeLines(`{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["Overloaded: Bearer ` + fakeACPToken + `"]}`)
	if got := s.failure("Claude Code"); got != "Claude Code: Overloaded: Bearer [redacted]" {
		t.Fatalf("result errors = %q", got)
	}
}

// Claude 5.5 streams thinking as token estimates (#21).
func TestClaudeThinkingTokensAndNarration(t *testing.T) {
	s, events := claudeLines(
		`{"type":"system","subtype":"init","mcp_servers":[{"name":"edzet","status":"connected"}],"mcp_server_errors":null}`,
		`{"type":"system","subtype":"thinking_tokens","estimated_tokens":50}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"","estimated_tokens":120}}}`,
		`{"type":"stream_event","event":{"type":"message_start"}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"I'll check. "}}}`,
		`{"type":"stream_event","parent_tool_use_id":"tool-1","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"subagent text"}}}`,
		`{"type":"stream_event","event":{"type":"message_start"}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ދިވެހި"}}}`,
		`{"type":"assistant","message":{"model":"claude-haiku-5-5","content":[{"type":"thinking","thinking":"late"},{"type":"text","text":"ދިވެހި"}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"stop_reason":"end_turn","result":"ދިވެހި"}`,
	)
	var thinking []string
	for _, event := range events {
		if event.Kind == "thinking" {
			thinking = append(thinking, event.Text)
		}
		if event.Kind == "response" && strings.Contains(event.Text, "subagent") {
			t.Fatal("subagent text reached the reply")
		}
	}
	if s.failed || s.replyText() != "ދިވެހި" ||
		!slices.Equal(thinking, []string{"Thinking (about 50 tokens)", "Thinking (about 120 tokens)", "I'll check. "}) {
		t.Fatalf("reply %q, thinking %q", s.replyText(), thinking)
	}
}

func TestClaudeAbnormalStopsAndMCPFailure(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`{"type":"result","subtype":"success","is_error":false,"stop_reason":"max_tokens","result":"Partial"}`,
			"Claude Code: Claude reached its output limit, so the reply is incomplete"},
		{`{"type":"result","subtype":"success","is_error":false,"stop_reason":"refusal","result":"No"}`,
			"Claude Code: Claude declined this request"},
		{`{"type":"system","subtype":"init","mcp_servers":[{"name":"edzet","status":"failed"}]}`,
			"Claude Code: Claude Code could not connect to Edzet's local tools"},
	} {
		stopped := false
		s := newStream("claude", fakeACPToken, func(Event) {})
		s.stop = func() { stopped = true }
		s.consume([]byte(tc.line))
		if !s.failed || s.failure("Claude Code") != tc.want {
			t.Fatalf("%s: failure %q", tc.line, s.failure("Claude Code"))
		}
		if strings.Contains(tc.line, "init") && !stopped {
			t.Fatal("MCP startup failure did not stop Claude Code")
		}
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// writeFakeClaude installs a fake claude that runs the shell body.
func writeFakeClaude(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

// runClaudeFixture runs the fake claude, cancelling once it reports its
// session when cancel is set.
func runClaudeFixture(t *testing.T, cancel bool) Run {
	t.Helper()
	events := make(chan Event, 64)
	runner := NewRunner(t.TempDir(), func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		return Access{URL: "http://127.0.0.1:1/mcp", Token: fakeACPToken}, func() {}
	}, func(event Event) { events <- event }, nil)
	defer runner.Close()
	id, err := runner.Start(Request{Harness: "claude", Prompt: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for {
		select {
		case event := <-events:
			if cancel && event.Kind == "session" {
				_ = runner.Cancel(id)
			}
			if event.Kind == "status" && event.Status != "running" {
				run, _ := runner.Get(id)
				run.Events = append(run.Events, event)
				return run
			}
		case <-deadline:
			t.Fatal("Claude fixture did not finish")
		}
	}
}

// A CLI that exits without a structured error reports its stderr (#17).
func TestCLIFailureIncludesStderr(t *testing.T) {
	writeFakeClaude(t, `cat >/dev/null; echo "debug noise" >&2; echo "Error: Invalid API key · Please run /login" >&2; exit 1`)
	run := runClaudeFixture(t, false)
	want := "Claude Code returned no usable response. Check its installation and sign-in. It reported: Error: Invalid API key · Please run /login"
	if run.Status != "failed" || run.Events[len(run.Events)-1].Text != want {
		t.Fatalf("%s %q", run.Status, run.Events[len(run.Events)-1].Text)
	}
}

func TestCLIFailureStripsANSIAndRedactsStyledSecrets(t *testing.T) {
	stderr := &tailBuffer{limit: 4 << 10}
	_, _ = stderr.Write([]byte("\x1b[2m2026-12-23T22:48:07.470381Z\x1b[0m \x1b[31mERROR\x1b[0m \x1b[2mcodex_mcp::connection_manager\x1b[0m\x1b[2m:\x1b[0m MCP tool call failed during startup \x1b[3mserver\x1b[0m\x1b[2m=\x1b[0mcua_repl\n"))
	got := cliFailure("Codex", stderr, TextRedactor())
	want := "Codex returned no usable response. Check its installation and sign-in. It reported: 2026-12-23T22:48:07.470381Z ERROR codex_mcp::connection_manager: MCP tool call failed during startup server=cua_repl"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}

	styledSecret := &tailBuffer{limit: 4 << 10}
	_, _ = styledSecret.Write([]byte("\x1b[31mAuthorization: Bearer sk-or-v1-\x1b[0m1234567890abcdef1234567890abcdef\n"))
	gotSecret := cliFailure("Codex", styledSecret, TextRedactor())
	if strings.Contains(gotSecret, "\x1b") || strings.Contains(gotSecret, "1234567890abcdef") {
		t.Fatalf("expected ANSI stripped and styled secret redacted, got %q", gotSecret)
	}
}

// Cancel sends SIGTERM first so the CLI can end the turn and save its
// session (#27).
func TestCancelTerminatesGracefully(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "terminated")
	writeFakeClaude(t, `trap 'echo term > "`+marker+`"; exit 0' TERM
printf '%s\n' '{"type":"system","subtype":"init","session_id":"graceful-session"}'
while :; do sleep 0.05; done`)
	run := runClaudeFixture(t, true)
	if run.Status != "cancelled" {
		t.Fatalf("status %s", run.Status)
	}
	if data, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(data)) != "term" {
		t.Fatal("cancellation did not send SIGTERM before killing the CLI")
	}
}

// An idle CLI fails with a clear message instead of wedging its session (#20).
func TestIdleClaudeRunFails(t *testing.T) {
	previous := idleTimeout
	idleTimeout = 150 * time.Millisecond
	defer func() { idleTimeout = previous }()
	writeFakeClaude(t, `printf '%s\n' '{"type":"system","subtype":"init","session_id":"idle-session"}'
while :; do sleep 0.02; done`)
	run := runClaudeFixture(t, false)
	if run.Status != "failed" || run.Events[len(run.Events)-1].Text != idleFailure() {
		t.Fatalf("%s %q", run.Status, run.Events[len(run.Events)-1].Text)
	}
}

// Steady output keeps a long run alive past the idle timeout.
func TestActiveRunOutlivesIdleTimeout(t *testing.T) {
	previous := idleTimeout
	idleTimeout = 450 * time.Millisecond
	defer func() { idleTimeout = previous }()
	writeFakeClaude(t, `i=0
while [ $i -lt 10 ]; do printf '%s\n' '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"."}}}'; sleep 0.08; i=$((i+1)); done
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"done after 0.8s"}'`)
	run := runClaudeFixture(t, false)
	if run.Status != "done" || run.Text != "done after 0.8s" {
		t.Fatalf("%s %q", run.Status, run.Text)
	}
}

// The snapshot keeps status, session and MCP events while streamed text
// grows (#26).
func TestRunSnapshotKeepsActivityDuringLongStreams(t *testing.T) {
	var events []Event
	add := func(event Event) { events = retainEvent(events, event) }
	add(Event{Kind: "status", Status: "running"})
	add(Event{Kind: "session", SessionID: "s"})
	add(Event{Kind: "thinking", Text: "Plan"})
	add(Event{Kind: "mcp", CallID: "1", Status: "Running"})
	add(Event{Kind: "mcp", CallID: "1", Status: "Done"})
	for i := range 5000 {
		add(Event{Kind: "response", Text: fmt.Sprint(i)})
	}
	for i := range 300 {
		add(Event{Kind: "mcp", CallID: fmt.Sprint("x", i), Status: "Done"})
		add(Event{Kind: "response", Text: fmt.Sprint("r", i)})
	}
	if len(events) > eventLimit {
		t.Fatalf("snapshot grew to %d events", len(events))
	}
	kinds := map[string]bool{}
	for _, event := range events {
		kinds[event.Kind+event.Status+event.CallID] = true
	}
	if events[len(events)-1].Text != "r299" || !kinds["mcpDonex299"] {
		t.Fatal("snapshot lost the latest events")
	}
	small := []Event{}
	for _, event := range []Event{{Kind: "status"}, {Kind: "session"}, {Kind: "thinking", Text: "a"}, {Kind: "mcp", CallID: "1"}} {
		small = retainEvent(small, event)
	}
	for i := range 1000 {
		small = retainEvent(small, Event{Kind: "response", Text: fmt.Sprint(i)})
	}
	if len(small) != 5 || small[3].Kind != "mcp" || small[4].Text != "999" {
		t.Fatalf("streamed text evicted activity: %+v", small[:4])
	}
}

// #28: Claude aliases, deduplicated agy models and Codex plan tiers.
func TestModelCatalogsAndPlans(t *testing.T) {
	writeFakeClaude(t, "exit 0")
	ids := []string{}
	for _, model := range listModels(context.Background(), "claude", t.TempDir()) {
		ids = append(ids, model.ID)
	}
	if !slices.Equal(ids, []string{"", "fable", "opus", "sonnet", "haiku"}) {
		t.Fatalf("Claude models = %v", ids)
	}
	var session acpSession
	if err := json.Unmarshal([]byte(`{"sessionId":"s","configOptions":[{"id":"model","category":"model","type":"select","options":[
		{"value":"gemini-4-neon","name":"Gemini 4 Neon"},{"value":"orchestrator","name":"Orchestrator"}]}],
		"models":{"availableModels":[{"modelId":"gemini-4-neon-high","name":"Gemini 4 Neon (High)"},
		{"modelId":"gemini-4-neon-low","name":"Gemini 4 Neon (Low)"},{"modelId":"orchestrator","name":"Orchestrator copy"}]}}`), &session); err != nil {
		t.Fatal(err)
	}
	ids = ids[:0]
	for _, model := range acpModels(session) {
		ids = append(ids, model.ID+"="+model.Label)
	}
	if !slices.Equal(ids, []string{"orchestrator=Orchestrator", "gemini-4-neon-high=Gemini 4 Neon (High)", "gemini-4-neon-low=Gemini 4 Neon (Low)"}) {
		t.Fatalf("agy models = %v", ids)
	}
	if method, _ := session.modelSelection("gemini-4-neon-low"); method != "session/set_model" {
		t.Fatal("effort variant was not selected with session/set_model")
	}
	if method, _ := session.modelSelection("gemini-4-neon"); method != "session/set_config_option" {
		t.Fatal("base model was not selected with the model config option")
	}
	for plan, want := range map[string]string{"prolite": "Pro Lite", "promax": "Pro Max", "ent26": "Enterprise",
		"self_serve_business_usage_based": "Business", "edu_plus": "Edu Plus", "sci_plus": "Science Plus"} {
		entry := HarnessUsage{}
		parseCodexLimits([]byte(`{"rateLimits":{"limitId":"codex","planType":"`+plan+`"}}`), &entry)
		if entry.Plan != want {
			t.Fatalf("%s = %q", plan, entry.Plan)
		}
	}
}

// Native ACP image blocks carry attached images (#25).
func TestACPPromptImages(t *testing.T) {
	const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII="
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	image := must(runner.StageAttachmentBytes("pixel.png", pixelPNG))
	doc := must(runner.StageAttachmentBytes("note.html", "PHA+bm90ZTwvcD4="))
	files := must(runner.resolveAttachments([]ChatAttachment{image, doc}))
	prompt := must(acpPrompt("Look", files, true))
	if len(prompt) != 2 || prompt[1]["type"] != "image" || prompt[1]["mimeType"] != "image/png" || prompt[1]["data"] != pixelPNG {
		t.Fatalf("prompt = %v", prompt)
	}
	if text := must(acpPrompt("Look", files, false)); len(text) != 1 {
		t.Fatal("image blocks sent to an agent without image support")
	}
}
