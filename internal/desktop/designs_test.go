package desktop

import (
	"context"
	"path/filepath"
	"testing"

	"edzet/internal/app"
	"edzet/internal/design"
	"edzet/internal/export"
	"edzet/internal/store"
)

func TestDesignServiceExportRegistersExportedFile(t *testing.T) {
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
	if _, err := workspace.OpenFolder(ctx, dir); err != nil {
		t.Fatal(err)
	}
	doc, err := workspace.CreateDesign(ctx, "", nil, "Poster", design.NewScene("custom", 320, 180))
	if err != nil {
		t.Fatal(err)
	}

	gate := NewTestCoreGate()
	exports := app.NewExports(workspace, dir)
	exportSvc := NewExportService(gate, exports, nil)

	chosen := filepath.Join(dir, "poster.png")
	svc := NewDesignService(gate, workspace, exports, func(context.Context, string, export.FormatInfo) (string, error) {
		return chosen, nil
	}, exportSvc)

	res, err := svc.ExportDesignFile(ctx, doc.ID, "png", encodeCanvasTestPNG(t, 320, 180), 320, 180, false)
	if err != nil || res.Cancelled || res.Path != chosen {
		t.Fatalf("ExportDesignFile(png) = %+v, %v", res, err)
	}
	if err := exportSvc.checkExportedFile(chosen); err != nil {
		t.Fatalf("Design export not registered in ExportService allowlist: %v", err)
	}
}
