package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"edzet/internal/vault"
)

const fakeACPModel = "gemini-4-hydrogen-low"
const fakeACPToken = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

// tempHome keeps fake Antigravity artifacts out of the real profile.
func tempHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func fakeACPBinary(t *testing.T, name, scenario string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	path := filepath.Join(t.TempDir(), name)
	script := "#!/bin/sh\nexec " + quote(self) + " -test.run='^TestACPAgentProcess$' -- " + quote(scenario) + " \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func fakeACPScenarioBinary(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake CLI")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	path := filepath.Join(t.TempDir(), name)
	script := "#!/bin/sh\n" +
		"if [ -f .scenario ]; then read -r scenario < .scenario; else read -r scenario < ../.scenario; fi\n" +
		"exec " + quote(self) + " -test.run='^TestACPAgentProcess$' -- \"$scenario\" \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func runnerDirWithScenario(t *testing.T, scenario string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".scenario"), []byte(scenario), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAntigravityACP(t *testing.T) {
	runCase := func(t *testing.T, tc struct{ scenario, name, session, model string }, dir string) {
		var mu sync.Mutex
		var events []Event
		runner := NewRunner(dir, func(_ context.Context, readOnly bool, _ []AttachedFile, emit func(Event)) (Access, func()) {
			if !readOnly {
				t.Errorf("%s: run did not preserve the read-only grant", tc.scenario)
			}
			mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/mcp" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+fakeACPToken {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				emit(Event{Kind: "mcp", ToolName: "edzet_get_document", CallID: "server-call", Status: "Running"})
				emit(Event{Kind: "mcp", ToolName: "edzet_get_document", CallID: "server-call", Status: "Done"})
				w.WriteHeader(http.StatusOK)
			}))
			return Access{mcp.URL + "/mcp", fakeACPToken}, mcp.Close
		}, func(event Event) {
			mu.Lock()
			events = append(events, event)
			mu.Unlock()
		}, nil)
		defer runner.Close()
		id, err := runner.Start(Request{Harness: "antigravity", SessionID: tc.session, Model: tc.model, Prompt: "Write in Thaana.", ReadOnly: true})
		if err != nil {
			t.Errorf("%s: %v", tc.scenario, err)
			return
		}
		runner.mu.Lock()
		done := runner.runs[id].done
		runner.mu.Unlock()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			t.Errorf("%s: ACP run did not finish", tc.scenario)
			return
		}
		run, err := runner.Get(id)
		if err != nil || run.Status != "done" || run.Text != "ދިވެހި [redacted]" {
			t.Errorf("%s: unexpected result status %s, usable response %t, error %v", tc.scenario, run.Status, run.Text == "ދިވެހި [redacted]", err)
			return
		}
		wantSession := tc.session
		if wantSession == "" {
			wantSession = "new-session"
		}
		if run.SessionID != wantSession {
			t.Errorf("%s: wrong ACP session ID", tc.scenario)
			return
		}
		var mcpStatuses []string
		var thinking bool
		mu.Lock()
		snap := slices.Clone(events)
		mu.Unlock()
		for _, event := range snap {
			data, _ := json.Marshal(event)
			if strings.Contains(string(data), fakeACPToken[:32]) || strings.Contains(string(data), "replayed text") ||
				strings.Contains(string(data), "Process step") || strings.Contains(string(data), "call_mcp_tool") {
				t.Errorf("%s: token fragment, old transcript or duplicate ACP activity emitted", tc.scenario)
				return
			}
			if event.Kind == "thinking" && event.Text == "Writing plan" {
				thinking = true
			}
			if event.Kind == "mcp" {
				if event.CallID != "server-call" || event.ToolName != "edzet_get_document" {
					t.Errorf("%s: ACP activity did not use the authoritative run-scoped server events", tc.scenario)
					return
				}
				mcpStatuses = append(mcpStatuses, event.Status)
			}
		}
		if !thinking || !slices.Equal(mcpStatuses, []string{"Running", "Done"}) {
			t.Errorf("%s: missing thinking or duplicate MCP activity", tc.scenario)
		}
	}

	agyCases := []struct{ scenario, name, session, model string }{
		{"new", "agy", "", fakeACPModel},
		{"resume", "agy", "existing-session", "Default"},
		{"resume-native", "agy", "existing-session", "Default"},
		{"native-login", "agy", "", "Default"},
	}
	t.Run("agy", func(t *testing.T) {
		path := fakeACPScenarioBinary(t, "agy")
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		var wg sync.WaitGroup
		for _, tc := range agyCases {
			dir := runnerDirWithScenario(t, tc.scenario)
			wg.Go(func() { runCase(t, tc, dir) })
		}
		wg.Wait()
	})
	t.Run("config-option", func(t *testing.T) {
		tc := struct{ scenario, name, session, model string }{"config-option", "antigravity-acp", "", fakeACPModel}
		path := fakeACPBinary(t, tc.name, tc.scenario)
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		runCase(t, tc, t.TempDir())
	})
}

