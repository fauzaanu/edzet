package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

func TestAITurnCheckpointsDocsSlidesSheetsAndRestore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, events, _ := workspaceFixture(t)
	project := createProject(t, w, "AI History")

	// 1. Doc multi-tool AI turn -> single ai_before + single ai_after with accumulated tools.
	doc := must[model.Document](t)(w.CreateDocument(ctx, model.Document{
		ProjectID: project.ID, Kind: model.DocumentNote, Title: "Draft", Body: "Initial paragraph.",
	}))
	aiCtx1 := model.WithMutationActor(ctx, model.MutationActor{
		Source:   model.RevisionAI,
		Kind:     "chat",
		RunID:    "run-doc-1",
		ThreadID: "thread-1",
		Harness:  "codex",
		Model:    "gpt-5",
		Prompt:   "Rewrite and format the draft",
		ToolName: "edzet_update_document",
	})
	doc.Body = "Intermediate paragraph."
	doc = must[model.Document](t)(w.UpdateDocument(aiCtx1, doc, doc.Version))

	aiCtx2 := model.WithMutationActor(ctx, model.MutationActor{
		Source:   model.RevisionAI,
		Kind:     "chat",
		RunID:    "run-doc-1",
		ThreadID: "thread-1",
		Harness:  "codex",
		Model:    "gpt-5",
		Prompt:   "Rewrite and format the draft",
		ToolName: "edzet_update_document_layout",
	})
	edit := must[DocumentEdit](t)(w.UpdateDocumentLayout(aiCtx2, doc.ID, doc.Version, map[string]any{"page": map[string]any{"size": "A4"}}))
	doc = edit.Document

	// Before OnTerminal, only one ai_before snapshot exists.
	revs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if len(revs) != 1 || revs[0].Kind != model.RevisionKindAIBefore || revs[0].RunID != "run-doc-1" {
		t.Fatalf("expected single ai_before before OnTerminal, got %+v", revs)
	}

	beforeEvents := len(*events)
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "run-doc-1", Status: "done"}})

	revs = must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if len(revs) != 2 {
		t.Fatalf("expected ai_after + ai_before, got %+v", revs)
	}
	if revs[0].Kind != model.RevisionKindAIAfter || revs[0].Label != "AI edit" ||
		!slices.Equal(revs[0].Tools, []string{"edzet_update_document", "edzet_update_document_layout"}) ||
		revs[0].Harness != "codex" || revs[0].Model != "gpt-5" || revs[0].Summary != "Rewrite and format the draft" {
		t.Fatalf("unexpected ai_after: %+v", revs[0])
	}
	if len(*events) <= beforeEvents || (*events)[len(*events)-1].Operation != "ai_checkpoint" {
		t.Fatalf("expected ai_checkpoint workspace:changed event, got %+v", (*events)[beforeEvents:])
	}

	// Restore to ai_before returns exact pre-AI state without duplicating
	// snapshots already in history (current state matches ai_after, and restored matches ai_before).
	restored := must[model.Document](t)(w.RestoreRevision(ctx, model.RestoreRequest{
		VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version},
		RevisionID:  revs[1].ID,
	}))
	if restored.Body != "Initial paragraph." {
		t.Fatalf("restored body = %q, want Initial paragraph.", restored.Body)
	}
	afterRestore := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if len(afterRestore) != 2 {
		t.Fatalf("expected no duplicate restore snapshots when states already exist, got %d: %+v", len(afterRestore), afterRestore)
	}
	// Editing without snapshotting and then restoring saves one "Before restore"
	// safety snapshot, without adding a duplicate "Restored revision" entry.
	restored.Body = "Unsaved tweak before restore."
	edited := must[model.Document](t)(w.UpdateDocument(ctx, restored, restored.Version))
	beforeSecond := len(must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID)))
	restoredAgain := must[model.Document](t)(w.RestoreRevision(ctx, model.RestoreRequest{
		VersionedID: model.VersionedID{ID: edited.ID, Version: edited.Version},
		RevisionID:  revs[0].ID,
	}))
	if restoredAgain.Body != "Intermediate paragraph." {
		t.Fatalf("restoredAgain body = %q, want Intermediate paragraph.", restoredAgain.Body)
	}
	afterUnsavedRestore := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if len(afterUnsavedRestore) != beforeSecond+1 || afterUnsavedRestore[0].Kind != model.RevisionKindRestoreBefore {
		t.Fatalf("expected single restore_before snapshot for unsaved state, got %+v", afterUnsavedRestore)
	}

	// 2. Presentation AI turn with cancelled status -> "AI edit (stopped)".
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides:   []presentations.Slide{{ID: "s1", Layout: presentations.LayoutTitle, Elements: []presentations.Element{{ID: "e1", Type: presentations.ElementText, Text: "# Intro"}}}},
	}
	deckDoc := must[model.Document](t)(w.CreatePresentation(ctx, project.ID, nil, "Pitch", deck))
	slideAICtx := model.WithMutationActor(ctx, model.MutationActor{
		Source: model.RevisionAI, Kind: "chat", RunID: "run-slide-1", Harness: "claude", ToolName: "edzet_set_slide",
	})
	deckDoc, _, err := w.EditPresentation(slideAICtx, deckDoc.ID, deckDoc.Version, func(d *presentations.Deck) error {
		d.Slides[0].Elements[0].Text = "# Updated Pitch"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "run-slide-1", Status: "cancelled"}})
	slideRevs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, deckDoc.ID))
	if len(slideRevs) != 2 || slideRevs[0].Kind != model.RevisionKindAIAfter || slideRevs[0].Label != "AI edit (stopped)" {
		t.Fatalf("unexpected slide revisions: %+v", slideRevs)
	}

	// 3. Spreadsheet AI turn with failed status -> "AI edit (partial)".
	wbDoc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{ProjectID: project.ID, Title: "Budget"}))
	sheetAICtx := model.WithMutationActor(ctx, model.MutationActor{
		Source: model.RevisionAI, Kind: "chat", RunID: "run-sheet-1", Harness: "antigravity", ToolName: "edzet_write_range",
	})
	_, err = w.WriteRange(sheetAICtx, WriteRangeRequest{
		ID: wbDoc.ID, Version: wbDoc.Version, Range: "A1:B1", Values: [][]string{{"Item", "Cost"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "run-sheet-1", Status: "failed"}})
	sheetRevs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, wbDoc.ID))
	if len(sheetRevs) != 2 || sheetRevs[0].Kind != model.RevisionKindAIAfter || sheetRevs[0].Label != "AI edit (partial)" {
		t.Fatalf("unexpected spreadsheet revisions: %+v", sheetRevs)
	}
}

