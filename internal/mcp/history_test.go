package mcp

import (
	"slices"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPActorAttributionAIAndExternal(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := app.NewWorkspace(db, nil)
	if _, err := w.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	opened, err := w.GetOpenFolder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	loop, err := StartLoopback(w, app.NewExports(w, dir), pm, sm)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()

	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "MCP History",
		Body:      "Original body",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Per-run AI grant: call direct edzet_update_document AND dispatched edzet_call_tool(edzet_update_document_layout).
	grantCtx := ai.WithGrantOptions(ctx, ai.GrantOptions{
		SkillMode:      ai.SkillModeManual,
		RunID:          "mcp-ai-run-1",
		ThreadID:       "thread-ai-1",
		ParentRunID:    "parent-run-0",
		Depth:          1,
		Harness:        "claude",
		Model:          "sonnet",
		PromptSummary:  "Update body and page setup",
		ProjectID:      opened.Workspace.ID,
		DocumentID:     doc.ID,
	})
	access, revoke := loop.Grant(grantCtx, false, nil, nil)
	defer revoke()

	aiSession := overHTTP(t, access.URL, access.Token)
	res, err := aiSession.CallTool(ctx, &sdk.CallToolParams{
		Name: "edzet_update_document",
		Arguments: map[string]any{
			"id":      doc.ID,
			"version": doc.Version,
			"body":    "Edited by AI",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("ai update failed: %v %+v", err, res)
	}
	doc, err = w.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Dispatch via edzet_call_tool to verify inner tool resolution.
	res, err = aiSession.CallTool(ctx, &sdk.CallToolParams{
		Name: callToolName,
		Arguments: map[string]any{
			"name": "edzet_update_document_layout",
			"arguments": map[string]any{
				"id":      doc.ID,
				"version": doc.Version,
				"patch":   map[string]any{"page": map[string]any{"size": "A4"}},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("ai call_tool layout failed: %v %+v", err, res)
	}

	// Finish the run and check ai_before + ai_after metadata & tools.
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "mcp-ai-run-1", Status: "done"}})

	revs, err := w.ListRunRevisions(ctx, doc.ID, []string{"parent-run-0"})
	if err != nil || len(revs) != 2 {
		t.Fatalf("expected 2 run revisions via parent_run_id, got %+v (err=%v)", revs, err)
	}
	if revs[0].Kind != model.RevisionKindAIBefore || revs[0].Source != model.RevisionAI || revs[0].RunID != "mcp-ai-run-1" {
		t.Fatalf("unexpected ai_before: %+v", revs[0])
	}
	if revs[1].Kind != model.RevisionKindAIAfter ||
		revs[1].Harness != "claude" || revs[1].Model != "sonnet" ||
		revs[1].Summary != "Update body and page setup" ||
		!slices.Equal(revs[1].Tools, []string{"edzet_update_document", "edzet_update_document_layout"}) {
		t.Fatalf("unexpected ai_after: %+v", revs[1])
	}

	// 2. External MCP client (root owner token) edits the document -> mcp_before.
	doc, err = w.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	// First edit body once as human so current state differs from ai_after.
	doc.Body = "Human tweak"
	doc, err = w.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}

	extSession := overHTTP(t, loop.URL, loop.Token)
	res, err = extSession.CallTool(ctx, &sdk.CallToolParams{
		Name: "edzet_update_document",
		Arguments: map[string]any{
			"id":      doc.ID,
			"version": doc.Version,
			"body":    "Edited by external MCP client",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("external mcp update failed: %v %+v", err, res)
	}

	summaries, err := w.ListRevisionSummaries(ctx, doc.ID)
	if err != nil || len(summaries) == 0 {
		t.Fatalf("summaries = %+v, err = %v", summaries, err)
	}
	if summaries[0].Kind != model.RevisionKindMCPBefore || summaries[0].Source != model.RevisionMCP ||
		!slices.Equal(summaries[0].Tools, []string{"edzet_update_document"}) {
		t.Fatalf("expected mcp_before from external MCP client, got %+v", summaries[0])
	}
}