func TestAntigravityFailureMessages(t *testing.T) {
	path := fakeACPScenarioBinary(t, "agy")
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))
	cases := map[string]string{
		"fail-rpc":             "Antigravity reported error -32603: model unavailable for Bearer [redacted] token=[redacted]",
		"fail-disconnect":      "Antigravity disconnected before finishing its reply",
		"fail-refusal":         "Antigravity refused this request",
		"fail-tokens":          "Antigravity reached its token limit before replying",
		"fail-turns":           "Antigravity reached its turn limit before replying",
		"fail-cancelled":       "Antigravity cancelled the turn before replying",
		"fail-empty":           "Antigravity finished with an empty reply",
		"fail-partial-tokens":  "Antigravity reached its token limit, so the reply is incomplete",
		"fail-partial-refusal": "Antigravity refused this request",
		"fail-quota": "Antigravity: ⚠ Third-party quota reached. Please switch to Gemini models or upgrade your subscription " +
			"to increase your limits. Resets in 74h57m51s.",
		"bad-model": "Antigravity could not select this model: Unknown model ID: nonexistent-model Bearer [redacted]",
	}
	var wg sync.WaitGroup
	for scenario, want := range cases {
		dir := runnerDirWithScenario(t, scenario)
		wg.Go(func() {
			var mu sync.Mutex
			var events []Event
			runner := NewRunner(dir, func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
				return Access{"http://127.0.0.1:1/mcp", fakeACPToken}, func() {}
			}, func(event Event) {
				mu.Lock()
				events = append(events, event)
				mu.Unlock()
			}, nil)
			defer runner.Close()
			request := Request{Harness: "antigravity", Prompt: "Write in Thaana.", ReadOnly: true}
			if scenario == "bad-model" {
				request.Model = fakeACPModel
			}
			id, err := runner.Start(request)
			if err != nil {
				t.Errorf("%s: %v", scenario, err)
				return
			}
			runner.mu.Lock()
			done := runner.runs[id].done
			runner.mu.Unlock()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Errorf("%s: ACP run did not finish", scenario)
				return
			}
			run, err := runner.Get(id)
			if err != nil {
				t.Errorf("%s: %v", scenario, err)
				return
			}
			last := run.Events[len(run.Events)-1]
			if run.Status != "failed" || last.Text != want {
				t.Errorf("%s: %s: %q, want %q", scenario, run.Status, last.Text, want)
				return
			}
			// Tool activity comes only from the run-scoped MCP server.
			mu.Lock()
			snap := slices.Clone(events)
			mu.Unlock()
			for _, event := range snap {
				if event.Kind == "mcp" {
					t.Errorf("%s: ACP tool update was shown as activity", scenario)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestAntigravityFailureMessageBounds(t *testing.T) {
	client := &acpClient{stream: newStream("antigravity", fakeACPToken, nil)}
	got := client.promptFailure(&acpRPCError{Code: 1, Message: strings.Repeat("ދ", 1000) + "\n" + fakeACPToken})
	if len(got) > 340 || !utf8.ValidString(got) || strings.ContainsAny(got, "\n") {
		t.Fatalf("unbounded message: %d bytes", len(got))
	}
	got = client.promptFailure(&acpRPCError{Code: 1, Message: strings.Repeat("x", 280) + " " + fakeACPToken})
	if strings.Contains(got, fakeACPToken[:8]) {
		t.Fatal("truncation exposed part of the token")
	}
}

func TestAntigravityCancelRun(t *testing.T) {
	path := fakeACPBinary(t, "agy", "cancel")
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))
	dir := t.TempDir()
	vaultDir := t.TempDir()
	started := make(chan struct{}, 1)
	runner := NewRunner(dir, func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		return Access{"http://127.0.0.1:1/mcp", fakeACPToken}, func() {}
	}, func(e Event) {
		if e.Kind == "thinking" {
			started <- struct{}{}
		}
	}, nil)
	defer runner.Close()
	id, err := runner.Start(Request{Harness: "antigravity", Prompt: "Write in Thaana.", Dir: vaultDir})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("prompt did not start")
	}
	if err := runner.Cancel(id); err != nil {
		t.Fatal(err)
	}
	runner.Close()
	run, err := runner.Get(id)
	if err != nil || run.Status != "cancelled" {
		t.Fatalf("run status = %q, error = %v", run.Status, err)
	}
	if _, err := os.Stat(filepath.Join(vaultDir, "cancel-received")); err != nil {
		t.Fatal("ACP subprocess did not receive the cancellation notification")
	}
}