func TestSubagentAndExternalMCPCheckpoints(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, _ := workspaceFixture(t)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	w.SetClock(func() time.Time { return now })

	project := createProject(t, w, "Attribution")
	doc := must[model.Document](t)(w.CreateDocument(ctx, model.Document{
		ProjectID: project.ID, Kind: model.DocumentNote, Title: "Spec", Body: "v0",
	}))

	// Sub-agent edit records both run_id and parent_run_id.
	subCtx := model.WithMutationActor(ctx, model.MutationActor{
		Source:         model.RevisionAI,
		Kind:           "subagent",
		RunID:          "child-run-1",
		ThreadID:       "child-thread-1",
		ParentThreadID: "parent-thread-1",
		ParentRunID:    "parent-run-1",
		Harness:        "claude",
		Model:          "sonnet",
		Prompt:         "Draft architecture section",
		ToolName:       "edzet_update_document",
	})
	doc.Body = "v1 by subagent"
	doc = must[model.Document](t)(w.UpdateDocument(subCtx, doc, doc.Version))
	now = now.Add(5 * time.Second)
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "child-run-1", Status: "done"}})

	byParent := must[[]model.RevisionSummary](t)(w.ListRunRevisions(ctx, doc.ID, []string{"parent-run-1"}))
	if len(byParent) != 2 || byParent[0].RunID != "child-run-1" || byParent[0].ParentRunID != "parent-run-1" ||
		byParent[1].Kind != model.RevisionKindAIAfter || byParent[1].ParentRunID != "parent-run-1" {
		t.Fatalf("sub-agent run revisions = %+v", byParent)
	}

	// External MCP edits create mcp_before, coalesced within 30s burst.
	mcpCtx := model.WithMutationActor(ctx, model.MutationActor{
		Source:   model.RevisionMCP,
		Kind:     "external_mcp",
		ToolName: "edzet_update_document",
	})
	now = now.Add(time.Second)
	// First MCP edit: current body ("v1 by subagent") already matches latest ai_after hash -> deduped!
	doc.Body = "v2 by mcp"
	doc = must[model.Document](t)(w.UpdateDocument(mcpCtx, doc, doc.Version))
	// Second MCP edit on un-snapshotted "v2 by mcp" -> creates mcp_before!
	now = now.Add(time.Second)
	doc.Body = "v3 by mcp"
	doc = must[model.Document](t)(w.UpdateDocument(mcpCtx, doc, doc.Version))
	// Third MCP edit 5s later (within 30s burst window) -> coalesced!
	now = now.Add(5 * time.Second)
	doc.Body = "v4 by mcp"
	doc = must[model.Document](t)(w.UpdateDocument(mcpCtx, doc, doc.Version))
	// Fourth MCP edit 35s later -> creates another mcp_before!
	now = now.Add(35 * time.Second)
	doc.Body = "v5 by mcp"
	doc = must[model.Document](t)(w.UpdateDocument(mcpCtx, doc, doc.Version))

	all := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	mcpCount := 0
	for _, r := range all {
		if r.Kind == model.RevisionKindMCPBefore && r.Source == model.RevisionMCP {
			mcpCount++
		}
	}
	if mcpCount != 2 {
		t.Fatalf("expected 2 mcp_before snapshots (with 30s burst coalescing), got %d in %+v", mcpCount, all)
	}
}

