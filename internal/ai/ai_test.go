package ai

import (
	"context"
	"encoding/json"
	"time"

	"os"
	"path/filepath"
	"strings"
	"testing"

	"fusedocs/internal/model"
)

func TestHarnessIsolation(t *testing.T) {
	access := Access{URL: "http://127.0.0.1:12345/mcp", Token: NewToken()}
	args := strings.Join(codexCommand(access, "test-session", nil), " ")
	for _, want := range []string{`mcp_servers.fusedocs={url="http://127.0.0.1:12345/mcp",bearer_token_env_var="FUSEDOCS_MCP_TOKEN",default_tools_approval_mode="approve"}`,
		`sandbox_mode="read-only"`, "--disable shell_tool", "--ignore-user-config", "exec resume", "test-session -- -"} {
		if !strings.Contains(args, want) {
			t.Errorf("Codex argument missing %q", want)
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
	for _, want := range []string{"--strict-mcp-config", "--tools  --allowedTools mcp__fusedocs__*", "--restricted"} {
		if !strings.Contains(joined, want) {
			t.Errorf("Claude argument missing %q", want)
		}
	}
	if strings.Contains(joined, access.Token) {
		t.Fatal("token exposed in args")
	}
	path := filepath.Join(dir, "mcp.json")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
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
	server := config.MCPServers["fusedocs"]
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
		context := WritingContext{Style: &model.StyleProfile{Register: register, Instructions: "Use concise sentences"},
			Glossary:   []model.GlossaryEntry{{Term: "ބަސް", PreferredSpelling: "ދިވެހި"}},
			References: []model.ReferenceNote{{Title: "މިސާލު", Excerpt: "style reference"}}}
		for _, prompt := range []string{ChatPrompt(context, Scope{}, "chat"), InlinePrompt(context, "rewrite", "Dhivehi", "", "draft")} {
			for _, want := range []string{label, "Use concise sentences", "ބަސް", "ދިވެހި", "style reference"} {
				if !strings.Contains(prompt, want) {
					t.Errorf("prompt missing %q", want)
				}
			}
		}
	}
}

func TestRunnerSerializesAndCancelsProviderSession(t *testing.T) {
	binaries := t.TempDir()
	if err := os.WriteFile(filepath.Join(binaries, "codex"), []byte(`#!/bin/sh
prompt=$(cat)
printf '%s\n' '{"type":"thread.started","thread_id":"shared-session"}'
if [ "$prompt" = hold ]; then
 sleep 60
else
 printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"second response"}}'
fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binaries+":/usr/bin:/bin")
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
	second, err := runner.Start(Request{Harness: "codex", SessionID: "shared-session", Prompt: "second"})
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
	state, err := runner.Get(second)
	if err != nil || state.Text != "second response" || state.SessionID != "shared-session" {
		t.Fatalf("failed to reconcile second run: %v", err)
	}
}

func TestCustomContentTypePrompts(t *testing.T) {
	context := WritingContext{ContentType: &model.ContentType{Name: "Field report", Description: "Include observations and next steps."}}
	check := func(label, prompt string) {
		t.Helper()
		for _, want := range []string{`"Name":"Field report"`, `"Description":"Include observations and next steps."`, "Follow the custom content type description"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s prompt missing %q", label, want)
			}
		}
	}
	check("chat", ChatPrompt(context, Scope{ProjectID: "project", DocumentID: "document"}, "Help me draft"))
	for _, action := range []string{"draft", "rewrite", "translate", "grammar", "continue"} {
		check(action, InlinePrompt(context, action, "English", "", "Body"))
	}
}

func TestChatPromptNamesLivePluginTools(t *testing.T) {
	scope := Scope{ProjectID: "project", DocumentID: "document"}
	empty := ChatPrompt(WritingContext{}, scope, "Hello")
	for _, want := range []string{"Plugin tools available now: none.", "fusedocs_create_plugin", "fusedocs_call_plugin_tool", "api.ai.registerTool"} {
		if !strings.Contains(empty, want) {
			t.Errorf("chat prompt missing %q", want)
		}
	}
	if strings.Contains(InlinePrompt(WritingContext{}, "rewrite", "", "", "Body"), "fusedocs_create_plugin") {
		t.Error("inline prompts must not offer plugin authoring")
	}
	tools := make([]PluginTool, maxPromptPluginTools+2)
	for i := range tools {
		tools[i] = PluginTool{PluginID: "reading-stats", Name: "tool_" + string(rune('a'+i)), Description: "Counts words"}
	}
	tools[0].Description = strings.Repeat("ހ", 200)
	prompt := ChatPrompt(WritingContext{PluginTools: tools}, scope, "Hello")
	if !strings.Contains(prompt, "\n- reading-stats / tool_b: Counts words") || !strings.Contains(prompt, "- and 2 more in fusedocs_list_plugin_tools") ||
		!strings.Contains(prompt, strings.Repeat("ހ", 159)+"…") || strings.Contains(prompt, strings.Repeat("ހ", 160)) {
		t.Fatalf("plugin tools in prompt:\n%s", prompt)
	}
	if strings.Contains(prompt, "tool_"+string(rune('a'+maxPromptPluginTools))) {
		t.Fatal("prompt lists more tools than its limit")
	}
}