func TestAntigravityModelDiscovery(t *testing.T) {
	path := fakeACPScenarioBinary(t, "agy")
	t.Setenv("PATH", filepath.Dir(path))
	t.Setenv("HOME", tempHome(t))
	cases := []struct {
		scenario string
		want     []Model
	}{
		// Models without effort variants take the session's thought_level.
		{"discover", []Model{{Label: "Default"}, {ID: fakeACPModel, Label: "Hydrogen"},
			{ID: "other-model", Label: "Other", Efforts: []string{"low", "high"}}}},
		{"discover-signed-out", []Model{{Label: "Default"}}},
	}
	var wg sync.WaitGroup
	for _, tc := range cases {
		dir := runnerDirWithScenario(t, tc.scenario)
		wg.Go(func() {
			runner := NewRunner(dir, nil, nil, nil)
			defer runner.Close()
			if got := runner.ListModels(context.Background(), "antigravity"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s: model catalog = %+v, want %+v", tc.scenario, got, tc.want)
			}
		})
	}
	wg.Wait()
}

func TestAntigravityHasNoPrintCommands(t *testing.T) {
	entries, err := filepath.Glob("*.go")
	if err != nil || len(entries) == 0 {
		t.Fatal("could not find AI sources")
	}
	invocation := regexp.MustCompile(`\bagy\s+(?:-p|--print)(?:[\s=\x22\x60]|$)`)
	legacyFlag := regexp.MustCompile(`"(?:-p|--print|--input-format|--output-format|--resume|--settings)(?:=|")`)
	for _, name := range entries {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if invocation.Match(data) || (name == "antigravity.go" && legacyFlag.Match(data)) {
			t.Errorf("found a legacy Antigravity invocation in %s", name)
		}
	}
}

