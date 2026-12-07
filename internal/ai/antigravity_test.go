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
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"edzet/internal/vault"
)

const fakeACPModel = "gemini-4-hydrogen-low"
const fakeACPToken = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

func fakeACPBinary(t *testing.T, name, scenario string) string {
	t.Helper()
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

func TestAntigravityACP(t *testing.T) {
	for _, tc := range []struct{ scenario, name, session, model string }{
		{"new", "agy", "", fakeACPModel},
		{"resume", "agy", "existing-session", "Default"},
		{"resume-native", "agy", "existing-session", "Default"},
		{"native-login", "agy", "", "Default"},
		{"config-option", "antigravity-acp", "", fakeACPModel},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			path := fakeACPBinary(t, tc.name, tc.scenario)
			t.Setenv("PATH", filepath.Dir(path))
			dir := t.TempDir()
			var events []Event
			var selected Access
			runner := NewRunner(dir, func(_ context.Context, readOnly bool, _ []AttachedFile, emit func(Event)) (Access, func()) {
				if !readOnly {
					t.Error("run did not preserve the read-only grant")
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
				selected = Access{mcp.URL + "/mcp", fakeACPToken}
				return selected, mcp.Close
			}, func(event Event) { events = append(events, event) }, nil)
			defer runner.Close()
			id, err := runner.Start(Request{Harness: "antigravity", SessionID: tc.session, Model: tc.model, Prompt: "Write in Thaana.", ReadOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			runner.mu.Lock()
			done := runner.runs[id].done
			runner.mu.Unlock()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Fatal("ACP run did not finish")
			}
			run, err := runner.Get(id)
			if err != nil || run.Status != "done" || run.Text != "ދިވެހި [redacted]" {
				t.Fatalf("unexpected result status %s, usable response %t, error %v", run.Status, run.Text == "ދިވެހި [redacted]", err)
			}
			wantSession := tc.session
			if wantSession == "" {
				wantSession = "new-session"
			}
			if run.SessionID != wantSession {
				t.Fatal("wrong ACP session ID")
			}
			var mcpStatuses []string
			var thinking bool
			for _, event := range events {
				data, _ := json.Marshal(event)
				if strings.Contains(string(data), fakeACPToken[:32]) || strings.Contains(string(data), "replayed text") ||
					strings.Contains(string(data), "Process step") || strings.Contains(string(data), "call_mcp_tool") {
					t.Fatal("token fragment, old transcript or duplicate ACP activity emitted")
				}
				if event.Kind == "thinking" && event.Text == "Writing plan" {
					thinking = true
				}
				if event.Kind == "mcp" {
					if event.CallID != "server-call" || event.ToolName != "edzet_get_document" {
						t.Fatal("ACP activity did not use the authoritative run-scoped server events")
					}
					mcpStatuses = append(mcpStatuses, event.Status)
				}
			}
			if !thinking || !slices.Equal(mcpStatuses, []string{"Running", "Done"}) {
				t.Fatal("missing thinking or duplicate MCP activity")
			}
			settings, err := os.ReadFile(filepath.Join(dir, "antigravity-acp", "profile", "data", "settings.json"))
			if err != nil || strings.Contains(string(settings), fakeACPToken) || strings.Contains(string(settings), selected.URL) {
				t.Fatal("ACP MCP credentials were persisted to settings")
			}
		})
	}
}

// agy 1.5 identifies MCP calls by name alone, without ACP metadata.
func TestAntigravityPermissionByName(t *testing.T) {
	options := `"options":[{"optionId":"yes","kind":"allow_once"},{"optionId":"no","kind":"reject_once"}]`
	named := func(name string) acpToolCall { return acpToolCall{ID: "call", Kind: "other", Name: name} }
	meta := func(server, tool string) acpToolCall {
		return acpToolCall{ID: "call", Kind: "other", Meta: acpToolIdentity{Server: server, Name: tool}}
	}
	search := named("mcp_edzet_edzet_search_tools")
	kind := func(tool acpToolCall, kind string) acpToolCall { tool.Kind = kind; return tool }
	conflictingMeta := search
	conflictingMeta.Meta = acpToolIdentity{Server: "elsewhere", Name: "edzet_search_tools"}
	for _, tc := range []struct {
		label                string
		announced, requested acpToolCall
		want                 string
	}{
		{"search", search, search, "yes"},
		{"dispatch", named("mcp_edzet_edzet_call_tool"), named("mcp_edzet_edzet_call_tool"), "yes"},
		{"other server", named("mcp_other_edzet_x"), named("mcp_other_edzet_x"), "no"},
		{"shell name", named("mcp_edzet_run_command"), named("mcp_edzet_run_command"), "no"},
		{"bare name", named("edzet_search_tools"), named("edzet_search_tools"), "no"},
		{"built-in", named("run_command"), named("run_command"), "no"},
		{"execute kind", kind(search, "execute"), kind(search, "execute"), "no"},
		{"edit kind", search, kind(search, "edit"), "no"},
		{"renamed", search, named("mcp_edzet_edzet_delete_document"), "no"},
		{"renamed to built-in", search, named("run_command"), "no"},
		{"conflicting metadata", search, conflictingMeta, "no"},
		{"metadata wins over name", conflictingMeta, conflictingMeta, "no"},
		{"metadata then name", meta("edzet", "edzet_search_tools"), search, "yes"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			client := &acpClient{session: "s", prompting: true, stream: newStream("antigravity", fakeACPToken, nil),
				tools: map[string]acpToolIdentity{}}
			client.observeTool(tc.announced, true)
			raw, err := json.Marshal(tc.requested)
			if err != nil {
				t.Fatal(err)
			}
			got := client.permission(json.RawMessage(`{"sessionId":"s",` + options + `,"toolCall":` + string(raw) + `}`))
			if got["optionId"] != tc.want {
				t.Fatalf("outcome %v, want %s", got, tc.want)
			}
			if (client.denied == "") != (tc.want == "yes") {
				t.Fatalf("denied tool = %q", client.denied)
			}
		})
	}
}

