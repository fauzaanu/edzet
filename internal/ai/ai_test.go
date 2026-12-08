package ai

import (
	"context"
	"encoding/json"
	"time"

	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/skills"
)

func TestHarnessFullAccess(t *testing.T) {
	access := Access{URL: "http://127.0.0.1:12345/mcp", Token: NewToken()}
	args := strings.Join(codexServerArgs(access), " ")
	for _, want := range []string{"app-server --listen stdio://",
		`mcp_servers.edzet={url="http://127.0.0.1:12345/mcp",bearer_token_env_var="EDZET_MCP_TOKEN",default_tools_approval_mode="approve"}`,
		`sandbox_mode="danger-full-access"`, `approval_policy="never"`} {
		if !strings.Contains(args, want) {
			t.Errorf("Codex argument missing %q", want)
		}
	}
	for _, args := range [][]string{codexServerArgs(access), codexServerArgs(Access{})} {
		if joined := strings.Join(args, " "); strings.Contains(joined, "--disable") || strings.Contains(joined, "read-only") || strings.Contains(joined, "--ignore") {
			t.Fatalf("Codex is restricted: %s", joined)
		}
	}
	if strings.Contains(strings.Join(codexServerArgs(Access{}), " "), "mcp_servers") {
		t.Fatal("added an MCP server without a grant")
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
	for register, label := range registers {
		context := WritingContext{Style: &model.StyleProfile{Register: register, Instructions: "Use concise sentences"}}
		for _, prompt := range []string{ChatPrompt(context, Scope{}, "chat"), InlinePrompt(context, "rewrite", "Dhivehi", "", "draft")} {
			for _, want := range []string{label, "Use concise sentences"} {
				if !strings.Contains(prompt, want) {
					t.Errorf("prompt missing %q", want)
				}
			}
			for _, legacy := range []string{"Glossary", "References", "ContentType", "glossary", "custom content type"} {
				if strings.Contains(prompt, legacy) {
					t.Errorf("prompt still injects legacy context %q", legacy)
				}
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
	scope := Scope{ProjectID: "project-1", DocumentID: "doc-1"}

	// 1. Bare prompt without skills is compact and includes tool-search hint.
	bare := ChatPrompt(WritingContext{}, scope, "Hello")
	if len(bare) > 300 {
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
	if !strings.Contains(sheet, "edzet_read_range") || strings.Contains(bare, "edzet_read_range") || len(sheet) > 450 {
		t.Fatalf("spreadsheet chat prompt:\n%s", sheet)
	}
	inlineBare := InlinePrompt(WritingContext{}, "rewrite", "", "", "Body")
	if len(inlineBare) > 250 {
		t.Fatalf("bare inline prompt is too verbose (%d bytes):\n%s", len(inlineBare), inlineBare)
	}
	designBare := HTMLDesignPrompt(WritingContext{}, model.DocumentNote, "Note", "Clean book layout")
	if len(designBare) > 250 {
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
