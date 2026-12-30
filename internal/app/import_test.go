package app

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func TestImportDocumentIntoVault(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var events []WorkspaceChangedEvent
	w := NewWorkspace(db, EventPublisher(func(event WorkspaceChangedEvent) { events = append(events, event) }))
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: opened.Workspace.ID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.ImportDocumentBytes(ctx, folder.ID, "../outside.md", ""); err == nil {
		t.Fatal("accepted traversal in the filename")
	}
	if _, err := w.ImportDocumentBytes(ctx, folder.ID, "broken.md", "@"); err == nil {
		t.Fatal("accepted malformed base64")
	}
	content := "---\ntitle: Draft\ntags: [internal]\nid: old-id\n---\n\n# Heading\n\nهذه جملة عربية واضحة"
	source := filepath.Join(t.TempDir(), "source.md")
	if err := os.WriteFile(source, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "symlink.md")
	if err := os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ImportDocument(ctx, folder.ID, link, opened.Path); err == nil {
		t.Fatal("accepted source symlink")
	}
	result, err := w.ImportDocument(ctx, folder.ID, source, opened.Path)
	if err != nil {
		t.Fatal(err)
	}
	if result.FolderID == nil || *result.FolderID != folder.ID || result.Title != "Draft" {
		t.Fatalf("unexpected document: %#v", result)
	}
	event := events[len(events)-1]
	if event.Operation != "import_document" || event.Versions[result.ID] != result.Version {
		t.Fatalf("unexpected event: %#v", event)
	}
	raw, err := os.ReadFile(filepath.Join(opened.Path, folder.Name, "Draft.edzet"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := vault.Parse("Draft.edzet", raw)
	if err != nil {
		t.Fatal(err)
	}
	if file.String("lang") != "ar" || file.String("dir") != "rtl" || file.String("id") != result.ID || !file.Has("tags") || file.Body != result.Body {
		t.Fatalf("unexpected .edzet contents: %s", raw)
	}
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatal(err)
	}
	if saved, err := w.GetDocument(ctx, result.ID); err != nil || saved.Body != result.Body || saved.Version != result.Version {
		t.Fatalf("SQLite and disk diverged: %#v, %v", saved, err)
	}
	duplicate, err := w.ImportDocumentBytes(ctx, folder.ID, "source.md", base64.StdEncoding.EncodeToString([]byte(content)))
	if err != nil || duplicate.ID == result.ID {
		t.Fatalf("duplicate import reused document ID: %#v, %v", duplicate, err)
	}
	if _, err := os.Stat(filepath.Join(opened.Path, folder.Name, "Draft 2.edzet")); err != nil {
		t.Fatal(err)
	}
}

func testDOCXAsset(t *testing.T) string {
	t.Helper()
	var docx bytes.Buffer
	archive := zip.NewWriter(&docx)
	for name, content := range map[string]string{
		"word/document.xml":            `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><w:body><w:p><w:r><w:drawing><a:blip r:embed="r1"/></w:drawing></w:r></w:p></w:body></w:document>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/photo.png"/></Relationships>`,
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := archive.Create("word/media/photo.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(entry, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(docx.Bytes())
}

func TestImportDOCXAssetsConfinedToVault(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	link := filepath.Join(opened.Path, "assets")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	data := testDOCXAsset(t)
	if _, err := w.ImportDocumentBytes(ctx, "", "Picture.docx", data); err == nil {
		t.Fatal("import wrote through vault assets symlink")
	}
	docs, err := w.ListDocuments(ctx, opened.Workspace.ID, nil)
	if err != nil || len(docs) != 0 {
		t.Fatalf("failed import reached SQLite: %v, %v", docs, err)
	}
	external, err := os.ReadDir(outside)
	if err != nil || len(external) != 0 {
		t.Fatalf("failed import wrote outside the vault: %v, %v", external, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	imported, err := w.ImportDocumentBytes(ctx, "", "Picture.docx", data)
	if err != nil {
		t.Fatal(err)
	}
	assets, err := os.ReadDir(link)
	if err != nil || len(assets) != 1 || !strings.Contains(imported.Body, "![photo](assets/"+assets[0].Name()+")") {
		t.Fatalf("successful import lost PNG link: %q, %v, %v", imported.Body, assets, err)
	}
}

func TestNewDocumentLanguageDefaults(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ title, body, lang, dir string }{
		{"Untitled", "", "en", "ltr"},
		{"ސިޓީ", "މިއީ ދިވެހިބަހުގެ ލިޔުމެއް", "dv", "rtl"},
	} {
		created, err := w.CreateDocument(ctx, model.Document{ProjectID: opened.Workspace.ID, Title: test.title, Kind: model.DocumentNote, Body: test.body})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(opened.Path, test.title+".edzet"))
		if err != nil {
			t.Fatal(err)
		}
		file, err := vault.Parse(test.title+".edzet", raw)
		if err != nil {
			t.Fatal(err)
		}
		if file.String("lang") != test.lang || file.String("dir") != test.dir {
			t.Fatalf("%s: unexpected language: %s", created.Title, raw)
		}
		// A saved direction stays as written when the content changes.
		created.Body = "English text now"
		if _, err := w.UpdateDocument(ctx, created, created.Version); err != nil {
			t.Fatal(err)
		}
		raw, err = os.ReadFile(filepath.Join(opened.Path, test.title+".edzet"))
		if err != nil {
			t.Fatal(err)
		}
		if file, err = vault.Parse(test.title+".edzet", raw); err != nil || file.String("dir") != test.dir {
			t.Fatalf("%s: direction changed on save: %s, %v", created.Title, raw, err)
		}
	}
}

func TestProjectImportSources(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	root := t.TempDir()
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	project := opened.Workspace.ID
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: project, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Drafts/data.CSV", "notes.md", "~$tmp.docx", ".private.txt", "ignored.bin", "deck.pps"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("name,value\na,1"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(filepath.Join(root, "notes.md"), filepath.Join(root, "link.md"))
	sources, err := w.ListImportSources(ctx, project)
	if err != nil || len(sources) != 2 {
		t.Fatalf("sources %v, %v", sources, err)
	}
	for _, src := range sources {
		if _, err := w.ImportProjectFile(ctx, "other", src.Key); err == nil {
			t.Fatal("accepted another project")
		}
		id, err := w.ImportProjectFile(ctx, project, src.Key)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := w.GetDocument(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if src.Name == "data.CSV" {
			if doc.Kind != model.DocumentSpreadsheet || doc.FolderID == nil || *doc.FolderID != folder.ID {
				t.Fatal("wrong workbook destination")
			}
		} else if src.Name != "notes.md" || doc.Kind != model.DocumentNote || doc.FolderID != nil {
			t.Fatal("wrong document destination")
		}
		path := filepath.Join(root, src.Folder, src.Name)
		if data, err := os.ReadFile(path); err != nil || string(data) != "name,value\na,1" {
			t.Fatal("source changed")
		}
		if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.ImportProjectFile(ctx, project, src.Key); err == nil {
			t.Fatal("accepted stale file")
		}
	}
	if _, err := w.ImportProjectFile(ctx, project, "../notes.md"); err == nil {
		t.Fatal("accepted traversal")
	}
}

func TestOfficeImportRoutes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, opened, _ := spreadsheetWorkspace(t)
	project := opened.Workspace.ID
	const dv = "ދިވެހި"
	deck := presentations.Deck{Settings: presentations.DefaultSettings("")}
	for _, title := range []string{dv, "English"} {
		slide := deck.NewSlide(presentations.LayoutTitleContent)
		slide.SetPlaceholder("title", title)
		deck.Slides = append(deck.Slides, slide)
	}
	deck.Slides[0].Elements = append(deck.Slides[0].Elements,
		presentations.Element{ID: "table", Type: presentations.ElementTable, X: 20, Y: 300, W: 340, H: 100, Table: [][]string{{"Label", "Value"}, {dv, "42"}}},
		presentations.Element{ID: "picture", Type: presentations.ElementImage, X: 500, Y: 300, W: 90, H: 90, Src: "assets/test.png"})
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pptx, err := presentations.PPTX("Test", deck, func(string) ([]byte, error) { return picture.Bytes(), nil })
	if err != nil {
		t.Fatal(err)
	}
	first, second := spreadsheets.NewSheet("First", false), spreadsheets.NewSheet("Second", false)
	first.Cells["A1"] = dv
	second.Cells["B2"] = "=1+2"
	var xlsx bytes.Buffer
	if err := spreadsheets.WriteXLSX(&xlsx, &spreadsheets.Workbook{Sheets: []*spreadsheets.Sheet{first, second}}); err != nil {
		t.Fatal(err)
	}
	docx, err := base64.StdEncoding.DecodeString(testDOCXAsset(t))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"test.docx": docx, "test.pptx": pptx, "test.xlsx": xlsx.Bytes(), "test.tsv": []byte("English\t" + dv), "test.csv": []byte("English," + dv), "test.txt": []byte(dv), "test.md": []byte("## " + dv), "test.html": []byte("<p>" + dv + "</p>")}
	for name, data := range files {
		if !slices.Contains(strings.Split(ImportFilter(), ";"), "*"+filepath.Ext(name)) {
			t.Fatalf("missing picker format %s", name)
		}
		if err := os.WriteFile(filepath.Join(opened.Path, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	sources, err := w.ListImportSources(ctx, project)
	if err != nil || len(sources) != len(files) {
		t.Fatalf("%v %v", sources, err)
	}
	for _, src := range sources {
		t.Run(src.Name, func(t *testing.T) {
			path := filepath.Join(opened.Path, src.Name)
			picked, err := w.ImportDocument(ctx, "", path, opened.Path)
			if err != nil {
				t.Fatal(err)
			}
			id, err := w.ImportProjectFile(ctx, project, src.Key)
			if err != nil || id == picked.ID {
				t.Fatalf("repeat import %s: %v", id, err)
			}
			for _, key := range []string{id, picked.ID} {
				doc, err := w.GetDocument(ctx, key)
				if err != nil {
					t.Fatal(err)
				}
				switch filepath.Ext(src.Name) {
				case ".pptx":
					_, got, err := w.GetPresentation(ctx, key)
					if err != nil || len(got.Slides) != 2 || presentations.SlideTitle(got.Slides[0]) != dv || presentations.SlideTitle(got.Slides[1]) != "English" {
						t.Fatalf("slide order: %v %v", got.Slides, err)
					}
					els := got.Slides[0].Elements
					if len(els) != 3 || els[1].Table[1][0] != dv || !strings.HasPrefix(els[2].Src, "assets/") {
						t.Fatalf("lost table or picture: %+v", els)
					}
					if data, err := os.ReadFile(filepath.Join(opened.Path, els[2].Src)); err != nil || !bytes.Equal(data, picture.Bytes()) {
						t.Fatal("picture changed")
					}
				case ".xlsx", ".tsv", ".csv":
					book, err := w.GetWorkbook(ctx, key)
					if err != nil {
						t.Fatal(err)
					}
					sheets := book.Workbook.Sheets
					if src.Name == "test.xlsx" {
						if len(sheets) != 2 || sheets[0].Name != "First" || sheets[0].Cells["A1"] != dv || sheets[1].Name != "Second" || sheets[1].Cells["B2"] != "=1+2" {
							t.Fatalf("lost sheets or formula: %+v", sheets)
						}
					} else if sheets[0].Cells["B1"] != dv {
						t.Fatal(sheets[0].Cells)
					}
				default:
					want := dv
					if src.Name == "test.docx" {
						want = "assets/"
					}
					if doc.Kind != model.DocumentNote || !strings.Contains(doc.Body, want) {
						t.Fatal(doc.Body)
					}
				}
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, files[src.Name]) {
				t.Fatal("source changed")
			}
		})
	}
	for _, ext := range []string{".ods", ".odp", ".xls", ".ppt", ".pptx", ".xlsx"} {
		if _, err := w.ImportDocumentBytes(ctx, "", "broken"+ext, "YQ=="); err == nil {
			t.Fatalf("accepted broken %s", ext)
		}
	}
	docs, err := w.ListDocuments(ctx, project, nil)
	if err != nil || len(docs) != 2*len(files) {
		t.Fatalf("expected only successful copies, got %d, %v", len(docs), err)
	}
}