func TestHumanAutoSnapshotsAndVaultDiskProtection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, _ := workspaceFixture(t)
	now := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	w.SetClock(func() time.Time { return now })

	vaultRoot := t.TempDir()
	opened := must[model.OpenFolder](t)(w.OpenFolder(ctx, vaultRoot))

	// Create a doc and save a manual baseline.
	doc := must[model.Document](t)(w.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID, Kind: model.DocumentNote, Title: "Journal", Body: "Line 1",
	}))
	must[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, Label: "Baseline", Source: model.RevisionUser,
	}))

	// Rapid small edit (10s later) -> no auto_human snapshot.
	now = now.Add(10 * time.Second)
	doc.Body = "Line 1\nLine 2"
	doc = must[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))
	if revs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID)); len(revs) != 1 {
		t.Fatalf("rapid small edit should not auto-snapshot, got %+v", revs)
	}

	// Large delta after >= 60s -> creates auto_human snapshot.
	now = now.Add(65 * time.Second)
	doc.Body = doc.Body + "\n" + strings.Repeat("word ", 130)
	doc = must[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))
	revs := must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if len(revs) != 2 || revs[0].Kind != model.RevisionKindAutoHuman {
		t.Fatalf("expected auto_human after >=60s + large delta, got %+v", revs)
	}

	// Time window >= 5m -> creates auto_human snapshot even for small edit.
	now = now.Add(6 * time.Minute)
	doc.Body = doc.Body + "\nSmall addition"
	doc = must[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))
	revs = must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if len(revs) != 3 || revs[0].Kind != model.RevisionKindAutoHuman {
		t.Fatalf("expected auto_human after >=5m, got %+v", revs)
	}

	// Direct vault file modification without active AI run -> external_before.
	diskPath := filepath.Join(vaultRoot, "Journal.edzet")
	raw, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskPath, append(raw, []byte("\nEdited externally on disk")...), 0600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Second)
	must[WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	revs = must[[]model.RevisionSummary](t)(w.ListRevisionSummaries(ctx, doc.ID))
	if revs[0].Kind != model.RevisionKindExternalBefore || revs[0].Label != "Before external file change" {
		t.Fatalf("expected external_before on external disk edit, got %+v", revs[0])
	}

	// Direct vault file modification WHILE an AI run is active -> ai_before + ai_after on FinishAIRun.
	w.BeginAIRun(model.MutationActor{
		Source: model.RevisionAI, Kind: "chat", RunID: "run-disk-ai", Harness: "codex", Prompt: "Edit file directly",
	}, opened.Workspace.ID, doc.ID)
	raw, err = os.ReadFile(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskPath, append(raw, []byte("\nEdited by AI CLI on disk")...), 0600); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Second)
	must[WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	now = now.Add(2 * time.Second)
	w.FinishAIRun(ai.Terminal{Run: ai.Run{RunID: "run-disk-ai", Status: "done"}})

	diskAIRuns := must[[]model.RevisionSummary](t)(w.ListRunRevisions(ctx, doc.ID, []string{"run-disk-ai"}))
	if len(diskAIRuns) != 2 || diskAIRuns[0].Kind != model.RevisionKindAIBefore || diskAIRuns[1].Kind != model.RevisionKindAIAfter {
		t.Fatalf("expected ai_before + ai_after for AI disk edit, got %+v", diskAIRuns)
	}
}