func TestAntigravityFailureMessages(t *testing.T) {
	for scenario, want := range map[string]string{
		"fail-rpc":             "Antigravity reported error -32603: model unavailable for Bearer [redacted] token=[redacted]",
		"fail-disconnect":      "Antigravity disconnected before finishing its reply",
		"fail-denied":          "Antigravity stopped without replying after Edzet denied the tool mcp_other_edzet_x",
		"fail-refusal":         "Antigravity refused this request",
		"fail-tokens":          "Antigravity reached its token limit before replying",
		"fail-turns":           "Antigravity reached its turn limit before replying",
		"fail-cancelled":       "Antigravity cancelled the turn before replying",
		"fail-empty":           "Antigravity finished with an empty reply",
		"fail-partial-tokens":  "Antigravity reached its token limit, so the reply is incomplete",
		"fail-partial-refusal": "Antigravity refused this request",
		"fail-quota": "Antigravity: ⚠ Third-party quota reached. Please switch to Gemini models or upgrade your subscription " +
			"to increase your limits. Resets in 74h57m51s.",
		"bad-model":      "Antigravity could not select this model: Unknown model ID: nonexistent-model Bearer [redacted]",
		"fail-name-only": "",
	} {
		t.Run(scenario, func(t *testing.T) {
			path := fakeACPBinary(t, "agy", scenario)
			t.Setenv("PATH", filepath.Dir(path))
			var events []Event
			runner := NewRunner(t.TempDir(), func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
				return Access{"http://127.0.0.1:1/mcp", fakeACPToken}, func() {}
			}, func(event Event) { events = append(events, event) }, nil)
			defer runner.Close()
			request := Request{Harness: "antigravity", Prompt: "Write in Thaana.", ReadOnly: true}
			if scenario == "bad-model" {
				request.Model = fakeACPModel
			}
			id, err := runner.Start(request)
			if err != nil {
				t.Fatal(err)
			}
			runner.mu.Lock()
			done := runner.runs[id].done
			runner.mu.Unlock()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Fatal("ACP run did not finish")
			}
			run, err := runner.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			last := run.Events[len(run.Events)-1]
			if want == "" {
				if run.Status != "done" || run.Text != "ދިވެހި" {
					t.Fatalf("name-only turn: %s %q", run.Status, last.Text)
				}
			} else if run.Status != "failed" || last.Text != want {
				t.Fatalf("%s: %q, want %q", run.Status, last.Text, want)
			}
			// Tool activity comes only from the run-scoped MCP server.
			for _, event := range events {
				if event.Kind == "mcp" {
					t.Fatal("ACP tool update was shown as activity")
				}
			}
		})
	}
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
	dir := t.TempDir()
	started := make(chan struct{}, 1)
	runner := NewRunner(dir, func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		return Access{"http://127.0.0.1:1/mcp", fakeACPToken}, func() {}
	}, func(e Event) {
		if e.Kind == "thinking" {
			started <- struct{}{}
		}
	}, nil)
	defer runner.Close()
	id, err := runner.Start(Request{Harness: "antigravity", Prompt: "Write in Thaana."})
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
	if _, err := os.Stat(filepath.Join(dir, "antigravity-acp", "workspace", "cancel-received")); err != nil {
		t.Fatal("ACP subprocess did not receive the cancellation notification")
	}
}