func TestAntigravityImagine(t *testing.T) {
	runImagine := func(t *testing.T, scenario, dir string) {
		disk, err := vault.Open(t.TempDir())
		if err != nil {
			t.Errorf("%s: %v", scenario, err)
			return
		}
		defer disk.Close()
		runner := NewRunner(dir, nil, nil, nil)
		defer runner.Close()
		var model string
		if scenario == "imagine-inline" {
			model = fakeACPModel
		}
		id, err := runner.Start(Request{Harness: "antigravity", Model: model, Prompt: "A blue lagoon",
			SaveImage: func(_ context.Context, filename, encoded string) (string, error) {
				if scenario == "imagine-invalid" {
					t.Errorf("%s: attempted to import invalid or out-of-session data", scenario)
				}
				return disk.ImportMediaBytes(filename, encoded)
			}})
		if err != nil {
			t.Errorf("%s: %v", scenario, err)
			return
		}
		runner.mu.Lock()
		done := runner.runs[id].done
		runner.mu.Unlock()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			t.Errorf("%s: ACP image run did not finish", scenario)
			return
		}
		run, err := runner.Get(id)
		if err != nil {
			t.Errorf("%s: %v", scenario, err)
			return
		}
		switch scenario {
		case "imagine-invalid":
			last := run.Events[len(run.Events)-1]
			if run.Status != "failed" || run.Text != "" || !strings.Contains(last.Text, "no supported image") {
				t.Errorf("%s: invalid ACP output did not reach raster validation", scenario)
			}
			return
		case "imagine-quota":
			last := run.Events[len(run.Events)-1]
			if run.Status != "failed" || run.Text != "" || last.Text != "Antigravity's image generation quota is exhausted." {
				t.Errorf("%s: image quota failure was not surfaced safely", scenario)
			}
			return
		}
		asset := regexp.MustCompile(`^!\[A blue lagoon\]\((assets/ai-a-blue-lagoon-[a-f0-9]{8}-[a-f0-9]{3}\.png)\)$`).FindStringSubmatch(run.Text)
		if run.Status != "done" || len(asset) != 2 {
			t.Errorf("%s: unexpected ACP image result: %s (%s)", scenario, run.Status, run.Events[len(run.Events)-1].Text)
			return
		}
		file, media, err := disk.OpenMedia(asset[1])
		if err != nil {
			t.Errorf("%s: %v", scenario, err)
			return
		}
		defer file.Close()
		result, err := png.Decode(file)
		if err != nil || result.Bounds() != image.Rect(0, 0, 2, 1) || media.Kind != "image" {
			t.Errorf("%s: vault asset did not decode to the generated PNG", scenario)
		}
	}

	t.Run("agy", func(t *testing.T) {
		path := fakeACPScenarioBinary(t, "agy")
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		var wg sync.WaitGroup
		for _, scenario := range []string{"imagine-inline", "imagine-tool-path", "imagine-message-path", "imagine-invalid", "imagine-quota"} {
			dir := runnerDirWithScenario(t, scenario)
			wg.Go(func() { runImagine(t, scenario, dir) })
		}
		wg.Wait()
	})
	t.Run("imagine-tool-image", func(t *testing.T) {
		path := fakeACPBinary(t, "antigravity-acp", "imagine-tool-image")
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("HOME", tempHome(t))
		runImagine(t, "imagine-tool-image", t.TempDir())
	})
}

