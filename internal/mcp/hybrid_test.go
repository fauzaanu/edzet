package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The Search Mode tools/list of a read-write and a read-only grant without
// attachments or skill restrictions, with HTML Design on.
var (
	hybridRead = []string{
		"edzet_list_designs", "edzet_get_design", "edzet_lint_design", "edzet_preview_design", "edzet_design_catalog", "edzet_detect_mask_targets",
		"edzet_list_media", "edzet_inspect_media", "edzet_list_fonts", "edzet_get_canvas",
		"edzet_search_tools", "edzet_call_tool", "edzet_get_mcp_context",
		"edzet_get_document", "edzet_list_documents", "edzet_search_documents", "edzet_list_folders", "edzet_list_open_folders",
		"edzet_get_document_design", "edzet_get_presentation", "edzet_list_deck_designs", "edzet_check_presentation",
		"edzet_list_sheets", "edzet_read_range",
		"edzet_read_skill", "edzet_read_skill_file",
		"edzet_list_chat_threads", "edzet_read_chat_thread",
	}
	hybridWrite = append(slices.Clone(hybridRead),
		"edzet_create_design", "edzet_edit_design", "edzet_resize_design", "edzet_export_design", "edzet_mask_layer", "edzet_refine_mask_edge", "edzet_design_edit_image_layer",
		"edzet_create_canvas", "edzet_edit_canvas",
		"edzet_create_document", "edzet_update_document", "edzet_update_document_design",
		"edzet_update_document_layout", "edzet_edit_document_blocks",
		"edzet_create_presentation", "edzet_set_slide", "edzet_add_slide", "edzet_update_presentation_theme",
		"edzet_create_spreadsheet", "edzet_write_range")
)

func wantTools(t *testing.T, listed map[string]string, want ...string) {
	t.Helper()
	got := slices.Sorted(maps.Keys(listed))
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Fatalf("tools/list = %v\nwant %v", got, want)
	}
}

func without(list []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(name string) bool { return slices.Contains(names, name) })
}

func hybridLoopback(t *testing.T) (*Loopback, *app.Workspace, *plugins.Manager, *skills.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	if _, err := w.OpenFolder(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	WirePlugins(w, pm, sm)
	loop, err := StartLoopback(w, exports, pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })
	return loop, w, pm, sm, dir
}

// found returns the names a search reports, whether or not their schemas fit.
func found(t *testing.T, session *sdk.ClientSession, args string) []string {
	t.Helper()
	var result searchToolsResult
	if err := json.Unmarshal(successful(t, session, "search_tools", args), &result); err != nil {
		t.Fatal(err)
	}
	names := slices.Clone(result.Omitted)
	for _, item := range result.Tools {
		names = append(names, item.Name)
	}
	for _, category := range result.Categories {
		for _, item := range category.Tools {
			names = append(names, item.Name)
		}
	}
	return names
}

func errorText(t *testing.T, result *sdk.CallToolResult) string {
	t.Helper()
	if !result.IsError {
		t.Fatalf("call succeeded: %+v", result.Content)
	}
	return result.Content[0].(*sdk.TextContent).Text
}

