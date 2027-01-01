package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/mailmerge"
	"edzet/internal/model"
	"edzet/internal/store"
)

func TestExportedFileAllowlist(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	workspace := app.NewWorkspace(db, nil)
	project, err := db.CreateProject(ctx, model.Project{Name: "Export tests"})
	if err != nil {
		t.Fatal(err)
	}
	document, err := workspace.CreateDocument(ctx, model.Document{
		ProjectID: project.ID, Kind: model.DocumentNote, Body: "Export test",
	})
	if err != nil {
		t.Fatal(err)
	}

	selected := filepath.Join(dir, "Selected document.html")
	exports := app.NewExports(workspace, dir)
	service := NewExportService(NewTestCoreGate(), exports, func(context.Context, string, export.FormatInfo) (string, error) {
		return selected, nil
	})
	request := model.ExportRequest{DocumentID: document.ID, Format: model.ExportHTML}
	result, err := service.ExportDocument(ctx, request)
	if err != nil || result.Path != selected {
		t.Fatalf("export: path %q, error %v", result.Path, err)
	}
	if err := service.checkExportedFile(selected); err != nil {
		t.Fatalf("exported path rejected: %v", err)
	}

	request.Destination = "workspace.html"
	result, err = service.ExportDocument(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.checkExportedFile(result.Path); err != nil {
		t.Fatalf("workspace export rejected: %v", err)
	}

	arbitrary := filepath.Join(dir, "arbitrary.html")
	if err := os.WriteFile(arbitrary, []byte("Unexported"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{arbitrary, dir, request.Destination, dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + filepath.Base(selected)} {
		assertExportActionsRejected(t, service, path)
	}
	assertExportActionsRejected(t, NewExportService(NewTestCoreGate(), exports, nil), selected)

	if err := os.Remove(selected); err != nil {
		t.Fatal(err)
	}
	assertExportActionsRejected(t, service, selected)
	if err := os.Mkdir(selected, 0700); err != nil {
		t.Fatal(err)
	}
	assertExportActionsRejected(t, service, selected)
	if err := os.Remove(selected); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(arbitrary, selected); err == nil {
		assertExportActionsRejected(t, service, selected)
	}
}

func assertExportActionsRejected(t *testing.T, service *ExportService, path string) {
	t.Helper()
	if err := service.OpenExportedFile(t.Context(), path); !errors.Is(err, model.ErrValidation) {
		t.Errorf("open %q: expected validation error, got %v", path, err)
	}
	if err := service.RevealExportedFile(t.Context(), path); !errors.Is(err, model.ErrValidation) {
		t.Errorf("reveal %q: expected validation error, got %v", path, err)
	}
}

func TestStyledAndCustomExports(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	workspace := app.NewWorkspace(db, nil)
	project, err := db.CreateProject(ctx, model.Project{Name: "Plugin exports"})
	if err != nil {
		t.Fatal(err)
	}
	document, err := workspace.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Body: "Styled"})
	if err != nil {
		t.Fatal(err)
	}
	var chosen, offered string
	service := NewExportService(NewTestCoreGate(), app.NewExports(workspace, dir), func(_ context.Context, name string, format export.FormatInfo) (string, error) {
		offered = name + "|" + format.Extension
		return chosen, nil
	})

	// CSS from the html:css plugin filter replaces the saved design for one export.
	chosen = filepath.Join(dir, "styled.html")
	css := ".plugin-accent { color: rgb(1, 2, 3); }"
	result, err := service.ExportDocumentStyled(ctx, model.ExportRequest{DocumentID: document.ID, Format: model.ExportHTML}, &css)
	if err != nil || result.Path != chosen {
		t.Fatalf("styled export: %+v, %v", result, err)
	}
	if markup, err := os.ReadFile(chosen); err != nil || !strings.Contains(string(markup), "plugin-accent") {
		t.Fatalf("styled export lacks the override CSS: %v", err)
	}
	saved, err := workspace.GetDocument(ctx, document.ID)
	if err != nil || saved.HTMLCSS != nil && *saved.HTMLCSS != "" {
		t.Fatalf("override CSS was persisted: %v, %v", saved.HTMLCSS, err)
	}

	// Rendered HTML and html:head tags from the export pipeline are sanitized again in Go.
	chosen = filepath.Join(dir, "rendered.html")
	result, err = service.ExportDocumentRendered(ctx, model.ExportRequest{DocumentID: document.ID, Format: model.ExportHTML}, nil,
		`<p class="from-plugin">Rendered</p><script>alert(1)</script>`,
		`<meta name="description" content="Summary"><link rel="canonical" href="https://edzet.com/a"><script>alert(2)</script><meta http-equiv="refresh" content="0">`, nil)
	if err != nil || result.Path != chosen {
		t.Fatalf("rendered export: %+v, %v", result, err)
	}
	markup, err := os.ReadFile(chosen)
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{`<p class="from-plugin">Rendered</p>`, `<meta name="description" content="Summary"/>`, `<link rel="canonical" href="https://edzet.com/a"/>`} {
		if !strings.Contains(string(markup), kept) {
			t.Fatalf("rendered export lacks %s:\n%s", kept, markup)
		}
	}
	if strings.Contains(string(markup), "alert(") || strings.Contains(string(markup), "refresh") {
		t.Fatalf("rendered export kept active content:\n%s", markup)
	}

	// A filtered Markdown body stands in for the saved one, for Markdown and DOCX only.
	chosen = filepath.Join(dir, "filtered.md")
	retitled := "  Renamed by\na filter "
	result, err = service.ExportDocumentMarkdown(ctx, model.ExportRequest{DocumentID: document.ID, Format: model.ExportMarkdown}, "Filtered **body**", &retitled)
	if err != nil || result.Path != chosen || offered != "Renamed by a filter.md|.md" {
		t.Fatalf("filtered markdown export: %+v, %v", result, err)
	}
	if data, err := os.ReadFile(chosen); err != nil || !strings.Contains(string(data), "Filtered **body**") || strings.Contains(string(data), "Styled") ||
		!strings.HasPrefix(string(data), "# Renamed by a filter\n") {
		t.Fatalf("filtered markdown export content: %q, %v", data, err)
	}
	if saved, err := workspace.GetDocument(ctx, document.ID); err != nil || saved.Body != "Styled" || saved.Title != "" {
		t.Fatalf("the filtered body was persisted: %+v, %v", saved, err)
	}
	if _, err := service.ExportDocumentMarkdown(ctx, model.ExportRequest{DocumentID: document.ID, Format: model.ExportHTML}, "x", nil); err == nil {
		t.Fatal("a filtered body must be refused for HTML exports")
	}

	// A plugin export format saves its own bytes through the native dialog.
	chosen = filepath.Join(dir, "Report.txt")
	result, err = service.SaveCustomExport(t.Context(), "Re/port: draft.TXT", base64.StdEncoding.EncodeToString([]byte("ހެލޯ plugin")))
	if err != nil || result.Path != chosen || result.Filename != "Report.txt" || offered != "port draft.txt|.txt" {
		t.Fatalf("custom export: %+v, offered %q, %v", result, offered, err)
	}
	if data, err := os.ReadFile(chosen); err != nil || string(data) != "ހެލޯ plugin" {
		t.Fatalf("custom export content: %q, %v", data, err)
	}
	if err := service.checkExportedFile(chosen); err != nil {
		t.Fatalf("custom export cannot be opened: %v", err)
	}

	chosen = ""
	if result, err = service.SaveCustomExport(t.Context(), "cancelled.txt", ""); err != nil || !result.Cancelled || result.Path != "" {
		t.Fatalf("cancelled dialog: %+v, %v", result, err)
	}
	chosen = filepath.Join(dir, "wrong.md")
	for name, data := range map[string]string{"noextension": "", "bad.ex t": "", "long.abcdefghijklm": "", "data.txt": "not base64!", "other.txt": ""} {
		if _, err := service.SaveCustomExport(t.Context(), name, data); !errors.Is(err, model.ErrValidation) {
			t.Errorf("SaveCustomExport(%q): %v", name, err)
		}
	}
	if _, err := os.Stat(chosen); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected export was written: %v", err)
	}
	if _, err := NewExportService(NewTestCoreGate(), app.NewExports(workspace, dir), nil).SaveCustomExport(t.Context(), "a.txt", ""); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("missing dialog: %v", err)
	}
}

