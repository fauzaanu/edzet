package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
)

func TestSaveCustomMaxAutoAppendsAndPreservesExtensions(t *testing.T) {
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

	ws := NewWorkspace(db, nil)
	exports := NewExports(ws, dir)

	// Directory with a dot in its name must not fool extension detection.
	dottedDir := filepath.Join(dir, "my.exports")
	if err := os.MkdirAll(dottedDir, 0700); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name         string
		suggested    string
		dialogReturn string
		wantPath     string
		wantFilename string
	}{
		{
			name:         "append png when omitted",
			suggested:    "board.png",
			dialogReturn: filepath.Join(dir, "board"),
			wantPath:     filepath.Join(dir, "board.png"),
			wantFilename: "board.png",
		},
		{
			name:         "append pdf when omitted",
			suggested:    "roadmap.pdf",
			dialogReturn: filepath.Join(dir, "roadmap"),
			wantPath:     filepath.Join(dir, "roadmap.pdf"),
			wantFilename: "roadmap.pdf",
		},
		{
			name:         "append canvas when omitted",
			suggested:    "architecture.canvas",
			dialogReturn: filepath.Join(dir, "architecture"),
			wantPath:     filepath.Join(dir, "architecture.canvas"),
			wantFilename: "architecture.canvas",
		},
		{
			name:         "append svg when omitted in dotted directory",
			suggested:    "diagram.svg",
			dialogReturn: filepath.Join(dottedDir, "diagram"),
			wantPath:     filepath.Join(dottedDir, "diagram.svg"),
			wantFilename: "diagram.svg",
		},
		{
			name:         "preserve case-insensitive matching PNG",
			suggested:    "board.png",
			dialogReturn: filepath.Join(dir, "BOARD.PNG"),
			wantPath:     filepath.Join(dir, "BOARD.PNG"),
			wantFilename: "BOARD.PNG",
		},
		{
			name:         "preserve case-insensitive matching jpeg for jpg",
			suggested:    "photo.jpg",
			dialogReturn: filepath.Join(dir, "snapshot.JPEG"),
			wantPath:     filepath.Join(dir, "snapshot.JPEG"),
			wantFilename: "snapshot.JPEG",
		},
	}

	payload := []byte("export-bytes")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := exports.SaveCustomMax(ctx, tc.suggested, payload, MaxCustomExport, func(context.Context, string, export.FormatInfo) (string, error) {
				return tc.dialogReturn, nil
			})
			if err != nil {
				t.Fatalf("SaveCustomMax(%s) error = %v", tc.name, err)
			}
			if res.Cancelled || res.Path != tc.wantPath || res.Filename != tc.wantFilename {
				t.Fatalf("SaveCustomMax(%s) = %+v, want path=%q filename=%q", tc.name, res, tc.wantPath, tc.wantFilename)
			}
			got, err := os.ReadFile(tc.wantPath)
			if err != nil || string(got) != string(payload) {
				t.Fatalf("written file %q = %q, err=%v", tc.wantPath, got, err)
			}
		})
	}

	// Explicit mismatched extension must still be rejected.
	if _, err := exports.SaveCustomMax(ctx, "board.png", payload, MaxCustomExport, func(context.Context, string, export.FormatInfo) (string, error) {
		return filepath.Join(dir, "board.jpg"), nil
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("mismatched extension error = %v, want ErrValidation", err)
	}

	// Trailing separator path must still be rejected.
	if _, err := exports.SaveCustomMax(ctx, "board.png", payload, MaxCustomExport, func(context.Context, string, export.FormatInfo) (string, error) {
		return dir + string(os.PathSeparator), nil
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("trailing separator error = %v, want ErrValidation", err)
	}

	// Standard ExportWithDialog also auto-appends missing extension.
	project, err := db.CreateProject(ctx, model.Project{Name: "Export Ext Tests"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ws.CreateDocument(ctx, model.Document{
		ProjectID: project.ID,
		Kind:      model.DocumentNote,
		Title:     "Spec",
		Body:      "# Spec\nHello",
	})
	if err != nil {
		t.Fatal(err)
	}
	docRes, err := exports.ExportWithDialog(ctx, model.ExportRequest{
		DocumentID: doc.ID,
		Format:     model.ExportMarkdown,
	}, func(context.Context, string, export.FormatInfo) (string, error) {
		return filepath.Join(dir, "spec-export"), nil
	})
	wantDocPath := filepath.Join(dir, "spec-export.md")
	if err != nil || docRes.Path != wantDocPath || docRes.Filename != "spec-export.md" {
		t.Fatalf("ExportWithDialog extensionless = %+v, err=%v", docRes, err)
	}
}