func TestHybridSearchModeCoreAndSecondaryTools(t *testing.T) {
	t.Parallel()
	loop, _, pm, _, _ := hybridLoopback(t)
	session := overHTTP(t, loop.URL, loop.Token)
	wantTools(t, catalog(t, session), hybridWrite...)

	// Secondary tools stay discoverable and run through edzet_call_tool.
	if !slices.Contains(found(t, session, `{"category":"templates"}`), "edzet_list_templates") {
		t.Fatal("secondary tool not discoverable")
	}
	successful(t, session, "call_tool", `{"name":"edzet_list_templates","arguments":{}}`)
	// A core tool works directly and through edzet_call_tool.
	var doc model.Document
	if err := json.Unmarshal(successful(t, session, "create_document", `{"title":"Direct","body":"Hello"}`), &doc); err != nil {
		t.Fatal(err)
	}
	successful(t, session, "call_tool", `{"name":"edzet_get_document","arguments":{"id":"`+doc.ID+`"}}`)
	// A direct update patches only the supplied fields.
	var updated model.Document
	if err := json.Unmarshal(successful(t, session, "update_document", `{"id":"`+doc.ID+`","version":`+jsonInt(doc.Version)+`,"body":"Changed"}`), &updated); err != nil ||
		updated.Title != "Direct" || updated.Body != "Changed" {
		t.Fatalf("direct update = %+v, %v", updated, err)
	}
	if bad := call(t, session, "get_document", `{"id":"`+doc.ID+`","extra":1}`); !bad.IsError {
		t.Fatal("direct call accepted an unknown field")
	}

	// HTML Design tools leave tools/list with their plugin, on servers built
	// before and after the change.
	run, revoke := loop.Grant(t.Context(), false, nil, nil)
	defer revoke()
	runSession := overHTTP(t, run.URL, run.Token)
	if _, err := pm.SetEnabled(plugins.HTMLDesign, false); err != nil {
		t.Fatal(err)
	}
	off := without(hybridWrite, "edzet_get_document_design", "edzet_update_document_design")
	wantTools(t, catalog(t, session), off...)
	wantTools(t, catalog(t, runSession), off...)
	if text := errorText(t, call(t, runSession, "get_document_design", `{"id":"`+doc.ID+`"}`)); !strings.Contains(text, "turned off") {
		t.Fatalf("design tool while off: %s", text)
	}
	if _, err := pm.SetEnabled(plugins.HTMLDesign, true); err != nil {
		t.Fatal(err)
	}
	wantTools(t, catalog(t, runSession), hybridWrite...)

	// Read-only grants list only read tools.
	read, revokeRead := loop.Grant(t.Context(), true, nil, nil)
	defer revokeRead()
	readSession := overHTTP(t, read.URL, read.Token)
	wantTools(t, catalog(t, readSession), hybridRead...)
	bad, err := readSession.CallTool(t.Context(), &sdk.CallToolParams{Name: "edzet_create_document", Arguments: json.RawMessage(`{"title":"No"}`)})
	if err == nil && !bad.IsError {
		t.Fatal("read-only grant ran a direct write")
	}
}

func TestDirectToolCallsEmitActivity(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	events := make(chan ai.Event, 8)
	access, revoke := loop.Grant(t.Context(), false, nil, func(e ai.Event) { events <- e })
	defer revoke()
	session := overHTTP(t, access.URL, access.Token)
	expect := func(tool, status string) ai.Event {
		t.Helper()
		first, last := <-events, <-events
		if first.Kind != "mcp" || first.ToolName != tool || first.Status != "Running" || first.CallID == "" ||
			last.ToolName != tool || last.CallID != first.CallID || last.Status != status {
			t.Fatalf("activity %#v -> %#v", first, last)
		}
		return first
	}
	successful(t, session, "create_document", `{"title":"Seen"}`)
	if e := expect("edzet_create_document", "Done"); !strings.Contains(e.Arguments, "Seen") {
		t.Fatalf("arguments = %s", e.Arguments)
	}
	call(t, session, "get_document", `{"id":"`+access.Token+`"}`)
	if e := expect("edzet_get_document", "Failed"); strings.Contains(e.Arguments, access.Token) {
		t.Fatal("token not redacted")
	}
}

