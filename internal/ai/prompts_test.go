package ai

import (
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestChatPromptStatesActiveFolderAndWorkspaceRules(t *testing.T) {
	t.Parallel()
	folder := &ActiveFolder{Name: "dhivehi letter", Path: "/Users/writer/Documents/dhivehi letter"}
	blank := ChatPrompt(WritingContext{Folder: folder, HTMLDesign: true}, Scope{ProjectID: "project-1"}, "Write a letter")
	for _, want := range []string{
		"Scope: project=project-1 document=none",
		`Active folder: "dhivehi letter" (project=project-1)`,
		`Working directory: "/Users/writer/Documents/dhivehi letter"`,
		"Open document: none.",
		"in project=project-1 with Edzet MCP tools",
		"edzet_create_document", "edzet_update_document_design",
		"NEVER write standalone .html",
		"NEVER create folders or write files outside the user's Edzet folders",
		"edzet_list_projects",
		`edzet_call_tool {"name":"edzet_...","arguments":{...}}`,
	} {
		if !strings.Contains(blank, want) {
			t.Errorf("blank folder prompt lacks %q:\n%s", want, blank)
		}
	}

	open := ChatPrompt(WritingContext{Folder: folder, Open: &OpenItem{ID: "doc-1", Title: "Letter"}},
		Scope{ProjectID: "project-1", DocumentID: "doc-1"}, "Polish it")
	if !strings.Contains(open, `Open document: id=doc-1 title="Letter"`) || strings.Contains(open, "Open document: none") {
		t.Errorf("open document prompt:\n%s", open)
	}
	if strings.Contains(open, "edzet_update_document_design") {
		t.Errorf("prompt names HTML Design tools while the plugin is off:\n%s", open)
	}

	hostile := ChatPrompt(WritingContext{Folder: &ActiveFolder{Name: "a\nb", Path: "/x/a\nb"}}, Scope{ProjectID: "p"}, "Hi")
	if !strings.Contains(hostile, `Active folder: "a b"`) || !strings.Contains(hostile, `Working directory: "/x/a b"`) {
		t.Errorf("folder name added prompt lines:\n%s", hostile)
	}
}

func TestHTMLDesignPromptExplainsCSSRestrictions(t *testing.T) {
	t.Parallel()
	prompt := HTMLDesignPrompt(WritingContext{}, model.DocumentNote, "Report", "Make it readable")
	for _, want := range []string{"UTF-8", "64 KiB", "<", "backslashes", "controls", "@import", "javascript:", "url()", "local/data", "src()", "image()", "image-set()"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing restriction %q", want)
		}
	}
}

func TestBrowserInstructionsReachProviderSystemPrompt(t *testing.T) {
	t.Parallel()
	const message = "Which flights are cheapest today?"
	for _, access := range []BrowserAccess{BrowserInteractive, BrowserReadOnly, BrowserDisabled, BrowserUnavailable} {
		system, user := splitProviderPrompt(ChatPrompt(WritingContext{BrowserAccess: access}, Scope{}, message), true)
		if user != message || !strings.Contains(system, "built-in web search") || !strings.Contains(system, "never claim it was saved") || strings.Contains(system, "Never substitute web search") {
			t.Errorf("access %d: fallback missing or misplaced: %s", access, system)
		}
		if access == BrowserInteractive {
			for _, want := range []string{
				"Omit background unless the user explicitly requests background tabs",
				"edzet_browser_diagnostics",
			} {
				if !strings.Contains(system, want) {
					t.Errorf("interactive prompt lacks %q", want)
				}
			}
		}
		if access == BrowserReadOnly {
			if !strings.Contains(system, "edzet_browser_diagnostics") {
				t.Errorf("read-only prompt lacks edzet_browser_diagnostics")
			}
		}
		if access == BrowserUnavailable || access == BrowserDisabled {
			if strings.Contains(system, "edzet_browser_") {
				t.Errorf("access %d advertises unavailable tools", access)
			}
			continue
		}
		for _, want := range []string{"edzet_browser_status first", "engine.installed is false", "built-in web search immediately", "without prompting, installing or waiting"} {
			if !strings.Contains(system, want) {
				t.Errorf("access %d lacks %q", access, want)
			}
		}
	}
}

func TestInlineBrowserInstructionsStayReadOnly(t *testing.T) {
	t.Parallel()
	c := WritingContext{BrowserAccess: BrowserInteractive}
	for _, prompt := range []string{
		InlinePrompt(c, "rewrite", "", "Verify dates", "Draft"),
		InlinePromptWithOptions(c, "custom", "", "", "Draft", InlinePromptOptions{CustomPrompt: "Check {{selection}}"}),
		HTMLDesignPrompt(c, model.DocumentNote, "Report", "Style"),
	} {
		if !strings.Contains(prompt, "edzet_browser_snapshot") || strings.Contains(prompt, "edzet_browser_open") {
			t.Errorf("wrong browser grant in inline prompt: %s", prompt)
		}
	}
}

