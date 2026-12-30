package ai

import (
	"context"
	"encoding/json"
	"time"

	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"edzet/internal/model"
	"edzet/internal/skills"
)

func TestHarnessFullAccess(t *testing.T) {
	t.Parallel()
	access := Access{URL: "http://127.0.0.1:12345/mcp", Token: NewToken()}
	args := strings.Join(codexServerArgs(access), " ")
	for _, want := range []string{"app-server --listen stdio://",
		`mcp_servers.edzet={url="http://127.0.0.1:12345/mcp",bearer_token_env_var="EDZET_MCP_TOKEN",default_tools_approval_mode="approve",tool_timeout_sec=600}`,
		`sandbox_mode="danger-full-access"`, `approval_policy="never"`} {
		if !strings.Contains(args, want) {
			t.Errorf("Codex argument missing %q", want)
		}
	}
	for _, args := range [][]string{codexServerArgs(access), codexImageCommand(nil)} {
		if joined := strings.Join(args, " "); strings.Contains(joined, "--disable") || strings.Contains(joined, "read-only") || strings.Contains(joined, "--ignore") {
			t.Fatalf("Codex is restricted: %s", joined)
		}
	}
	if strings.Contains(args, access.Token) || strings.Contains(args, "--model") {
		t.Fatal("Codex args exposed token or overrode Default")
	}
	dir := t.TempDir()
	claudeArgs, err := claudeCommand(dir, access, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(claudeArgs, " ")
	for _, want := range []string{"--mcp-config", "--dangerously-skip-permissions"} {
		if !strings.Contains(joined, want) {
			t.Errorf("Claude argument missing %q", want)
		}
	}
	for _, restriction := range []string{"--strict-mcp-config", "--tools", "--allowedTools", "--restricted", "--setting-sources", "--disable-slash-commands"} {
		if strings.Contains(joined, restriction) {
			t.Errorf("Claude is restricted by %q", restriction)
		}
	}
	if strings.Contains(joined, access.Token) {
		t.Fatal("token exposed in args")
	}
	path := filepath.Join(dir, "mcp.json")
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("unsafe MCP config permissions: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	server := config.MCPServers["edzet"]
	if len(config.MCPServers) != 1 || server.URL != access.URL || server.Headers["Authorization"] != "Bearer "+access.Token {
		t.Fatal("wrong local server configuration")
	}
}

func TestPromptContextAndNestedRedaction(t *testing.T) {
	t.Parallel()
	token := NewToken()
	redact := TextRedactor(token)
	args := RedactArguments(json.RawMessage(`{"nested":[{"private_key":"secret1","api-key":"secret2","text":"Bearer secret3","body":"`+token+`"}],"kept":"ދިވެހި"}`), redact)
	for _, value := range []string{"secret1", "secret2", "secret3", token} {
		if strings.Contains(args, value) {
			t.Fatal("nested secret leaked")
		}
	}
	if !json.Valid([]byte(args)) || !strings.Contains(args, "ދިވެހި") {
		t.Fatal("safe argument content removed")
	}
	for _, prompt := range []string{ChatPrompt(WritingContext{}, Scope{}, "chat"), InlinePrompt(WritingContext{}, "rewrite", "Dhivehi", "", "draft")} {
		for _, legacy := range []string{"Active style", "Glossary", "References", "ContentType", "glossary", "custom content type"} {
			if strings.Contains(prompt, legacy) {
				t.Errorf("prompt mentions retired %q", legacy)
			}
		}
	}
}

func TestRunnerSerializesAndCancelsProviderSession(t *testing.T) {
	t.Setenv("PATH", fakeCodexDir(t, "hold")+":/usr/bin:/bin")
	events := make(chan Event, 16)
	granted := make(chan bool, 2)
	runner := NewRunner(t.TempDir(), func(context.Context, bool, []AttachedFile, func(Event)) (Access, func()) {
		granted <- true
		return Access{URL: "http://127.0.0.1:1/mcp", Token: NewToken()}, func() {}
	}, func(event Event) { events <- event }, nil)
	defer runner.Close()
	first, err := runner.Start(Request{Harness: "codex", Prompt: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent := func(run, kind, status string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case event := <-events:
				if event.RunID == run && event.Kind == kind && event.Status == status {
					return
				}
			case <-deadline:
				t.Fatalf("missing %s/%s event", kind, status)
			}
		}
	}
	waitEvent(first, "session", "")
	<-granted
	second, err := runner.Start(Request{Harness: "codex", SessionID: "fixture-session", Prompt: "second"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-granted:
		t.Fatal("second process started before its provider session was released")
	case <-time.After(50 * time.Millisecond):
	}
	if err := runner.Cancel(first); err != nil {
		t.Fatal(err)
	}
	waitEvent(first, "status", "cancelled")
	waitEvent(second, "status", "done")
	cancelled, err := runner.Get(first)
	if err != nil || cancelled.Text != "" {
		// Pre-tool narration must never become a reviewable reply.
		t.Fatalf("cancelled run kept narration as its reply: %q", cancelled.Text)
	}
	state, err := runner.Get(second)
	if err != nil || state.Text != "second response" || state.SessionID != "fixture-session" {
		t.Fatalf("failed to reconcile second run: %v", err)
	}
}

func TestMinimalSystemPromptsAndToggleableSkills(t *testing.T) {
	t.Parallel()
	scope := Scope{ProjectID: "project-1", DocumentID: "doc-1"}

	// Keep the base budget independent of the shared browser instructions.
	browserBytes := len(browserGuidance(BrowserUnavailable))
	bare := ChatPrompt(WritingContext{}, scope, "Hello")
	if len(bare)-browserBytes > 450 {
		t.Fatalf("bare chat prompt is too verbose (%d bytes):\n%s", len(bare), bare)
	}
	for _, want := range []string{"edzet_search_tools", "edzet_call_tool", "project=project-1", "document=doc-1"} {
		if !strings.Contains(bare, want) {
			t.Errorf("bare chat prompt missing %q", want)
		}
	}
	for _, removed := range []string{"api.ai.registerTool", "edzet_create_plugin", "Available skills", "main.official"} {
		if strings.Contains(bare, removed) {
			t.Errorf("bare chat prompt still contains removed prose %q", removed)
		}
	}
	sheet := ChatPrompt(WritingContext{Kind: model.DocumentSpreadsheet}, scope, "Hello")
	if !strings.Contains(sheet, "edzet_read_range") || strings.Contains(bare, "edzet_read_range") || len(sheet)-browserBytes > 600 {
		t.Fatalf("spreadsheet chat prompt:\n%s", sheet)
	}
	inlineBare := InlinePrompt(WritingContext{}, "rewrite", "", "", "Body")
	if len(inlineBare)-browserBytes > 250 {
		t.Fatalf("bare inline prompt is too verbose (%d bytes):\n%s", len(inlineBare), inlineBare)
	}
	designBare := HTMLDesignPrompt(WritingContext{}, model.DocumentNote, "Note", "Clean book layout")
	if len(designBare)-browserBytes > 250 {
		t.Fatalf("bare HTML design prompt is too verbose (%d bytes):\n%s", len(designBare), designBare)
	}

	// 2. Disabling a default skill removes it from the system prompt immediately.
	dir := t.TempDir()
	sm := skills.NewManager(dir, nil, nil)
	summaries := func() []SkillSummary {
		list, err := sm.EnabledSkills()
		if err != nil {
			t.Fatal(err)
		}
		out := make([]SkillSummary, len(list))
		for i, s := range list {
			out[i] = SkillSummary{Name: s.Name, Description: s.Description}
		}
		return out
	}

	withDefaults := ChatPrompt(WritingContext{Skills: summaries()}, scope, "Hello")
	if !strings.Contains(withDefaults, "edzet_read_skill") {
		t.Fatal("chat prompt missing edzet_read_skill instruction")
	}
	for _, name := range []string{"writing-assistant", "dhivehi-thaana", "document-designer", "plugin-builder", "workspace-organizer"} {
		if !strings.Contains(withDefaults, "- "+name+": ") {
			t.Errorf("default enabled skill %q missing from prompt", name)
		}
	}

	if _, err := sm.Toggle("plugin-builder", false); err != nil {
		t.Fatal(err)
	}
	afterDisable := ChatPrompt(WritingContext{Skills: summaries()}, scope, "Hello")
	if strings.Contains(afterDisable, "plugin-builder") {
		t.Fatalf("disabled skill still present in prompt:\n%s", afterDisable)
	}
	if !strings.Contains(afterDisable, "writing-assistant") {
		t.Fatal("other enabled skills disappeared after disabling one")
	}

	// 3. Adding custom SKILL.md and skills.md makes them appear in Level-1 discovery and readable via Get.
	if _, err := sm.Create(skills.CreateInput{
		Name:        "newsroom-style",
		Description: "AP-style news briefs",
		Body:        "# Newsroom\nLead with who/what/when/where.",
	}); err != nil {
		t.Fatal(err)
	}
	aliasDir := filepath.Join(dir, "skills", "poetry-craft")
	if err := os.MkdirAll(aliasDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aliasDir, "skills.md"),
		[]byte("---\nname: poetry-craft\ndescription: Dhivehi raivaru and lhen meter\n---\n\n# Poetry\nCount syllables.\n"), 0644); err != nil {
		t.Fatal(err)
	}

	afterCustom := ChatPrompt(WritingContext{Skills: summaries()}, scope, "Hello")
	for _, want := range []string{"- newsroom-style: AP-style news briefs", "- poetry-craft: Dhivehi raivaru and lhen meter"} {
		if !strings.Contains(afterCustom, want) {
			t.Errorf("custom skill %q missing from prompt:\n%s", want, afterCustom)
		}
	}
	if detail, err := sm.Get("poetry-craft"); err != nil || !strings.Contains(detail.Body, "Count syllables.") {
		t.Fatalf("skills.md custom skill not readable: %+v, %v", detail, err)
	}
}

func TestTranslationPromptCarriesTheChosenRegister(t *testing.T) {
	t.Parallel()
	plain := InlinePrompt(WritingContext{}, "translate", "English", "", "ރަށް")
	if strings.Contains(plain, "Style:") || !strings.HasSuffix(plain, "Source text:\nރަށް") {
		t.Fatalf("plain translation prompt changed:\n%s", plain)
	}
	styled := InlinePrompt(WritingContext{}, "translate", "English", "Use a formal, ceremonial tone.", "ރަށް")
	style := strings.Index(styled, "Style: Use a formal, ceremonial tone.\n")
	if style < 0 || style > strings.Index(styled, "Source text:") {
		t.Fatalf("register must precede the source text:\n%s", styled)
	}
}

func TestChatPromptIncludesBrowserWorkspaceContext(t *testing.T) {
	t.Parallel()
	scope := Scope{ProjectID: "project-1", DocumentID: "browser-1"}
	bare := ChatPrompt(WritingContext{Kind: model.DocumentBrowser}, scope, "Summarize")
	if !strings.Contains(bare, "browser research workspace") || !strings.Contains(bare, "edzet_get_document") {
		t.Fatalf("bare browser prompt unexpected:\n%s", bare)
	}

	rich := ChatPrompt(WritingContext{
		Kind: model.DocumentBrowser,
		Open: &OpenItem{
			ID:    "browser-1",
			Title: "Energy Storage Research",
			Browser: &OpenBrowser{
				ActiveNode: "n2",
				Pages: []OpenBrowserPage{
					{ID: "n1", Title: "Wikipedia: Energy Storage", URL: "https://en.wikipedia.org/wiki/Energy_storage"},
					{ID: "n2", Title: "Grid-Scale Batteries", URL: "https://en.wikipedia.org/wiki/Battery_storage_power_station", Active: true},
				},
				Annotations: []OpenBrowserAnnotation{
					{
						ID:     "c1",
						NodeID: "n2",
						Quote:  "Grid-scale battery installations doubled globally in 2025.",
						Body:   "Use this stat in the intro paragraph.",
					},
					{
						ID:           "c2",
						NodeID:       "n1",
						ElementLabel: "Capacity Chart",
						Body:         "Compare against hydro.",
						Unanchored:   true,
					},
					{
						ID:        "c3",
						NodeID:    "n2",
						PageLevel: true,
						Body:      "Key overview source.",
					},
				},
			},
		},
	}, scope, "Draft an intro paragraph using my annotations.")

	for _, want := range []string{
		`Open browser workspace: id=browser-1 title="Energy Storage Research" (2 pages, 3 annotations)`,
		"Trail pages:",
		"- [n1] Wikipedia: Energy Storage (https://en.wikipedia.org/wiki/Energy_storage)",
		"- [n2] Grid-Scale Batteries (https://en.wikipedia.org/wiki/Battery_storage_power_station) (active)",
		"Annotations:",
		`[c1 on n2] "Grid-scale battery installations doubled globally in 2025." — Use this stat in the intro paragraph.`,
		`[c2 on n1] [unanchored] [Element: Capacity Chart] — Compare against hydro.`,
		`[c3 on n2] [Page note] — Key overview source.`,
	} {
		if !strings.Contains(rich, want) {
			t.Errorf("browser prompt missing %q:\n%s", want, rich)
		}
	}
}

func TestRunnerResumesProjectChatAcrossFiles(t *testing.T) {
	t.Setenv("PATH", fakeCodexDir(t, "hold")+":/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var grants []GrantOptions
	runner := NewRunner(t.TempDir(), func(ctx context.Context, _ bool, _ []AttachedFile, _ func(Event)) (Access, func()) {
		options, _ := GrantOptionsFromContext(ctx)
		grants = append(grants, options)
		return Access{URL: "http://127.0.0.1:1/mcp", Token: NewToken()}, func() {}
	}, nil, nil)
	defer runner.Close()
	turn := func(req Request, allowed bool) string {
		t.Helper()
		before := len(grants)
		run, err := runner.RunSync(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if !allowed {
			if run.Status != "failed" || len(grants) != before || !strings.Contains(run.Events[len(run.Events)-1].Text, "chat") {
				t.Fatalf("unrelated session was not rejected before grant: %s", run.Status)
			}
			return ""
		}
		if run.Status != "done" || run.SessionID != "fixture-session" || run.Scope != req.Scope || len(grants) != before+1 {
			t.Fatalf("turn in %q: %s (%s)", req.Scope.DocumentID, run.Status, run.Events[len(run.Events)-1].Text)
		}
		if grant := grants[before]; grant.ThreadID != req.ThreadID || grant.ProjectID != req.Scope.ProjectID || grant.DocumentID != req.Scope.DocumentID {
			t.Fatal("turn received stale document context")
		}
		return run.SessionID
	}
	req := Request{Harness: "codex", Prompt: "continue", ThreadID: "poetry", Scope: Scope{ProjectID: "p"}}
	req.SessionID = turn(req, true)
	for _, document := range []string{"browser", "collection", ""} {
		req.Scope.DocumentID = document
		turn(req, true)
	}
	other := req
	other.Scope.ProjectID = "other"
	turn(other, false)
	other = req
	other.ThreadID = "different"
	turn(other, false)
	other.ThreadID = ""
	turn(other, false)
	turn(req, true)
}

func TestStreamBufCompactSplitBearerAndInlineSecret(t *testing.T) {
	t.Parallel()
	redactor := TextRedactor("tok-secret-123")

	// Split Bearer token across a compaction boundary (no newline yet).
	var b streamBuf
	prefix := strings.Repeat("a ", 1200)
	b.appendDelta(prefix+"Authorization: Bearer eyJhbGciOi", 512, redactor)
	b.appendDelta("JIUzI1NiJ9.payload.signature\n", 512, redactor)
	out := b.snapshot(redactor(string(b.tail)))
	if strings.Contains(out, "JIUzI1NiJ9") || strings.Contains(out, "eyJhbGciOi") {
		t.Fatalf("split Bearer token leaked after compaction: %q", out[max(0, len(out)-200):])
	}

	// Split inline secret across a compaction boundary (unclosed quote).
	var b2 streamBuf
	b2.appendDelta(prefix+`api_key="sk-abc`, 512, redactor)
	b2.appendDelta(`def123456789"`, 512, redactor)
	out2 := b2.snapshot(redactor(string(b2.tail)))
	if strings.Contains(out2, "def123456789") || strings.Contains(out2, "sk-abc") {
		t.Fatalf("split inline secret leaked after compaction: %q", out2[max(0, len(out2)-200):])
	}
}

type blockingEmitDriver struct {
	id string
}

func (d blockingEmitDriver) ID() string                     { return d.id }
func (d blockingEmitDriver) Label() string                  { return d.id }
func (d blockingEmitDriver) Available(context.Context) bool { return true }
func (d blockingEmitDriver) ListModels(context.Context) ([]Model, error) {
	return nil, nil
}
func (d blockingEmitDriver) Run(ctx context.Context, req Request, emit func(Event)) error {
	emit(Event{Kind: "status", Status: "running"})
	emit(Event{Kind: "response", Text: req.Prompt})
	if req.Prompt == "block-publish" {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func TestRunnerConcurrentEmitDoesNotSerializeAcrossRuns(t *testing.T) {
	t.Parallel()
	publishBlocked := make(chan struct{})
	releasePublish := make(chan struct{})
	var blockOnce sync.Once
	runBDone := make(chan struct{})
	var runBID string
	var idMu sync.Mutex

	runner := NewRunner(t.TempDir(), nil, func(event Event) {
		if event.Kind == "response" && event.Text == "block-publish" {
			blockOnce.Do(func() {
				close(publishBlocked)
				<-releasePublish
			})
		}
		idMu.Lock()
		bID := runBID
		idMu.Unlock()
		if bID != "" && event.RunID == bID && event.Kind == "status" && event.Status == "done" {
			close(runBDone)
		}
	}, nil)
	defer func() {
		select {
		case <-releasePublish:
		default:
			close(releasePublish)
		}
		runner.Close()
	}()
	runner.RegisterHarness(blockingEmitDriver{id: "emit-test"})

	runA, err := runner.Start(Request{Harness: "emit-test", Prompt: "block-publish"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-publishBlocked:
	case <-time.After(3 * time.Second):
		t.Fatal("run A did not reach publish")
	}

	runB, err := runner.Start(Request{
		Harness: "emit-test",
		Prompt:  "fast-run",
		OnStart: func(id string) {
			idMu.Lock()
			runBID = id
			idMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-runBDone:
	case <-time.After(3 * time.Second):
		t.Fatal("run B was blocked by run A's publish callback")
	}
	if err := runner.Cancel(runA); err != nil {
		t.Fatal(err)
	}
	close(releasePublish)
	if got, err := runner.Get(runB); err != nil || got.Status != "done" || got.Text != "fast-run" {
		t.Fatalf("runB = %+v, %v", got, err)
	}
}