func TestManualSkillModeRemovesSkillTools(t *testing.T) {
	t.Parallel()
	loop, _, _, sm, _ := hybridLoopback(t)
	events := make(chan ai.Event, 32)
	ctx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeManual})
	access, revoke := loop.Grant(ctx, false, nil, func(e ai.Event) { events <- e })
	defer revoke()
	session := overHTTP(t, access.URL, access.Token)
	wantTools(t, catalog(t, session), without(hybridWrite, manualHidden...)...)
	full := catalog(t, overHTTP(t, access.URL+"?mode=full", access.Token))
	for _, args := range []string{`{}`, `{"category":"skills"}`, `{"query":"read skill"}`, `{"names":["edzet_read_skill","edzet_list_skills"]}`} {
		for _, name := range found(t, session, args) {
			if slices.Contains(manualHidden, name) {
				t.Fatalf("search %s returned %s", args, name)
			}
		}
	}
	for len(events) > 0 {
		<-events
	}
	for _, name := range manualHidden {
		if full[name] != "" {
			t.Fatalf("full mode lists %s", name)
		}
		args := `{"name":"writing-assistant","path":"references/a.md","enabled":false}`
		for _, text := range []string{
			errorText(t, call(t, session, strings.TrimPrefix(name, "edzet_"), args)),
			errorText(t, call(t, session, "call_tool", `{"name":"`+name+`","arguments":`+args+`}`)),
		} {
			if !strings.Contains(text, "Manual mode") {
				t.Fatalf("%s: %s", name, text)
			}
		}
		for range 2 {
			<-events
			if e := <-events; e.ToolName != name || e.Status != "Failed" {
				t.Fatalf("activity = %#v", e)
			}
		}
	}
	if enabled, err := sm.Get("writing-assistant"); err != nil || !enabled.Skill.Enabled {
		t.Fatalf("a Manual run toggled a skill: %+v, %v", enabled.Skill, err)
	}
	if text := errorText(t, call(t, session, "call_tool", `{"name":"edzet_read_plugin_file","arguments":{"id":"writing-assistant","path":"skills/writing-assistant/SKILL.md"}}`)); !strings.Contains(text, "not allowed") {
		t.Fatalf("plugin file read: %s", text)
	}
	// An update must not echo instructions back.
	successful(t, session, "call_tool", `{"name":"edzet_create_skill","arguments":{"name":"house","description":"House","body":"SECRET-BODY"}}`)
	if raw := successful(t, session, "call_tool", `{"name":"edzet_update_skill","arguments":{"name":"house","description":"New","body":"SECRET-BODY"}}`); strings.Contains(string(raw), "SECRET-BODY") {
		t.Fatalf("update_skill echoed the body: %s", raw)
	}
	// The shared catalog is untouched.
	wantTools(t, catalog(t, overHTTP(t, loop.URL, loop.Token)), hybridWrite...)
}

func TestAutoSkillModeReadsOnlyAllowedSkills(t *testing.T) {
	t.Parallel()
	loop, _, _, sm, _ := hybridLoopback(t)
	if _, err := sm.Toggle("plugin-builder", false); err != nil {
		t.Fatal(err)
	}
	// plugin-builder is allowed but turned off; workspace-organizer is on but not
	// allowed for this chat.
	ctx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{SkillMode: ai.SkillModeAuto, FilterSkills: true,
		AllowedSkills: []string{"writing-assistant", "plugin-builder"}})
	access, revoke := loop.Grant(ctx, false, nil, func(ai.Event) {})
	defer revoke()
	session := overHTTP(t, access.URL, access.Token)
	wantTools(t, catalog(t, session), hybridWrite...)
	if !slices.Contains(found(t, session, `{"category":"skills"}`), "edzet_list_skills") {
		t.Fatal("list_skills not discoverable")
	}
	var listed page[skills.Skill]
	if err := json.Unmarshal(successful(t, session, "call_tool", `{"name":"edzet_list_skills","arguments":{}}`), &listed); err != nil ||
		len(listed.Items) != 1 || listed.Items[0].Name != "writing-assistant" {
		t.Fatalf("list_skills = %+v, %v", listed, err)
	}
	successful(t, session, "read_skill", `{"name":"writing-assistant"}`)
	for name, reason := range map[string]string{"workspace-organizer": "not allowed", "plugin-builder": "turned off"} {
		for _, result := range []*sdk.CallToolResult{
			call(t, session, "read_skill", `{"name":"`+name+`"}`),
			call(t, session, "read_skill_file", `{"name":"`+name+`","path":"references/a.md"}`),
			call(t, session, "call_tool", `{"name":"edzet_read_skill","arguments":{"name":"`+name+`"}}`),
		} {
			if text := errorText(t, result); !strings.Contains(text, reason) {
				t.Fatalf("%s: %s", name, text)
			}
		}
	}
	// Turning it back on mid-run does not widen what the chat allowed, and
	// external clients cannot read a turned-off skill either.
	successful(t, session, "call_tool", `{"name":"edzet_toggle_skill","arguments":{"name":"workspace-organizer","enabled":true}}`)
	errorText(t, call(t, session, "read_skill", `{"name":"workspace-organizer"}`))
	external := overHTTP(t, loop.URL, loop.Token)
	successful(t, external, "read_skill", `{"name":"workspace-organizer"}`)
	errorText(t, call(t, external, "read_skill", `{"name":"plugin-builder"}`))
}