func TestDesignChatPromptRoutesSplitsToNativeTool(t *testing.T) {
	t.Parallel()
	for _, item := range []*OpenItem{nil, {ID: "d", Title: "Image", DesignLayers: 1}} {
		prompt := ChatPrompt(WritingContext{Kind: model.DocumentDesign, Open: item}, Scope{DocumentID: "d"}, "Split the photo")
		system, user := splitProviderPrompt(prompt, true)
		if user != "Split the photo" || !strings.Contains(system, "edzet_design_edit_image_layer") ||
			!strings.Contains(system, `editMode "decompose"`) || !strings.Contains(system, "Clean Background") ||
			!strings.Contains(system, "Omit harness and model") {
			t.Fatal("Design chat must request native layer splitting even without a loaded skill")
		}
	}
}

func TestScheduledPromptsSlimContinuationAndPreserveFreshScope(t *testing.T) {
	t.Parallel()
	ctx := WritingContext{
		Folder:        &ActiveFolder{Name: "Notes", Path: "/tmp/notes"},
		Open:          &OpenItem{ID: "doc-1", Title: "Weekly Plan"},
		BrowserAccess: BrowserInteractive,
		SkillMode:     SkillModeManual,
		Skills:        []SkillSummary{{Name: "writer", Description: "Helps write", Body: "FULL SKILL BODY"}},
		Scheduled:     true,
	}
	scope := Scope{ProjectID: "proj-1", DocumentID: "doc-1"}

	fresh := ChatPrompt(ctx, scope, "Check the status")
	for _, want := range []string{
		`Active folder: "Notes" (project=proj-1)`,
		"Workspace rules (mandatory):",
		"FULL SKILL BODY",
		"Scheduled task:\nCheck the status",
	} {
		if !strings.Contains(fresh, want) {
			t.Errorf("fresh scheduled prompt missing %q:\n%s", want, fresh)
		}
	}

	ctx.ScheduledContinuation = true
	resumed := ChatPrompt(ctx, scope, "  Check the status  ")
	if !strings.Contains(resumed, "Active folder: Notes (/tmp/notes), projectId=proj-1") ||
		!strings.Contains(resumed, `openDocument="Weekly Plan" (id=doc-1)`) ||
		!strings.Contains(resumed, "\n\nScheduled task:\nCheck the status") {
		t.Fatalf("unexpected resumed scheduled prompt:\n%s", resumed)
	}
	for _, forbid := range []string{
		"Workspace rules",
		"Tools:",
		"edzet_browser_status",
		"FULL SKILL BODY",
	} {
		if strings.Contains(resumed, forbid) {
			t.Errorf("resumed scheduled prompt should omit %q:\n%s", forbid, resumed)
		}
	}

	ctx.SubagentResults = SubagentResultsBlock([]SubagentResult{{
		TaskID:  "task-1",
		Title:   "Research",
		Harness: "claude",
		Status:  "done",
		Text:    "Found three relevant citations.",
	}})
	resumedWithSubagents := ChatPrompt(ctx, scope, "Check the status")
	subIdx := strings.Index(resumedWithSubagents, "Found three relevant citations.")
	taskIdx := strings.Index(resumedWithSubagents, "Scheduled task:\nCheck the status")
	if subIdx < 0 || taskIdx < 0 || subIdx >= taskIdx {
		t.Fatalf("expected subagent results before scheduled task:\n%s", resumedWithSubagents)
	}
	for _, forbid := range []string{
		"Workspace rules",
		"Tools:",
		"edzet_browser_status",
		"FULL SKILL BODY",
	} {
		if strings.Contains(resumedWithSubagents, forbid) {
			t.Errorf("resumed scheduled prompt with subagents should omit %q:\n%s", forbid, resumedWithSubagents)
		}
	}
}

func TestSchedulingGuidanceDiscouragesSubagentWaitsAndVerbosity(t *testing.T) {
	enabled := ChatPrompt(WritingContext{Scheduling: true}, Scope{ProjectID: "proj-1"}, "Finish later")
	for _, want := range []string{
		"Do not schedule a follow-up just to wait on sub-agents",
		"wake this chat automatically",
		"edzet_schedule_task",
		"brief one-sentence plain-language task",
		"no raw IDs/UUIDs",
		"repeated conversation context",
	} {
		if !strings.Contains(enabled, want) {
			t.Errorf("scheduling prompt missing %q:\n%s", want, enabled)
		}
	}

	disabled := ChatPrompt(WritingContext{Scheduling: false}, Scope{ProjectID: "proj-1"}, "Finish later")
	if strings.Contains(disabled, "edzet_schedule_task") {
		t.Errorf("prompt advertised edzet_schedule_task while scheduling is off:\n%s", disabled)
	}
}

