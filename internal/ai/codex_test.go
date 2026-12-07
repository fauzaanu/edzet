package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeCodexDir returns a directory holding a fake `codex` that runs
// TestCodexAppServerProcess with the scenario. Prepend it to PATH.
func fakeCodexDir(t *testing.T, scenario string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	dir := t.TempDir()
	script := "#!/bin/sh\nexec " + quote(self) + " -test.run='^TestCodexAppServerProcess$' -- " + quote(scenario) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// inOrder reports whether text contains the parts in order.
func inOrder(text string, parts ...string) bool {
	for _, part := range parts {
		i := strings.Index(text, part)
		if i < 0 {
			return false
		}
		text = text[i+len(part):]
	}
	return true
}

// TestCodexAppServerProcess is a fake `codex app-server` speaking the v2
// JSON-RPC protocol over stdio.
func TestCodexAppServerProcess(t *testing.T) {
	i := slices.Index(os.Args, "--")
	if i < 0 {
		return
	}
	scenario, args := os.Args[i+1], os.Args[i+2:]
	fail := func(message string) {
		_, _ = os.Stderr.WriteString("fake codex: " + message + "\n")
		os.Exit(3)
	}
	joined := strings.Join(args, " ")
	if len(args) < 3 || args[0] != "app-server" || args[1] != "--listen" || args[2] != "stdio://" {
		fail("not an app-server invocation")
	}
	for _, want := range []string{"--disable shell_tool", "--disable unified_exec", "--disable apps", "--disable plugins",
		"--disable multi_agent", "--disable browser_use", "--disable computer_use", `sandbox_mode="read-only"`,
		`approval_policy="never"`, `web_search="disabled"`, `bearer_token_env_var="EDZET_MCP_TOKEN"`} {
		if !strings.Contains(joined, want) {
			fail("missing isolation " + want)
		}
	}
	token := os.Getenv("EDZET_MCP_TOKEN")
	if token == "" || strings.Contains(joined, token) {
		fail("bearer token not passed by environment")
	}
	url := ""
	for _, arg := range args {
		if rest, ok := strings.CutPrefix(arg, `mcp_servers.edzet={url="`); ok {
			url, _, _ = strings.Cut(rest, `"`)
		}
	}
	input := bufio.NewScanner(os.Stdin)
	input.Buffer(make([]byte, 64<<10), 4<<20)
	output := json.NewEncoder(os.Stdout)
	send := func(message map[string]any) { _ = output.Encode(message) }
	notify := func(method string, params map[string]any) {
		params["threadId"] = "fixture-session"
		send(map[string]any{"method": method, "params": params})
	}
	type request struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
	}
	read := func() request {
		if !input.Scan() {
			os.Exit(0)
		}
		var r request
		if json.Unmarshal(input.Bytes(), &r) != nil {
			fail("invalid JSON")
		}
		return r
	}
	expect := func(method string) request {
		r := read()
		if r.Method != method {
			fail("expected " + method + ", got " + r.Method)
		}
		return r
	}
	reply := func(r request, result any) { send(map[string]any{"id": r.ID, "result": result}) }

	reply(expect("initialize"), map[string]any{"userAgent": "fake"})
	expect("initialized")
	reply(expect("config/read"), map[string]any{
		"config": map[string]any{"mcp_servers": map[string]any{
			"edzet": map[string]any{"url": url}, "userfs": map[string]any{"command": "fs"},
		}},
		"layers": []map[string]any{{"name": map[string]string{"type": "user"},
			"config": map[string]any{"features": map[string]any{"js_repl": true, "goals": false}}}},
	})
	setup := read()
	var thread struct {
		ThreadID string         `json:"threadId"`
		Sandbox  string         `json:"sandbox"`
		Approval string         `json:"approvalPolicy"`
		Excluded bool           `json:"excludeTurns"`
		Config   map[string]any `json:"config"`
	}
	_ = json.Unmarshal(setup.Params, &thread)
	if thread.Sandbox != "read-only" || thread.Approval != "never" || thread.Config["mcp_servers.userfs.enabled"] != false ||
		thread.Config["features.js_repl"] != false || len(thread.Config) != 2 {
		fail("thread is not isolated")
	}
	switch setup.Method {
	case "thread/start":
	case "thread/resume":
		if thread.ThreadID != "fixture-session" || !thread.Excluded {
			fail("wrong resume")
		}
	default:
		fail("unexpected " + setup.Method)
	}
	reply(setup, map[string]any{"thread": map[string]string{"id": "fixture-session"}})
	status := "disabled"
	if scenario == "leak" {
		status = "connected"
	}
	reply(expect("mcpServerStatus/list"), map[string]any{"data": []map[string]string{
		{"name": "edzet", "runtimeStatus": "connected"}, {"name": "userfs", "runtimeStatus": status}}})
	start := expect("turn/start")
	var turn struct {
		Input []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"input"`
		Model  string `json:"model"`
		Effort string `json:"effort"`
	}
	_ = json.Unmarshal(start.Params, &turn)
	prompt := ""
	if len(turn.Input) > 0 {
		prompt = turn.Input[0].Text
	}
	reply(start, map[string]any{"turn": map[string]string{"id": "turn-1", "status": "inProgress"}})
	completed := func(status string, failure string) {
		params := map[string]any{"turn": map[string]any{"id": "turn-1", "status": status}}
		if failure != "" {
			params["turn"].(map[string]any)["error"] = map[string]string{"message": failure}
		}
		notify("turn/completed", params)
	}
	item := func(method, kind, id string, extra map[string]any) {
		value := map[string]any{"type": kind, "id": id}
		for k, v := range extra {
			value[k] = v
		}
		notify(method, map[string]any{"item": value, "turnId": "turn-1"})
	}
	delta := func(method, id, text string) {
		notify(method, map[string]any{"itemId": id, "delta": text, "turnId": "turn-1"})
	}
	awaitInterrupt := func() {
		for {
			r := read()
			if r.Method == "turn/interrupt" {
				_ = os.WriteFile("interrupted", nil, 0600)
				reply(r, map[string]any{})
				completed("interrupted", "")
				return
			}
		}
	}
	answer := func(text string) {
		item("item/started", "agentMessage", "answer", map[string]any{"phase": "final_answer"})
		delta("item/agentMessage/delta", "answer", text[:len(text)/2])
		delta("item/agentMessage/delta", "answer", text[len(text)/2:])
		item("item/completed", "agentMessage", "answer", map[string]any{"phase": "final_answer", "text": text})
		completed("completed", "")
	}
	switch scenario {
	case "chat":
		if turn.Model != "gpt-test" || turn.Effort != "xhigh" {
			fail("model not selected")
		}
		item("item/started", "reasoning", "r1", nil)
		delta("item/reasoning/summaryTextDelta", "r1", "Plan the reply")
		item("item/started", "agentMessage", "c1", map[string]any{"phase": "commentary"})
		delta("item/agentMessage/delta", "c1", "I'll check the document.")
		item("item/started", "mcpToolCall", "t1", map[string]any{"server": "edzet", "tool": "edzet_get_document"})
		item("item/completed", "mcpToolCall", "t1", map[string]any{"server": "edzet"})
		// Phase unknown at start: narration that streams into the reply until a tool call.
		item("item/started", "agentMessage", "c2", nil)
		delta("item/agentMessage/delta", "c2", "Looking further.")
		item("item/started", "mcpToolCall", "t2", map[string]any{"server": "edzet"})
		answer("ދިވެހި reply")
	case "inline":
		ok := true
		switch {
		case strings.Contains(prompt, "Writing action: insert"):
			ok = inOrder(prompt, "Write a line", "🙂", "[Insert here]", "ދިވެހި text")
		case strings.Contains(prompt, "Translate the selected source text"):
			ok = strings.Contains(prompt, `target language "Português do Brasil"`) && strings.HasSuffix(prompt, "ދިވެހި") &&
				!strings.Contains(prompt, "🙂") && !strings.Contains(prompt, "ދިވެހި text")
		}
		if !ok {
			completed("failed", "unexpected prompt")
			return
		}
		answer("suggested edit")
	case "design":
		if !inOrder(prompt, "Return only self-contained CSS", "@page") || !strings.HasSuffix(prompt, "teal ministry letterhead") {
			completed("failed", "unexpected prompt")
			return
		}
		answer("main { color: teal; }")
	case "hold":
		item("item/started", "agentMessage", "c1", nil)
		delta("item/agentMessage/delta", "c1", "Pre-tool narration")
		item("item/started", "mcpToolCall", "t1", map[string]any{"server": "edzet"})
		if prompt == "hold" {
			awaitInterrupt()
			return
		}
		answer("second response")
	case "error":
		notify("error", map[string]any{"error": map[string]string{"message": "Reconnecting 1/5"}, "willRetry": true})
		notify("error", map[string]any{"error": map[string]string{"message": "The 'x' model is not supported. Bearer " + token}, "willRetry": false})
		completed("failed", "The 'x' model is not supported. Bearer "+token)
	case "shell":
		item("item/started", "commandExecution", "x1", map[string]any{"command": "cat /etc/passwd"})
		awaitInterrupt()
	case "approval":
		send(map[string]any{"id": "approve-1", "method": "item/fileChange/requestApproval", "params": map[string]any{}})
		send(map[string]any{"id": "approve-2", "method": "item/commandExecution/requestApproval", "params": map[string]any{}})
		send(map[string]any{"id": "approve-3", "method": "account/chatgptAuthTokens/refresh", "params": map[string]any{}})
		var answers []string
		for len(answers) < 3 {
			r := read()
			answers = append(answers, string(r.Result))
			if string(r.ID) == `"approve-3"` && !strings.Contains(input.Text(), `"error"`) {
				fail("unsupported request was answered")
			}
		}
		if answers[0] != `{"decision":"decline"}` || answers[1] != `{"decision":"decline"}` {
			fail("approval was not declined")
		}
		answer("declined")
	case "silent":
		awaitInterrupt()
	default:
		fail("unknown scenario")
	}
	// Stay alive until Edzet closes stdin.
	for input.Scan() {
	}
}

func runCodexFixture(t *testing.T, scenario string, req Request) (Run, []Event) {
	t.Helper()
	t.Setenv("PATH", fakeCodexDir(t, scenario)+":/usr/bin:/bin")
	events := make(chan Event, 256)
	runner := NewRunner(t.TempDir(), func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		return Access{URL: "http://127.0.0.1:12345/mcp", Token: fakeACPToken}, func() {}
	}, func(event Event) { events <- event }, nil)
	defer runner.Close()
	req.Harness = "codex"
	id, err := runner.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	var published []Event
	deadline := time.After(10 * time.Second)
	for {
		select {
		case event := <-events:
			published = append(published, event)
			if event.Kind == "status" && event.Status != "running" && event.Status != "queued" {
				run, err := runner.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				return run, published
			}
		case <-deadline:
			t.Fatal("Codex fixture run did not finish")
		}
	}
}

func TestCodexAppServerChat(t *testing.T) {
	run, published := runCodexFixture(t, "chat", Request{Model: "gpt-test", Effort: "xhigh", Prompt: "Hello"})
	if run.Status != "done" || run.Text != "ދިވެހި reply" || run.SessionID != "fixture-session" {
		t.Fatalf("unexpected run: %s %q %q", run.Status, run.Text, run.SessionID)
	}
	thinking := ""
	responses := 0
	for _, event := range published {
		switch event.Kind {
		case "response":
			responses++
			if strings.Contains(event.Text, "I'll check") {
				t.Fatal("commentary streamed into the reply")
			}
		case "thinking":
			thinking = event.Text
		}
	}
	if !inOrder(thinking, "Plan the reply", "I'll check the document.", "Looking further.") || responses < 3 {
		t.Fatalf("missing streamed thinking or reply deltas: %q, %d responses", thinking, responses)
	}
	kinds := map[string]int{}
	for _, event := range run.Events {
		kinds[event.Kind]++
	}
	if len(run.Events) > 12 {
		t.Fatalf("streamed text was not coalesced in the snapshot: %v", kinds)
	}
}

func TestCodexAppServerFailures(t *testing.T) {
	for _, tc := range []struct{ scenario, status, want string }{
		{"error", "failed", "Codex: The 'x' model is not supported."},
		{"leak", "failed", "Codex enabled an MCP server other than Edzet"},
		{"shell", "failed", "Codex tried to use a shell command, which Edzet does not allow"},
		{"approval", "done", ""},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			run, published := runCodexFixture(t, tc.scenario, Request{Prompt: "Hello"})
			failure := published[len(published)-1].Text
			if run.Status != tc.status || !strings.HasPrefix(failure, tc.want) {
				t.Fatalf("status %s, failure %q", run.Status, failure)
			}
			if strings.Contains(failure, fakeACPToken) || strings.Contains(failure, "Reconnecting") {
				t.Fatalf("failure leaked a secret or a retried error: %q", failure)
			}
			if tc.status == "failed" && run.Text != "" {
				t.Fatal("a failed run kept reply text")
			}
		})
	}
}

func TestCodexAppServerIdleTimeout(t *testing.T) {
	previous := idleTimeout
	idleTimeout = 400 * time.Millisecond
	defer func() { idleTimeout = previous }()
	run, published := runCodexFixture(t, "silent", Request{Prompt: "Hello"})
	if run.Status != "failed" || published[len(published)-1].Text != idleFailure() {
		t.Fatalf("stalled run was not failed by the idle watchdog: %s %q", run.Status, published[len(published)-1].Text)
	}
}

func TestReadCodexModelList(t *testing.T) {
	requests, input := io.Pipe()
	output, replies := io.Pipe()
	go func() {
		scanner := bufio.NewScanner(requests)
		reply := func(line string) { _, _ = io.WriteString(replies, line+"\n") }
		for scanner.Scan() {
			var request struct {
				ID     int            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			_ = json.Unmarshal(scanner.Bytes(), &request)
			switch {
			case request.Method == "initialize":
				reply(`{"id":1,"result":{}}`)
			case request.Method == "model/list" && request.Params["cursor"] == nil:
				reply(`{"method":"note"}`)
				reply(`{"id":2,"result":{"data":[{"id":"gpt-sol","displayName":"GPT Sol","hidden":false,"supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"ultra"},{"reasoningEffort":"high"}]},{"id":"secret","displayName":"Hidden","hidden":true}],"nextCursor":"p2"}}`)
			case request.Method == "model/list":
				reply(`{"id":3,"result":{"data":[{"id":"gpt-luna","displayName":"GPT Luna","hidden":false,"supportedReasoningEfforts":[]},{"id":"bad id","displayName":"Bad"}],"nextCursor":null}}`)
			}
		}
	}()
	models, ok := readCodexModels(input, output)
	want := []Model{{ID: "gpt-sol", Label: "GPT Sol", Efforts: []string{"low", "high"}}, {ID: "gpt-luna", Label: "GPT Luna"}}
	if !ok || !reflect.DeepEqual(models, want) {
		t.Fatalf("model/list = %+v, %v; want %+v", models, ok, want)
	}
}