// TestACPAgentProcess runs in a fresh subprocess with synthetic protocol data.
func TestACPAgentProcess(t *testing.T) {
	i := slices.Index(os.Args, "--")
	if i < 0 {
		return
	}
	scenario, args := os.Args[i+1], os.Args[i+2:]
	imagine := strings.HasPrefix(scenario, "imagine-")
	require := func(ok bool, failure string) {
		t.Helper()
		if !ok {
			t.Fatal(failure)
		}
	}
	if scenario == "config-option" || scenario == "imagine-tool-image" {
		require(!slices.Contains(args, "acp"), "standalone server received subcommand")
	} else {
		require(len(args) > 0 && args[0] == "acp", "wrong Antigravity subcommand")
		args = args[1:]
	}
	require(slices.Equal(args, []string{"--process-per-session", "--dangerously-skip-permissions", "--log-file", os.DevNull, "--cli_log_file", os.DevNull}), "wrong ACP flags")
	require(!strings.Contains(strings.Join(os.Args, " "), fakeACPToken) && !strings.Contains(strings.Join(os.Environ(), " "), fakeACPToken), "MCP bearer exposed outside ACP stdin")
	work, err := os.Getwd()
	require(err == nil, "missing cwd")
	home, err := os.UserHomeDir()
	require(err == nil, "missing home")
	data := filepath.Join(home, ".gemini", "antigravity-cli")

	input := bufio.NewScanner(os.Stdin)
	output := json.NewEncoder(os.Stdout)
	read := func(method string) acpIncoming {
		t.Helper()
		require(input.Scan(), "missing request "+method)
		var message acpIncoming
		require(json.Unmarshal(input.Bytes(), &message) == nil && message.Version == "2.0" && message.Method == method, "unexpected request "+method)
		return message
	}
	send := func(m acpMessage) {
		t.Helper()
		m.Version = "2.0"
		require(output.Encode(m) == nil, "could not send fake response")
	}
	reply := func(request acpIncoming, result any) { send(acpMessage{ID: request.ID, Result: result}) }
	init := read("initialize")
	var initParams struct {
		Version int             `json:"protocolVersion"`
		Caps    json.RawMessage `json:"clientCapabilities"`
	}
	require(json.Unmarshal(init.Params, &initParams) == nil && initParams.Version == 1 && string(initParams.Caps) == "{}", "ACP initialization enabled extra capabilities")
	capabilities := map[string]any{"loadSession": true, "mcpCapabilities": map[string]any{"http": true}}
	if scenario == "resume-native" {
		capabilities["sessionCapabilities"] = map[string]any{"resume": map[string]any{}, "load": map[string]any{}}
	}
	reply(init, map[string]any{
		"protocolVersion":   1,
		"agentCapabilities": capabilities,
		"authMethods":       []map[string]string{{"id": "gemini-api-key"}, {"id": "oauth-personal"}},
	})

	method, sid := "session/new", "new-session"
	switch scenario {
	case "resume":
		method, sid = "session/load", "existing-session"
	case "resume-native":
		// session/resume reopens the session without replaying history.
		method, sid = "session/resume", "existing-session"
	}
	setup := read(method)
	if scenario == "native-login" || scenario == "discover-signed-out" {
		send(acpMessage{ID: setup.ID, Error: &acpRPCError{Code: -32000, Message: "Authentication required"}})
		if scenario == "discover-signed-out" {
			require(!input.Scan(), "model discovery attempted interactive sign-in")
			return
		}
		signIn := read("authenticate")
		require(string(signIn.Params) == `{"methodId":"oauth-personal"}`, "sign-in requested anything beyond native OAuth")
		reply(signIn, struct{}{})
		setup = read(method)
	}
	var request struct {
		CWD     string         `json:"cwd"`
		Session string         `json:"sessionId"`
		Servers []acpMCPServer `json:"mcpServers"`
	}
	require(json.Unmarshal(setup.Params, &request) == nil && request.CWD == work, "setup used another cwd")
	resuming := scenario == "resume" || scenario == "resume-native"
	require((resuming && request.Session == sid) || (!resuming && request.Session == ""), "setup selected wrong session")
	config := []map[string]any{{"id": "model", "category": "model", "type": "select",
		"options": []map[string]string{{"value": fakeACPModel, "name": "Hydrogen"}, {"value": "other-model", "name": "Other"}}}}
	if scenario == "discover" {
		require(request.Servers != nil && len(request.Servers) == 0, "model discovery configured MCP")
		config = append(config, map[string]any{"id": "thought_level", "category": "thought_level", "type": "select",
			"options": []map[string]string{{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}, {"value": "odd", "name": "Odd"}}})
		reply(setup, map[string]any{"sessionId": sid, "configOptions": config,
			"models": map[string]any{"availableModels": []map[string]string{{"modelId": fakeACPModel, "name": "Duplicate"}}}})
		return
	}
	var server acpMCPServer
	if imagine {
		require(request.Servers != nil && len(request.Servers) == 0, "image run granted workspace MCP access")
	} else {
		require(len(request.Servers) == 1, "wrong number of run-scoped MCP servers")
		server = request.Servers[0]
		require(server.Type == "http" && server.Name == "edzet" &&
			strings.HasPrefix(server.URL, "http://127.0.0.1:") && !strings.Contains(server.URL, fakeACPToken) &&
			slices.Equal(server.Headers, []acpHeader{{"Authorization", "Bearer " + fakeACPToken}}), "wrong ACP HTTP MCP handshake")
	}
	update := func(session, kind, text string) {
		send(acpMessage{Method: "session/update", Params: map[string]any{"sessionId": session, "update": map[string]any{
			"sessionUpdate": kind, "content": map[string]string{"type": "text", "text": text},
		}}})
	}
	if scenario == "resume" {
		update(sid, "agent_message_chunk", "replayed text")
		reply(setup, struct{}{})
	} else if scenario == "config-option" {
		reply(setup, map[string]any{"sessionId": sid, "configOptions": config})
	} else {
		reply(setup, map[string]string{"sessionId": sid})
	}
	switch scenario {
	case "new", "imagine-inline":
		model := read("session/set_model")
		require(string(model.Params) == `{"modelId":"`+fakeACPModel+`","sessionId":"new-session"}`, "wrong selected model")
		reply(model, struct{}{})
	case "bad-model":
		model := read("session/set_model")
		send(acpMessage{ID: model.ID, Error: &acpRPCError{Code: -32602, Message: "Unknown model ID: nonexistent-model\nBearer " + fakeACPToken}})
		return
	case "config-option":
		model := read("session/set_config_option")
		require(string(model.Params) == `{"configId":"model","sessionId":"new-session","value":"`+fakeACPModel+`"}`, "wrong model config option")
		reply(model, struct{}{})
	}
	prompt := read("session/prompt")
	if imagine {
		require(strings.Contains(string(prompt.Params), "generate_image") && strings.Contains(string(prompt.Params), "A blue lagoon"), "wrong ACP image prompt")
	} else {
		require(strings.HasSuffix(string(prompt.Params), `Write in Thaana.","type":"text"}],"sessionId":"`+sid+`"}`), "wrong ACP prompt")
	}
	update(sid, "agent_thought_chunk", "Writing plan")
	if scenario == "cancel" {
		notification := read("session/cancel")
		require(len(notification.ID) == 0 && string(notification.Params) == `{"sessionId":"new-session"}`, "wrong session cancellation")
		require(os.WriteFile(filepath.Join(work, "cancel-received"), nil, 0600) == nil, "could not record cancellation")
		reply(prompt, map[string]string{"stopReason": "cancelled"})
		return
	}
	ask := func(session string, tool map[string]any, want string) {
		t.Helper()
		id := json.RawMessage(`"permission"`)
		options := []map[string]string{{"kind": "allow_always", "optionId": "always"}, {"kind": "allow_once", "optionId": "yes"}, {"kind": "reject_once", "optionId": "no"}}
		send(acpMessage{ID: id, Method: "session/request_permission", Params: map[string]any{"sessionId": session, "toolCall": tool, "options": options}})
		got := read("")
		require(string(got.ID) == string(id) && string(got.Result) == want, "wrong permission response")
	}
	selectYes := `{"outcome":{"optionId":"yes","outcome":"selected"}}`
	if imagine {
		ask(sid, map[string]any{"toolCallId": "image-tool", "kind": "other", "title": "generate_image"}, selectYes)

		var img bytes.Buffer
		require(png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 1))) == nil, "could not encode fixture")
		imageBlock := map[string]string{"type": "image", "data": base64.StdEncoding.EncodeToString(img.Bytes()), "mimeType": "image/png"}
		imageUpdate := func(kind string, content any) {
			send(acpMessage{Method: "session/update", Params: map[string]any{"sessionId": sid, "update": map[string]any{
				"sessionUpdate": kind, "content": content,
			}}})
		}
		switch scenario {
		case "imagine-quota":
			update(sid, "agent_message_chunk", "Image generation quota exceeded")
		case "imagine-inline":
			imageUpdate("agent_message_chunk", imageBlock)
		case "imagine-tool-image":
			imageUpdate("tool_call_update", []any{map[string]any{"type": "content", "content": imageBlock}})
		case "imagine-invalid":
			outside := filepath.Join(t.TempDir(), "outside.png")
			bogus := filepath.Join(work, "text.png")
			require(os.WriteFile(outside, img.Bytes(), 0600) == nil, "could not write outside fixture")
			require(os.WriteFile(bogus, []byte("plain text"), 0600) == nil, "could not write invalid fixture")
			require(os.Symlink(outside, filepath.Join(work, "escape.png")) == nil, "could not create image symlink")
			imageBlock["mimeType"] = "image/webp"
			imageUpdate("agent_message_chunk", imageBlock)
			update(sid, "agent_message_chunk", outside+"\ntext.png\nescape.png")
		case "imagine-tool-path", "imagine-message-path":
			brain := filepath.Join(data, "brain", sid, scenario)
			require(os.MkdirAll(brain, 0700) == nil, "could not create session artifact directory")
			imagePath := filepath.Join(brain, "blue lagoon.png")
			require(os.WriteFile(imagePath, img.Bytes(), 0600) == nil, "could not write generated image")
			if scenario == "imagine-tool-path" {
				imageUpdate("tool_call_update", []any{map[string]any{"type": "content",
					"content": map[string]string{"type": "text", "text": imagePath}}})
			} else {
				update(sid, "agent_message_chunk", "![Lagoon](<"+imagePath[:len(imagePath)-4])
				update(sid, "agent_message_chunk", ".png>)")
			}
		}
		reply(prompt, map[string]string{"stopReason": "end_turn"})
		return
	}
	if strings.HasPrefix(scenario, "fail-") {
		switch scenario {
		case "fail-rpc":
			send(acpMessage{ID: prompt.ID, Error: &acpRPCError{Code: -32603, Message: "model unavailable\nfor Bearer " + fakeACPToken + " token=hunter2"}})
		case "fail-disconnect":
		default:
			reasons := map[string]string{"fail-refusal": "refusal", "fail-tokens": "max_tokens",
				"fail-turns": "max_turn_requests", "fail-cancelled": "cancelled", "fail-empty": "end_turn",
				"fail-partial-tokens": "max_tokens", "fail-partial-refusal": "refusal", "fail-quota": "end_turn"}
			switch scenario {
			case "fail-partial-tokens", "fail-partial-refusal":
				update(sid, "agent_message_chunk", "Partial ދިވެހި")
			case "fail-quota":
				update(sid, "agent_message_chunk", "\n⚠ Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 74h57m51s.\n")
			}
			reply(prompt, map[string]string{"stopReason": reasons[scenario]})
		}
		return
	}
	// Every permission request of this session is approved.
	ask(sid, map[string]any{"toolCallId": "shell", "kind": "execute"}, selectYes)
	ask(sid, map[string]any{"toolCallId": "write", "kind": "edit"}, selectYes)
	ask("another-session", map[string]any{"kind": "other"}, `{"outcome":{"outcome":"cancelled"}}`)
	send(acpMessage{ID: json.RawMessage("300"), Method: "fs/write_text_file", Params: struct{}{}})
	denied := read("")
	require(denied.Error != nil && denied.Error.Code == -32601, "undeclared ACP filesystem callback was accepted")

	// Narration before a tool call must not become part of the reply.
	update(sid, "agent_message_chunk", "Let me check the document. ")
	update(sid, "tool_call", "call_mcp_tool")
	mcpReq, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
	require(err == nil, "invalid MCP URI")
	mcpReq.Header.Set(server.Headers[0].Name, server.Headers[0].Value)
	mcpResp, err := (&http.Client{Timeout: 2 * time.Second}).Do(mcpReq)
	require(err == nil && mcpResp.StatusCode == http.StatusOK, "MCP rejected ACP configuration")
	mcpResp.Body.Close()
	update(sid, "tool_call_update", "Process step")
	update("other-session", "agent_message_chunk", "replayed text")
	_, _ = io.WriteString(os.Stderr, "Bearer "+fakeACPToken+"\n")
	update(sid, "agent_message_chunk", "ދިވެހި "+fakeACPToken[:32])
	update(sid, "agent_message_chunk", fakeACPToken[32:])
	reply(prompt, map[string]any{"stopReason": "end_turn", "usage": map[string]int{"totalTokens": 12}})
}

func TestAntigravityHTTPMCPCapability(t *testing.T) {
	parse := func(raw string) acpInitialization {
		var init acpInitialization
		if err := json.Unmarshal([]byte(raw), &init); err != nil {
			t.Fatal(err)
		}
		return init
	}
	cases := map[string]bool{
		// agy 1.5.22+ omits mcpCapabilities but accepts HTTP mcpServers.
		`{"agentCapabilities":{},"agentInfo":{"name":"Antigravity ACP Server"}}`:                                 true,
		`{"agentCapabilities":{"mcpCapabilities":{"http":true}}}`:                                                true,
		`{"agentCapabilities":{"mcpCapabilities":{"http":false}},"agentInfo":{"name":"Antigravity ACP Server"}}`: false,
		`{"agentCapabilities":{}}`:                                    false,
		`{"agentCapabilities":{},"agentInfo":{"name":"Other Agent"}}`: false,
	}
	for raw, want := range cases {
		if got := parse(raw).takesHTTPMCP(); got != want {
			t.Errorf("%s: takesHTTPMCP = %v, want %v", raw, got, want)
		}
	}
}