// A chat run's skills mode reaches its MCP grant through the runner, and its
// attachments add the attachment tool to the core list.
func TestRunnerAppliesSkillModeToGrant(t *testing.T) {
	loop, _, _, _, dir := hybridLoopback(t)
	bin := t.TempDir()
	name, script := "codex", "#!/bin/sh\nexit 0\n"
	if runtime.GOOS == "windows" {
		name, script = "codex.cmd", "@exit /b 0\r\n"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	grants := make(chan ai.Access, 1)
	release := make(chan struct{})
	runner := ai.NewRunner(dir, func(ctx context.Context, readOnly bool, files []ai.AttachedFile, emit func(ai.Event)) (ai.Access, func()) {
		access, revoke := loop.Grant(ctx, readOnly, files, emit)
		grants <- access
		select {
		case <-release:
		case <-ctx.Done():
		}
		return access, revoke
	}, nil, nil)
	defer runner.Close()
	defer close(release)
	file, err := runner.StageAttachmentBytes("note.md", base64.StdEncoding.EncodeToString([]byte("# Note")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Start(ai.Request{Harness: "codex", Prompt: "Hi", SkillMode: ai.SkillModeManual,
		Attachments: []ai.ChatAttachment{file}}); err != nil {
		t.Fatal(err)
	}
	select {
	case access := <-grants:
		want := append(without(hybridWrite, manualHidden...), "edzet_read_attachment")
		wantTools(t, catalog(t, overHTTP(t, access.URL, access.Token)), want...)
	case <-time.After(3 * time.Second):
		t.Fatal("run did not receive a grant")
	}
}

// The sub-agent tools are core tools of a chat run that may delegate, and of
// no other run.
func TestHybridListsDelegationToolsOnlyForDelegatingChats(t *testing.T) {
	t.Parallel()
	f := delegationLoopback(t)
	thread := f.thread(t)
	core := []string{capabilitiesToolName, delegateToolName, taskStatusToolName}
	delegating, _ := f.granted(t, ai.GrantOptions{Delegation: true, ThreadID: thread.ID}, false, nil)
	wantTools(t, catalog(t, delegating), append(slices.Clone(core), hybridWrite...)...)
	for name, options := range map[string]ai.GrantOptions{
		"sub-agents off":     {ThreadID: thread.ID},
		"no thread":          {Delegation: true},
		"sub-agent":          {Delegation: true, Depth: 1, ThreadID: thread.ID},
		"manual skills chat": {SkillMode: ai.SkillModeManual, ThreadID: thread.ID},
	} {
		session, _ := f.granted(t, options, false, nil)
		listed := catalog(t, session)
		for _, tool := range append(slices.Clone(core), taskCancelToolName) {
			if listed[tool] != "" {
				t.Errorf("%s: lists %s", name, tool)
			}
		}
	}
	// An inline run has no grant options at all.
	inline, revoke := f.loop.Grant(t.Context(), true, nil, nil)
	defer revoke()
	wantTools(t, catalog(t, overHTTP(t, inline.URL, inline.Token)), hybridRead...)
}