func TestAntigravityModelDiscovery(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		want     []Model
	}{
		// Models without effort variants take the session's thought_level.
		{"discover", []Model{{Label: "Default"}, {ID: fakeACPModel, Label: "Hydrogen"},
			{ID: "other-model", Label: "Other", Efforts: []string{"low", "high"}}}},
		{"discover-signed-out", []Model{{Label: "Default"}}},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			path := fakeACPBinary(t, "agy", tc.scenario)
			t.Setenv("PATH", filepath.Dir(path))
			runner := NewRunner(t.TempDir(), nil, nil, nil)
			defer runner.Close()
			if got := runner.ListModels(context.Background(), "antigravity"); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("model catalog = %+v, want %+v", got, tc.want)
			}
		})
	}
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
	for _, scenario := range []string{"imagine-inline", "imagine-tool-image", "imagine-tool-path", "imagine-message-path", "imagine-invalid", "imagine-quota"} {
		t.Run(scenario, func(t *testing.T) {
			binary := "agy"
			if scenario == "imagine-tool-image" {
				binary = "antigravity-acp"
			}
			path := fakeACPBinary(t, binary, scenario)
			t.Setenv("PATH", filepath.Dir(path))
			disk, err := vault.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer disk.Close()
			runner := NewRunner(t.TempDir(), nil, nil, nil)
			defer runner.Close()
			var model string
			if scenario == "imagine-inline" {
				model = fakeACPModel
			}
			id, err := runner.Start(Request{Harness: "antigravity", Model: model, Prompt: "A blue lagoon",
				SaveImage: func(_ context.Context, filename, encoded string) (string, error) {
					if scenario == "imagine-invalid" {
						t.Error("attempted to import invalid or out-of-session data")
					}
					return disk.ImportMediaBytes(filename, encoded)
				}})
			if err != nil {
				t.Fatal(err)
			}
			runner.mu.Lock()
			done := runner.runs[id].done
			runner.mu.Unlock()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Fatal("ACP image run did not finish")
			}
			run, err := runner.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "imagine-invalid":
				last := run.Events[len(run.Events)-1]
				if run.Status != "failed" || run.Text != "" || !strings.Contains(last.Text, "no supported image") {
					t.Fatal("invalid ACP output did not reach raster validation")
				}
				return
			case "imagine-quota":
				last := run.Events[len(run.Events)-1]
				if run.Status != "failed" || run.Text != "" || last.Text != "Antigravity's image generation quota is exhausted." {
					t.Fatal("image quota failure was not surfaced safely")
				}
				return
			}
			asset := regexp.MustCompile(`^!\[A blue lagoon\]\((assets/ai-a-blue-lagoon-[a-f0-9]{8}-[a-f0-9]{3}\.png)\)$`).FindStringSubmatch(run.Text)
			if run.Status != "done" || len(asset) != 2 {
				t.Fatalf("unexpected ACP image result: %s (%s)", run.Status, run.Events[len(run.Events)-1].Text)
			}
			file, media, err := disk.OpenMedia(asset[1])
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			result, err := png.Decode(file)
			if err != nil || result.Bounds() != image.Rect(0, 0, 2, 1) || media.Kind != "image" {
				t.Fatal("vault asset did not decode to the generated PNG")
			}
		})
	}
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
	if imagine {
		require(len(args) == 13 && slices.Equal(args[11:], []string{"--agent", acpImageAgent}), "wrong ACP agent selection")
		args = args[:11]
	}
	require(len(args) == 11 && args[0] == "--gemini-dir" && args[2] == "--app-data-dir" && args[3] == "data",
		"invalid ACP flag count or profile")
	require(slices.Equal(args[4:], []string{"--process-per-session", "--sandbox", "--include-default-customizations=false", "--log-file", os.DevNull, "--cli_log_file", os.DevNull}), "wrong ACP isolation flags")
	require(!strings.Contains(strings.Join(os.Args, " "), fakeACPToken) && !strings.Contains(strings.Join(os.Environ(), " "), fakeACPToken), "MCP bearer exposed outside ACP stdin")
	work, err := os.Getwd()
	require(err == nil, "missing isolated cwd")
	profile := filepath.Dir(work)
	if imagine {
		require(strings.HasPrefix(filepath.Base(work), ".imagine-") && filepath.Base(profile) == "workspace", "image run has no isolated workspace")
		definition, err := os.ReadFile(filepath.Join(work, ".agents", "agents", acpImageAgent+".md"))
		require(err == nil && strings.Contains(string(definition), "tools: [generate_image]"), "image agent has no tool allowlist")
		profile = filepath.Dir(profile)
	} else {
		require(filepath.Base(work) == "workspace", "working directory is outside the Edzet profile")
	}
	data := filepath.Join(profile, "profile", "data")
	require(args[1] == filepath.Dir(data), "wrong Edzet profile")
	schemaDir := filepath.Join(data, "mcp", "edzet")
	schema := filepath.Join(schemaDir, "edzet_get_document.json")
	require(os.MkdirAll(schemaDir, 0700) == nil && os.WriteFile(schema, []byte("{}"), 0600) == nil, "could not create fake schema")
	require(os.Symlink(filepath.Join(data, "settings.json"), filepath.Join(schemaDir, "escape")) == nil, "could not create fake schema symlink")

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
	require(json.Unmarshal(setup.Params, &request) == nil && request.CWD == work, "setup requires isolated cwd")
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
		require(string(prompt.Params) == `{"prompt":[{"text":"Write in Thaana.","type":"text"}],"sessionId":"`+sid+`"}`, "wrong ACP prompt")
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
	selectNo := `{"outcome":{"optionId":"no","outcome":"selected"}}`
	if imagine {
		imageTool := map[string]any{"toolCallId": "image-tool", "kind": "other", "title": "generate_image",
			"rawInput": map[string]string{"Prompt": "A blue lagoon", "ImageName": "lagoon"}}
		ask(sid, imageTool, selectYes)
		imageTool["title"] = "Generating lagoon"
		imageTool["name"] = "generate_image"
		imageTool["rawInput"] = map[string]string{"Prompt": "A blue lagoon", "ImageName": "lagoon", "AspectRatio": "1:1"}
		ask(sid, imageTool, selectYes)
		imageTool["kind"] = "execute"
		ask(sid, imageTool, selectNo)
		imageTool["kind"] = "edit"
		ask(sid, imageTool, selectNo)
		imageTool["kind"] = "other"
		imageTool["rawInput"] = map[string]any{"ImagePaths": []string{"/elsewhere/source.png"}}
		ask(sid, imageTool, selectNo)
		imageTool["rawInput"] = map[string]any{"ImageName": "../escape.png"}
		ask(sid, imageTool, selectNo)
		ask(sid, map[string]any{"toolCallId": "other", "kind": "other", "title": "invoke_subagent"}, selectNo)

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
			outside := filepath.Join(profile, "outside.png")
			bogus := filepath.Join(work, "text.png")
			require(os.WriteFile(outside, img.Bytes(), 0600) == nil, "could not write outside fixture")
			require(os.WriteFile(bogus, []byte("plain text"), 0600) == nil, "could not write invalid fixture")
			require(os.Symlink(outside, filepath.Join(work, "escape.png")) == nil, "could not create image symlink")
			imageBlock["mimeType"] = "image/webp"
			imageUpdate("agent_message_chunk", imageBlock)
			update(sid, "agent_message_chunk", outside+"\ntext.png\nescape.png")
		case "imagine-tool-path", "imagine-message-path":
			brain := filepath.Join(data, "brain", sid)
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
		nameOnly := func(callID, name, want string) {
			tool := map[string]any{"toolCallId": callID, "kind": "other", "name": name, "title": "Run " + name}
			tool["sessionUpdate"] = "tool_call"
			send(acpMessage{Method: "session/update", Params: map[string]any{"sessionId": sid, "update": tool}})
			ask(sid, tool, want)
		}
		switch scenario {
		case "fail-rpc":
			send(acpMessage{ID: prompt.ID, Error: &acpRPCError{Code: -32603, Message: "model unavailable\nfor Bearer " + fakeACPToken + " token=hunter2"}})
		case "fail-disconnect":
		case "fail-denied":
			nameOnly("other", "mcp_other_edzet_x", selectNo)
			reply(prompt, map[string]string{"stopReason": "end_turn"})
		case "fail-name-only":
			nameOnly("search", "mcp_edzet_edzet_search_tools", selectYes)
			nameOnly("shell", "mcp_edzet_run_command", selectNo)
			update(sid, "agent_message_chunk", "ދިވެހި")
			reply(prompt, map[string]string{"stopReason": "end_turn"})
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
	identity := map[string]string{"mcpServerName": "edzet", "mcpToolName": "edzet_get_document"}
	announce := func(callID string) {
		send(acpMessage{Method: "session/update", Params: map[string]any{"sessionId": sid, "update": map[string]any{
			"sessionUpdate": "tool_call", "toolCallId": callID, "kind": "other", "_meta": identity, "title": "call_mcp_tool",
		}}})
	}
	announce("allowed")
	ask(sid, map[string]any{"toolCallId": "allowed", "kind": "other", "_meta": identity}, selectYes)
	announce("shell")
	ask(sid, map[string]any{"toolCallId": "shell", "kind": "execute", "_meta": identity}, selectNo)
	announce("write")
	ask(sid, map[string]any{"toolCallId": "write", "kind": "edit", "_meta": identity}, selectNo)
	ask(sid, map[string]any{"kind": "other", "title": "edzet_get_document"}, selectNo)
	ask(sid, map[string]any{"toolCallId": "unannounced", "kind": "other", "_meta": identity}, selectNo)
	announce("conflict")
	ask(sid, map[string]any{"toolCallId": "conflict", "kind": "other",
		"_meta": map[string]string{"mcpServerName": "elsewhere", "mcpToolName": "edzet_get_document"}}, selectNo)
	ask("another-session", map[string]any{"kind": "other", "_meta": identity}, `{"outcome":{"outcome":"cancelled"}}`)
	ask(sid, map[string]any{"kind": "read", "locations": []map[string]string{{"path": schema}}}, selectYes)
	ask(sid, map[string]any{"kind": "read", "locations": []map[string]string{{"path": filepath.Join(schemaDir, "escape")}}}, selectNo)
	send(acpMessage{ID: json.RawMessage("300"), Method: "fs/write_text_file", Params: struct{}{}})
	denied := read("")
	require(denied.Error != nil && denied.Error.Code == -32601, "arbitrary ACP filesystem callback was accepted")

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
