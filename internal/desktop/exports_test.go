package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"fusedocs/internal/app"
	"fusedocs/internal/export"
	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

func TestExportedFileAllowlist(t *testing.T) {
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
	project, err := workspace.CreateProject(ctx, model.Project{Name: "Export tests"})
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
	service := NewExportService(exports, func(string, export.FormatInfo) (string, error) {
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
	assertExportActionsRejected(t, NewExportService(exports, nil), selected)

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
	if err := service.OpenExportedFile(path); !errors.Is(err, model.ErrValidation) {
		t.Errorf("open %q: expected validation error, got %v", path, err)
	}
	if err := service.RevealExportedFile(path); !errors.Is(err, model.ErrValidation) {
		t.Errorf("reveal %q: expected validation error, got %v", path, err)
	}
}