func TestDesktopMailMergeService(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	appDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vaultDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, appDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	workspace := app.NewWorkspace(db, nil)
	opened, err := workspace.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}

	doc, err := workspace.CreateDocument(ctx, model.Document{
		ProjectID: opened.Workspace.ID,
		Kind:      model.DocumentNote,
		Title:     "Letter",
		Body:      "Hello Ahmed, your balance is 500.",
	})
	if err != nil {
		t.Fatal(err)
	}

	csvPath := filepath.Join(appDir, "recipients.csv")
	if err := os.WriteFile(csvPath, []byte("name,balance\nAhmed,500\nMariyam,750\n"), 0600); err != nil {
		t.Fatal(err)
	}
	badExtPath := filepath.Join(appDir, "notes.txt")
	if err := os.WriteFile(badExtPath, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}

	outZip := filepath.Join(appDir, "letters.zip")
	outFolder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pickTarget := csvPath
	var progress []MailMergeProgress

	service := NewExportService(NewTestCoreGate(), app.NewExports(workspace, appDir), func(context.Context, string, export.FormatInfo) (string, error) {
		return outZip, nil
	})
	AttachExportWorkspace(service, workspace)
	AttachExportMailMerge(service, func(context.Context, string) (string, error) {
		return outFolder, nil
	}, func(context.Context, string, []string) (string, error) {
		return pickTarget, nil
	}, func(p MailMergeProgress) {
		progress = append(progress, p)
	})

	// Convert static text to merge fields + create spreadsheet.
	conv, err := service.ConvertToMergeFields(ctx, app.ConvertToMergeFieldsRequest{
		DocumentID: doc.ID,
		Version:    doc.Version,
		Conversions: []app.MergeFieldConversion{
			{Match: "Ahmed", Field: "name", PreserveSample: true},
			{Match: "500", Field: "balance", Format: "currency:MVR"},
		},
		CreateSpreadsheet: true,
	})
	if err != nil || conv.ConvertedCount != 2 || conv.SpreadsheetID == "" {
		t.Fatalf("ConvertToMergeFields: %+v err=%v", conv, err)
	}

	// Pick external CSV source without leaking raw path.
	picked, err := service.PickMailMergeSource(ctx)
	if err != nil || picked.Cancelled || picked.Filename != "recipients.csv" || picked.DataBase64 == "" {
		t.Fatalf("PickMailMergeSource: %+v err=%v", picked, err)
	}
	pickTarget = ""
	if cancelled, err := service.PickMailMergeSource(ctx); err != nil || !cancelled.Cancelled {
		t.Fatalf("PickMailMergeSource cancelled: %+v err=%v", cancelled, err)
	}
	pickTarget = badExtPath
	if _, err := service.PickMailMergeSource(ctx); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error for .txt file, got %v", err)
	}

	// Inspect & configure.
	insp, err := service.InspectMailMerge(ctx, app.InspectMailMergeRequest{
		DocumentID: doc.ID,
		Source: &app.MailMergeSource{
			Filename:   picked.Filename,
			DataBase64: picked.DataBase64,
		},
	})
	if err != nil || insp.RecordCount != 2 {
		t.Fatalf("InspectMailMerge: %+v err=%v", insp, err)
	}
	if _, err := service.ConfigureMailMerge(ctx, app.ConfigureMailMergeRequest{
		DocumentID: doc.ID,
		Config: mailmerge.Config{
			SourceKind:      mailmerge.SourceSpreadsheet,
			SpreadsheetID:   conv.SpreadsheetID,
			FilenamePattern: "{{name}}",
			OutputMode:      mailmerge.OutputZIP,
		},
	}); err != nil {
		t.Fatalf("ConfigureMailMerge: %v", err)
	}

	// Preview.
	prev, err := service.PreviewMailMergeRecord(ctx, app.PreviewMailMergeRequest{
		DocumentID: doc.ID,
		Source: app.MailMergeSource{
			Filename:   picked.Filename,
			DataBase64: picked.DataBase64,
		},
		RecordIndex: 1,
		Format:      model.ExportHTML,
	})
	if err != nil || !strings.Contains(prev.HTML, "Mariyam") || !strings.Contains(prev.HTML, "MVR 750.00") {
		t.Fatalf("PreviewMailMergeRecord: %+v err=%v", prev, err)
	}

	// Export ZIP -> emits progress and remembers path for Open/Reveal.
	zipRes, err := service.ExportMailMerge(ctx, app.MailMergeExportRequest{
		DocumentID: doc.ID,
		Format:     model.ExportHTML,
		OutputMode: mailmerge.OutputZIP,
		Source: app.MailMergeSource{
			Filename:   picked.Filename,
			DataBase64: picked.DataBase64,
		},
	})
	if err != nil || zipRes.Path != outZip || len(progress) != 2 || progress[1].Done != 2 || progress[1].Total != 2 {
		t.Fatalf("ExportMailMerge zip: %+v progress=%+v err=%v", zipRes, progress, err)
	}
	if err := service.checkExportedFile(outZip); err != nil {
		t.Fatalf("exported zip not allowed for Open/Reveal: %v", err)
	}

	// Export Folder -> remembers each written file inside folder for Reveal/Open.
	folderRes, err := service.ExportMailMerge(ctx, app.MailMergeExportRequest{
		DocumentID: doc.ID,
		Format:     model.ExportMarkdown,
		OutputMode: mailmerge.OutputFolder,
		Source: app.MailMergeSource{
			Filename:   picked.Filename,
			DataBase64: picked.DataBase64,
		},
	})
	if err != nil || len(folderRes.Files) != 2 {
		t.Fatalf("ExportMailMerge folder: %+v err=%v", folderRes, err)
	}
	if err := service.checkExportedFile(filepath.Join(outFolder, folderRes.Files[0])); err != nil {
		t.Fatalf("folder output file not remembered for Open/Reveal: %v", err)
	}
}