func TestModeAwarePreviewAndDiff(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, _ := workspaceFixture(t)
	project := createProject(t, w, "Diff")

	// 1. Doc preview & diff.
	doc := must[model.Document](t)(w.CreateDocument(ctx, model.Document{
		ProjectID: project.ID, Kind: model.DocumentNote, Title: "Old Title", Body: "line1\nline2\nline3",
	}))
	docRev := must[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, Label: "v1", Source: model.RevisionUser,
	}))
	css := "body { color: navy; }"
	doc.Title = "New Title"
	doc.Body = "line1\nline2-edited\nline3\nline4"
	doc.HTMLCSS = &css
	doc = must[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))

	docPreview := must[model.RevisionPreview](t)(w.PreviewRevision(ctx, docRev.ID))
	if docPreview.Title != "Old Title" || docPreview.Body != "line1\nline2\nline3" || docPreview.Kind != model.DocumentNote {
		t.Fatalf("docPreview = %+v", docPreview)
	}
	docDiff := must[model.RevisionDiff](t)(w.CompareRevisionWithCurrent(ctx, doc.ID, docRev.ID))
	if !docDiff.TitleChanged || !docDiff.CSSChanged || docDiff.Doc == nil ||
		docDiff.Doc.AddedLines != 2 || docDiff.Doc.RemovedLines != 1 {
		t.Fatalf("docDiff = %+v (doc=%+v)", docDiff, docDiff.Doc)
	}

	// 2. Presentation preview & diff (theme change, modified, reordered, removed, added).
	deck1 := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{ID: "s1", Layout: presentations.LayoutTitle, Notes: "Old note", Elements: []presentations.Element{{ID: "e1", Type: presentations.ElementText, Placeholder: "title", Text: "# Cover"}}},
			{ID: "s2", Layout: presentations.LayoutTitleContent, Elements: []presentations.Element{{ID: "e2", Type: presentations.ElementText, Text: "# Agenda"}}},
			{ID: "s3", Layout: presentations.LayoutTitleContent, Elements: []presentations.Element{{ID: "e3", Type: presentations.ElementText, Text: "# Remove Me"}}},
		},
	}
	deck1.Settings.Theme.Name = "Classic"
	deckDoc := must[model.Document](t)(w.CreatePresentation(ctx, project.ID, nil, "Deck", deck1))
	deckRev := must[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: deckDoc.ID, Version: deckDoc.Version}, Label: "deck v1", Source: model.RevisionUser,
	}))
	deckDoc, _, err := w.EditPresentation(ctx, deckDoc.ID, deckDoc.Version, func(d *presentations.Deck) error {
		d.Settings.Theme.Name = "Modern"
		// Reorder s2 before s1, modify s1 notes & text, remove s3, add s4.
		s1 := d.Slides[0]
		s1.Notes = "Updated note"
		s1.Elements[0].Text = "# New Cover"
		s2 := d.Slides[1]
		s4 := presentations.Slide{ID: "s4", Layout: presentations.LayoutClosing, Elements: []presentations.Element{{ID: "e4", Type: presentations.ElementText, Text: "# Thanks"}}}
		d.Slides = []presentations.Slide{s2, s1, s4}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	deckPreview := must[model.RevisionPreview](t)(w.PreviewRevision(ctx, deckRev.ID))
	if deckPreview.Deck == nil || deckPreview.Deck.SlideCount != 3 || deckPreview.Deck.ThemeName != "Classic" {
		t.Fatalf("deckPreview = %+v", deckPreview)
	}
	deckDiff := must[model.RevisionDiff](t)(w.CompareRevisionWithCurrent(ctx, deckDoc.ID, deckRev.ID))
	if deckDiff.Slides == nil || !deckDiff.Slides.ThemeChanged ||
		deckDiff.Slides.AddedCount != 1 || deckDiff.Slides.RemovedCount != 1 ||
		deckDiff.Slides.ModifiedCount != 1 || deckDiff.Slides.ReorderedCount != 1 {
		t.Fatalf("deckDiff = %+v", deckDiff.Slides)
	}

	// 3. Spreadsheet bounded preview (80x26 cap) & diff (sheet added/removed/renamed + cell kinds + 200 cap).
	wb := spreadsheets.NewWorkbook("Data", false)
	for r := 1; r <= 95; r++ {
		wb.Sheets[0].Cells[fmt.Sprintf("A%d", r)] = fmt.Sprintf("row-%d", r)
	}
	wb.Sheets[0].Cells["B1"] = "=1+1"
	wb.Sheets[0].Cells["C1"] = "clearme"
	wb.Sheets = append(wb.Sheets, spreadsheets.NewSheet("OldTab", false))
	wb.Sheets[1].Cells["A1"] = "bye"
	wbDoc := must[WorkbookDocument](t)(w.createWorkbook(ctx, project.ID, nil, "Sheet", wb))
	sheetRev := must[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: wbDoc.ID, Version: wbDoc.Version}, Label: "sheet v1", Source: model.RevisionUser,
	}))

	// Preview must cap at 80 rows and set Truncated=true.
	sheetPreview := must[model.RevisionPreview](t)(w.PreviewRevision(ctx, sheetRev.ID))
	if sheetPreview.Workbook == nil || len(sheetPreview.Workbook.Sheets) != 2 ||
		len(sheetPreview.Workbook.Sheets[0].PreviewRows) != 80 ||
		sheetPreview.Workbook.Sheets[0].RowCount != 95 || !sheetPreview.Workbook.Sheets[0].Truncated {
		t.Fatalf("sheetPreview = %+v", sheetPreview.Workbook)
	}

	// Mutate workbook: rename Data -> Metrics, edit value/formula/clear, remove OldTab, add Summary.
	wbNext := wb.Clone()
	wbNext.Sheets[0].Name = "Metrics"
	wbNext.Sheets[0].Cells["A1"] = "row-1-changed"
	wbNext.Sheets[0].Cells["B1"] = "=2+2"
	delete(wbNext.Sheets[0].Cells, "C1")
	wbNext.Sheets = []*spreadsheets.Sheet{wbNext.Sheets[0], spreadsheets.NewSheet("Summary", false)}
	wbNext.Sheets[1].Cells["A1"] = "Total"
	must[WorkbookSaved](t)(w.SaveWorkbook(ctx, wbDoc.ID, wbDoc.Version, wbNext))

	sheetDiff := must[model.RevisionDiff](t)(w.CompareRevisionWithCurrent(ctx, wbDoc.ID, sheetRev.ID))
	if sheetDiff.Spreadsheet == nil {
		t.Fatal("expected spreadsheet diff")
	}
	sd := sheetDiff.Spreadsheet
	if len(sd.SheetsAdded) != 1 || sd.SheetsAdded[0] != "Summary" ||
		len(sd.SheetsRemoved) != 1 || sd.SheetsRemoved[0] != "OldTab" ||
		len(sd.SheetsRenamed) != 1 || sd.SheetsRenamed[0].From != "Data" || sd.SheetsRenamed[0].To != "Metrics" {
		t.Fatalf("unexpected sheet structural diff: %+v", sd)
	}
	// Verify cell diff kinds on renamed Metrics sheet.
	var metricsDiff *model.SheetDiffItem
	for i := range sd.Sheets {
		if sd.Sheets[i].Name == "Metrics" {
			metricsDiff = &sd.Sheets[i]
			break
		}
	}
	if metricsDiff == nil || metricsDiff.ChangedCells != 3 {
		t.Fatalf("metricsDiff = %+v", metricsDiff)
	}
	kinds := map[string]string{}
	for _, c := range metricsDiff.Cells {
		kinds[c.CellRef] = c.Kind
	}
	if kinds["A1"] != "value" || kinds["B1"] != "formula" || kinds["C1"] != "cleared" {
		t.Fatalf("unexpected cell diff kinds: %+v", metricsDiff.Cells)
	}
}
