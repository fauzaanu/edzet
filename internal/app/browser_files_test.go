package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/vault"
)

func TestBrowserFilesVaultRoundTripAndOperations(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, opened, _ := spreadsheetWorkspace(t)
	dir := opened.Path
	projectID := opened.Workspace.ID

	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "Research"})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}

	// 1. Create a kind: browser file inside folder.
	created, err := w.CreateBrowserFile(ctx, CreateBrowserFileRequest{
		ProjectID:  projectID,
		FolderID:   &folder.ID,
		Title:      "Energy Storage",
		InitialURL: "https://en.wikipedia.org/wiki/Energy_storage",
		PageTitle:  "Wikipedia: Energy Storage",
		Meta: &trail.BrowserSettingsMeta{
			Zoom:       1.25,
			Appearance: "dark",
			Viewport:   "desktop",
		},
	})
	if err != nil {
		t.Fatalf("CreateBrowserFile: %v", err)
	}
	if created.Document.Meta.ActiveNode != "n1" || created.Document.Meta.Zoom != 1.25 || created.Document.Meta.Appearance != "dark" || created.Document.Meta.Viewport != "desktop" {
		t.Fatalf("unexpected initial meta: %+v", created.Document.Meta)
	}

	// Browser files must NOT receive docmodel layout.
	rawDoc, err := w.GetDocument(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rawDoc.Layout != nil {
		t.Fatalf("browser document got a layout: %#v", rawDoc.Layout)
	}
	if _, err := w.GetDocumentBlocks(ctx, created.ID, 0, 10); err == nil {
		t.Fatal("expected GetDocumentBlocks to reject browser workspace")
	}
	if _, err := w.GetDocumentReport(ctx, created.ID); err == nil {
		t.Fatal("expected GetDocumentReport to reject browser workspace")
	}
	if _, err := w.UpdateDocumentLayout(ctx, created.ID, rawDoc.Version, map[string]any{"dialect": 2}); err == nil {
		t.Fatal("expected UpdateDocumentLayout to reject browser workspace")
	}

	// 2. Edit trail & annotations using EditBrowserFile.
	edited, err := w.EditBrowserFile(ctx, created.ID, created.Version, func(tdoc *trail.Document) error {
		n2, err := tdoc.NavigateFrom("n1", "https://en.wikipedia.org/wiki/Battery_storage_power_station", "Page 1: Grid-Scale Batteries")
		if err != nil {
			return err
		}
		if _, err := tdoc.NavigateFrom(n2.ID, "https://en.wikipedia.org/wiki/Lithium_iron_phosphate_battery", "Page 1B: LFP Chemistry"); err != nil {
			return err
		}
		if _, err := tdoc.NavigateFrom("n1", "https://en.wikipedia.org/wiki/Pumped-storage_hydroelectricity", "Page 2: Pumped Hydro"); err != nil {
			return err
		}
		_, err = tdoc.AddAnnotation(trail.Annotation{
			NodeID:   n2.ID,
			Selector: "main p:nth-of-type(4)",
			Exact:    "Grid-scale battery installations doubled globally in 2025.",
			Prefix:   "According to IEA, ",
			Suffix:   " across utility grids",
			Color:    "amber",
			Body:     "Use this stat in the intro paragraph of our report. #energy",
		})
		return err
	})
	if err != nil {
		t.Fatalf("EditBrowserFile: %v", err)
	}

	// 3. Verify .edzet file on disk has clean YAML frontmatter + clean Markdown body.
	diskPath := filepath.Join(dir, "Research", "Energy Storage.edzet")
	diskBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", diskPath, err)
	}
	diskStr := string(diskBytes)
	if strings.Contains(diskStr, "<!-- edzet:browser") {
		t.Fatalf("disk .edzet file must not contain SQLite stored header:\n%s", diskStr)
	}
	for _, want := range []string{
		"kind: browser",
		"active_node: n4",
		"zoom: 1.25",
		"appearance: dark",
		"viewport: desktop",
		"## Trail",
		"## Annotations",
		"*(active)*",
		"<!-- edzet-anchor:",
	} {
		if !strings.Contains(diskStr, want) {
			t.Errorf("disk .edzet file missing %q:\n%s", want, diskStr)
		}
	}

	// Preserve opaque frontmatter key through external edit + resyncVault + save!
	parsedDisk, err := vault.Parse(diskPath, diskBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := parsedDisk.Set("custom_external_key", "preserve-me"); err != nil {
		t.Fatal(err)
	}
	updatedDiskBytes, err := parsedDisk.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskPath, updatedDiskBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatalf("RefreshVault: %v", err)
	}

	reloaded, err := w.GetBrowserFile(ctx, edited.ID)
	if err != nil {
		t.Fatalf("GetBrowserFile after RefreshVault: %v", err)
	}
	if reloaded.Document.Meta.ActiveNode != "n4" || reloaded.Document.Meta.Zoom != 1.25 ||
		reloaded.Document.Meta.Appearance != "dark" || reloaded.Document.Meta.Viewport != "desktop" ||
		len(reloaded.Document.Nodes) != 4 || len(reloaded.Document.Annotations) != 1 {
		t.Fatalf("unexpected reloaded browser file: %+v", reloaded.Document)
	}

	reloaded.Document.Meta.Zoom = 1.5
	saved, err := w.SaveBrowserFile(ctx, reloaded.ID, reloaded.Version, reloaded.Document)
	if err != nil {
		t.Fatalf("SaveBrowserFile: %v", err)
	}
	if saved.Document.Meta.Zoom != 1.5 {
		t.Fatalf("saved zoom = %v, want 1.5", saved.Document.Meta.Zoom)
	}

	afterSaveBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	afterSaveFile, err := vault.Parse(diskPath, afterSaveBytes)
	if err != nil {
		t.Fatal(err)
	}
	if afterSaveFile.String("custom_external_key") != "preserve-me" {
		t.Fatalf("opaque frontmatter key lost after SaveBrowserFile: %q", afterSaveFile.String("custom_external_key"))
	}
	if afterSaveFile.BrowserMeta().Zoom != 1.5 {
		t.Fatalf("disk zoom after SaveBrowserFile = %v, want 1.5", afterSaveFile.BrowserMeta().Zoom)
	}

	// 4. Verify VaultIndex indexed #energy tag from annotation without stored header interference.
	indexed, err := w.IndexedDocument(saved.ID)
	if err != nil {
		t.Fatalf("IndexedDocument: %v", err)
	}
	foundEnergyTag := false
	for _, tag := range indexed.Tags {
		if tag == "energy" {
			foundEnergyTag = true
		}
	}
	if !foundEnergyTag {
		t.Fatalf("expected #energy tag indexed from browser annotation, got %v", indexed.Tags)
	}

	// 5. Extract a single node into a standalone browser file in the SAME folder.
	extracted, err := w.ExtractBrowserNode(ctx, ExtractBrowserNodeRequest{
		DocumentID: saved.ID,
		NodeID:     "n2",
	})
	if err != nil {
		t.Fatalf("ExtractBrowserNode: %v", err)
	}
	if extracted.FolderID == nil || *extracted.FolderID != folder.ID {
		t.Fatalf("extracted folder = %v, want %q", extracted.FolderID, folder.ID)
	}
	if extracted.Title != "Page 1: Grid-Scale Batteries" {
		t.Fatalf("extracted title = %q", extracted.Title)
	}
	if len(extracted.Document.Nodes) != 1 || extracted.Document.Nodes[0].ID != "n1" ||
		len(extracted.Document.Annotations) != 1 || extracted.Document.Annotations[0].NodeID != "n1" {
		t.Fatalf("unexpected extracted document: %+v", extracted.Document)
	}

	// 6. ListBrowserFiles returns both browser workspaces with accurate summaries.
	listed, err := w.ListBrowserFiles(ctx, projectID)
	if err != nil {
		t.Fatalf("ListBrowserFiles: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("ListBrowserFiles count = %d, want 2", len(listed))
	}

	// 7. Exports: Markdown allowed (clean without stored header), DOCX/PDF refused.
	exp := NewExports(w, t.TempDir())
	mdRes, err := exp.ExportDocument(ctx, model.ExportRequest{DocumentID: saved.ID, Format: model.ExportMarkdown})
	if err != nil {
		t.Fatalf("ExportDocument(md): %v", err)
	}
	if strings.Contains(mdRes.Content, "<!-- edzet:browser") || !strings.Contains(mdRes.Content, "## Trail") {
		t.Fatalf("unexpected markdown export:\n%s", mdRes.Content)
	}
	for _, disallowed := range []model.ExportFormat{model.ExportDOCX, model.ExportPDF, model.ExportPPTX} {
		if _, err := exp.ExportDocument(ctx, model.ExportRequest{DocumentID: saved.ID, Format: disallowed}); err == nil {
			t.Errorf("expected export format %q to be refused for browser workspace", disallowed)
		}
	}

	// 8. Mail merge rejects browser workspaces.
	if _, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: saved.ID}); err == nil {
		t.Fatal("expected InspectMailMerge to reject browser workspace")
	}

	// 9. History preview & diff strip stored header cleanly.
	revs, err := w.ListRevisionSummaries(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) == 0 {
		snap, err := w.CreateSnapshot(ctx, model.SnapshotRequest{
			VersionedID: model.VersionedID{ID: saved.ID, Version: saved.Version},
			Label:       "Manual",
			Source:      model.RevisionUser,
		})
		if err != nil {
			t.Fatal(err)
		}
		revs = []model.RevisionSummary{snap.ToSummary()}
	}
	prev, err := w.PreviewRevision(ctx, revs[0].ID)
	if err != nil {
		t.Fatalf("PreviewRevision: %v", err)
	}
	if strings.Contains(prev.Body, "<!-- edzet:browser") {
		t.Fatalf("PreviewRevision leaked stored header:\n%s", prev.Body)
	}
	diff, err := w.CompareRevisionWithCurrent(ctx, saved.ID, revs[0].ID)
	if err != nil {
		t.Fatalf("CompareRevisionWithCurrent: %v", err)
	}
	if diff.Doc == nil || strings.Contains(diff.Doc.FromBody, "<!-- edzet:browser") || strings.Contains(diff.Doc.ToBody, "<!-- edzet:browser") {
		t.Fatalf("CompareRevisionWithCurrent leaked stored header: %+v", diff.Doc)
	}

	// 10. AI Chat prompt includes browser Trail & Annotations context!
	a := &AI{workspace: w}
	prompt := chatPrompt(t, a, ai.Scope{ProjectID: projectID, DocumentID: saved.ID})
	for _, want := range []string{
		"Open browser workspace: id=" + saved.ID,
		`title="Energy Storage"`,
		"(4 pages, 1 annotations)",
		"Wikipedia: Energy Storage",
		"Page 2: Pumped Hydro",
		"(active)",
		"Grid-scale battery installations doubled globally in 2025.",
		"Use this stat in the intro paragraph of our report.",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("browser AI prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestEnsureBrowserDocumentConcurrentAndStrict(t *testing.T) {
	t.Parallel()
	w, opened, _ := spreadsheetWorkspace(t)
	ctx := t.Context()
	project := opened.Workspace.ID
	const count = 16
	done := make(chan string, count)
	for range count {
		go func() {
			doc, err := w.EnsureBrowserDocument(ctx, project, "")
			if err != nil {
				t.Errorf("prepare browser: %v", err)
			}
			done <- doc.ID
		}()
	}
	first := <-done
	for i := 1; i < count; i++ {
		if id := <-done; id != first || id == "" {
			t.Errorf("different concurrent binding %q and %q", first, id)
		}
	}
	files, err := w.ListBrowserFiles(ctx, project)
	if err != nil || len(files) != 1 {
		t.Fatalf("browser files: %v %v", files, err)
	}
	second, err := w.CreateBrowserFile(ctx, CreateBrowserFileRequest{ProjectID: project, Title: "Research"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{second.ID, "", first, ""} {
		doc, err := w.EnsureBrowserDocument(ctx, project, id)
		if err != nil || (id != "" && doc.ID != id) || (id == "" && doc.ID != first) {
			t.Fatalf("selection: %s %v", doc.ID, err)
		}
		if id != "" {
			first = id
		}
	}
	if _, err := w.EnsureBrowserDocument(ctx, "another", ""); err == nil {
		t.Fatal("accepted a different project")
	}
	if _, err := w.EnsureBrowserDocument(ctx, project, "missing"); err == nil {
		t.Fatal("replaced a missing binding")
	}
}