func TestUnlinkedChatPromptListsAvailableFolders(t *testing.T) {
	ctx := WritingContext{
		Unlinked: true,
		AvailableFolders: []AvailableFolder{
			{ProjectID: "proj-a", Name: "Research", Path: "/tmp/research"},
			{ProjectID: "proj-b", Name: "Reports", Path: "/tmp/reports"},
		},
	}
	prompt := ChatPrompt(ctx, Scope{}, "Compare notes across both folders")
	for _, want := range []string{
		"Scope: project=unlinked document=none",
		"This chat is unlinked (not tied to one folder). You can work across any listed folder by passing its projectId to Edzet tools (or call edzet_list_folders).",
		`"Research" (projectId=proj-a, path="/tmp/research")`,
		`"Reports" (projectId=proj-b, path="/tmp/reports")`,
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("unlinked chat prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Active folder:") {
		t.Errorf("unlinked prompt should not claim a single Active folder:\n%s", prompt)
	}

	sub := SubagentPrompt(ctx, Scope{}, "research", "Scan both folders")
	if !strings.Contains(sub, "unlinked Edzet chat") || !strings.Contains(sub, "projectId=proj-a") || !strings.Contains(sub, "projectId=proj-b") {
		t.Errorf("unlinked subagent prompt missing folder list:\n%s", sub)
	}
}

func TestHistoryPromptFormatsPrecedingTurns(t *testing.T) {
	if unchanged := HistoryPrompt(nil, "Current prompt"); unchanged != "Current prompt" {
		t.Fatalf("empty history modified prompt: %q", unchanged)
	}
	prompt := HistoryPrompt([]ChatMessage{
		{Role: "user", Text: "Draft a brief intro"},
		{Role: "assistant", Text: "Here is a brief intro."},
	}, "User message:\nMake it shorter")
	uIdx := strings.Index(prompt, "[User]:\nDraft a brief intro")
	aIdx := strings.Index(prompt, "[Assistant]:\nHere is a brief intro.")
	cIdx := strings.Index(prompt, "User message:\nMake it shorter")
	if uIdx < 0 || aIdx < 0 || cIdx < 0 || !(uIdx < aIdx && aIdx < cIdx) {
		t.Fatalf("unexpected history prompt order:\n%s", prompt)
	}
}

func TestSkillDiscoveryPromptGuidance(t *testing.T) {
	enabled := ChatPrompt(WritingContext{SkillMode: SkillModeAuto, SkillDiscovery: true}, Scope{ProjectID: "proj-1"}, "Create a financial model")
	for _, want := range []string{
		"edzet_discover_skills",
		"Work Essentials & skills.sh",
		"preview, and install a relevant skill",
	} {
		if !strings.Contains(enabled, want) {
			t.Errorf("SkillDiscovery=true prompt missing %q:\n%s", want, enabled)
		}
	}

	disabled := ChatPrompt(WritingContext{SkillMode: SkillModeAuto, SkillDiscovery: false}, Scope{ProjectID: "proj-1"}, "Create a financial model")
	if strings.Contains(disabled, "edzet_discover_skills") {
		t.Errorf("SkillDiscovery=false prompt should not mention edzet_discover_skills:\n%s", disabled)
	}
}

func TestDelegationProactiveSubagentGuidance(t *testing.T) {
	t.Parallel()
	const want = "When a request involves multiple independent research tracks or deliverables (such as web research alongside documents, spreadsheets, slides, designs, or a canvas), proactively delegate independent tracks to parallel sub-agents with edzet_delegate_task instead of working sequentially in one turn."

	enabled := ChatPrompt(WritingContext{Delegation: true}, Scope{ProjectID: "proj-1"}, "Research competitors and build a deck")
	if !strings.Contains(enabled, want) {
		t.Errorf("Delegation=true prompt missing proactive sub-agent guidance %q:\n%s", want, enabled)
	}

	disabled := ChatPrompt(WritingContext{Delegation: false}, Scope{ProjectID: "proj-1"}, "Research competitors and build a deck")
	if strings.Contains(disabled, want) {
		t.Errorf("Delegation=false prompt should omit proactive sub-agent guidance:\n%s", disabled)
	}
}