func TestExportServicePrintDocumentDelegatesToPrinter(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	workspace := app.NewWorkspace(db, nil)
	// Confirm PrintDocument works even when HTML Design is disabled.
	workspace.SetHTMLDesign(func() bool { return false })

	project, err := db.CreateProject(ctx, model.Project{Name: "Print tests"})
	if err != nil {
		t.Fatal(err)
	}
	customCSS := ".custom-only { color: red; }"
	doc, err := workspace.CreateDocument(ctx, model.Document{
		ProjectID: project.ID,
		Kind:      model.DocumentNote,
		Title:     "Print Target",
		Body:      "Hello printable world",
		HTMLCSS:   &customCSS,
	})
	if err != nil {
		t.Fatal(err)
	}

	var gotHTML string
	var printErr error
	calls := 0
	service := NewExportService(NewTestCoreGate(), app.NewExports(workspace, dir), nil)
	AttachExportPrinter(service, func(_ context.Context, html string) error {
		calls++
		gotHTML = html
		return printErr
	})

	ok, err := service.PrintDocument(ctx, doc.ID)
	if err != nil || !ok {
		t.Fatalf("PrintDocument = (%v, %v), want (true, nil)", ok, err)
	}
	if calls != 1 {
		t.Fatalf("printer calls = %d, want 1", calls)
	}
	if !strings.Contains(gotHTML, "Hello printable world") || !strings.Contains(gotHTML, "Print Target") {
		t.Fatalf("printer did not receive rendered document HTML: %q", gotHTML)
	}
	if strings.Contains(gotHTML, "custom-only") {
		t.Fatalf("PrintDocument should ignore saved HTML Design CSS: %q", gotHTML)
	}

	// Propagates printer errors and reports false.
	printErr = errors.New("print sheet failed")
	ok, err = service.PrintDocument(ctx, doc.ID)
	if !errors.Is(err, printErr) || ok {
		t.Fatalf("PrintDocument on error = (%v, %v), want (false, %v)", ok, err, printErr)
	}

	// Enforces CoreGate before invoking the printer hook.
	lockedGate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	locked := NewExportService(lockedGate, app.NewExports(workspace, dir), nil)
	AttachExportPrinter(locked, func(_ context.Context, _ string) error {
		t.Fatal("printer should not run without CoreGate authorization")
		return nil
	})
	if ok, err := locked.PrintDocument(ctx, doc.ID); err == nil || ok {
		t.Fatalf("locked PrintDocument = (%v, %v), want error", ok, err)
	}
}

func TestRememberExportedFileForBrowserDownloads(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	workspace := app.NewWorkspace(db, nil)
	service := NewExportService(NewTestCoreGate(), app.NewExports(workspace, dir), nil)

	assetsDir := filepath.Join(dir, ".edzet-assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(assetsDir, "statement.csv")
	if err := os.WriteFile(csvPath, []byte("Date,Amount\n2026-01-01,100\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Before remembering, Open/Reveal reject the path.
	assertExportActionsRejected(t, service, csvPath)

	// RememberExportedFile allowlists regular files while ignoring directories and relative paths.
	RememberExportedFile(service, assetsDir)
	RememberExportedFile(service, "relative.csv")
	RememberExportedFile(service, csvPath)

	if err := service.checkExportedFile(csvPath); err != nil {
		t.Fatalf("expected remembered download path to pass checkExportedFile, got %v", err)
	}
	if err := service.checkExportedFile(assetsDir); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected directory rejected, got %v", err)
	}
}
