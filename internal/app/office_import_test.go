package app

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"edzet/internal/convert"
	"edzet/internal/model"
)

// The fixtures are original bilingual slides (python-pptx) and a two-sheet
// workbook (XlsxWriter), exported by LibreOffice to both source formats.
func TestDesktopOfficeImports(t *testing.T) {
	t.Parallel()
	available := convert.OfficeAvailable()
	filters := strings.Split(ImportFilter(), ";")
	fixtures, err := zip.OpenReader("testdata/office-import.zip")
	if err != nil {
		t.Fatal(err)
	}
	type fixtureFile struct {
		name string
		data []byte
	}
	var files []fixtureFile
	for _, f := range fixtures.File {
		r, err := f.Open()
		if err != nil {
			fixtures.Close()
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			fixtures.Close()
			t.Fatal(err)
		}
		files = append(files, fixtureFile{name: f.Name, data: data})
	}
	_ = fixtures.Close()

	for _, f := range files {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openSeededStore(t, t.TempDir())
			t.Cleanup(func() { _ = db.Close() })
			w := NewWorkspace(db, nil)
			opened, err := w.OpenFolder(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			project := opened.Workspace.ID

			ext := strings.ToLower(filepath.Ext(f.name))
			if slices.Contains(filters, "*"+ext) != available {
				t.Fatal("picker and installed converter disagree")
			}
			path := filepath.Join(opened.Path, f.name)
			if err := os.WriteFile(path, f.data, 0600); err != nil {
				t.Fatal(err)
			}
			sources, err := w.ListImportSources(ctx, project)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(sources, func(s ImportSource) bool { return s.Name == f.name })
			if (i >= 0) != available {
				t.Fatal("discovery and installed converter disagree")
			}
			encoded := base64.StdEncoding.EncodeToString(f.data)
			if !available {
				_, err := w.ImportDocumentBytes(ctx, "", f.name, encoded)
				if err == nil || !strings.Contains(err.Error(), "LibreOffice") {
					t.Fatal(err)
				}
				t.Skip("LibreOffice unavailable, checked missing dependency")
			}

			var (
				drop    model.Document
				picked  model.Document
				id      string
				dropErr error
				pickErr error
				projErr error
				wg      sync.WaitGroup
			)
			wg.Add(3)
			go func() {
				defer wg.Done()
				drop, dropErr = w.ImportDocumentBytes(ctx, "", f.name, encoded)
			}()
			go func() {
				defer wg.Done()
				picked, pickErr = w.ImportDocument(ctx, "", path, opened.Path)
			}()
			go func() {
				defer wg.Done()
				id, projErr = w.ImportProjectFile(ctx, project, sources[i].Key)
			}()
			wg.Wait()
			if dropErr != nil {
				t.Fatal(dropErr)
			}
			if pickErr != nil {
				t.Fatal(pickErr)
			}
			if projErr != nil {
				t.Fatal(projErr)
			}
			if id == picked.ID || id == drop.ID || picked.ID == drop.ID {
				t.Fatal("colliding imports overwrote a copy")
			}
			if _, err := w.RefreshVault(ctx); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{drop.ID, picked.ID, id} {
				doc, err := w.GetDocument(ctx, key)
				if err != nil {
					t.Fatal(err)
				}
				if ext == ".xls" || ext == ".ods" {
					book, err := w.GetWorkbook(ctx, key)
					if err != nil {
						t.Fatal(err)
					}
					sheets := book.Workbook.Sheets
					if doc.Kind != model.DocumentSpreadsheet || len(sheets) != 2 {
						t.Fatalf("expected two sheets, got %s with %d sheets", doc.Kind, len(sheets))
					}
					if len(sheets[0].Charts) != 1 || sheets[0].Cells["A3"] != "ދިވެހި" || sheets[0].Cells["C2"] != "=B2*2" || sheets[1].Name != "ދިވެހި" || !sheets[1].RTL {
						t.Fatalf("lost workbook content: cells=%v charts=%v second=%q RTL=%v", sheets[0].Cells, sheets[0].Charts, sheets[1].Name, sheets[1].RTL)
					}
				} else {
					_, deck, err := w.GetPresentation(ctx, key)
					if err != nil {
						t.Fatal(err)
					}
					if doc.Kind != model.DocumentPresentation || len(deck.Slides) != 1 || !strings.Contains(doc.Body, "Island field notes") || !strings.Contains(doc.Body, "At the waterline") || !strings.Contains(doc.Body, "ދިވެހި") {
						t.Fatalf("lost presentation: %s", doc.Body)
					}
					found := false
					for _, el := range deck.Slides[0].Elements {
						if strings.HasPrefix(el.Src, "assets/") && el.X > el.W {
							info, err := os.Stat(filepath.Join(opened.Path, el.Src))
							found = err == nil && info.Size() > 0
						}
					}
					if !found {
						t.Fatal("missing picture on the right")
					}
				}
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, f.data) {
				t.Fatal("source modified")
			}
		})
	}
}
