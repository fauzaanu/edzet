package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dives/internal/model"
)

func TestWritingFormats(t *testing.T) {
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentLetter, Title: "ސިޓީ & Letter",
		Body:   "ދިވެހި English (2026) <script>alert(1)</script>",
		Letter: &model.LetterMetadata{Variant: model.LetterOfficial, Sender: "މާލެ", Recipient: "Reader", Subject: "Test", Closing: "ޝުކުރިއްޔާ"},
	})
	html, err := Render(t.Context(), d, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{`lang="dv" dir="rtl"`, `dir="auto"`, `class="official"`, "MV Faseyha", "&lt;script&gt;", "ޝުކުރިއްޔާ", "English"} {
		if !bytes.Contains(html, []byte(term)) {
			t.Errorf("HTML missing %q", term)
		}
	}
	if bytes.Contains(html, []byte("<script>")) {
		t.Fatal("unescaped HTML")
	}
	md := Markdown(d)
	for _, term := range []string{"# ސިޓީ", "**ފޮނުވާ ފަރާތް**", "މާލެ", "Reader", "English"} {
		if !bytes.Contains(md, []byte(term)) {
			t.Errorf("Markdown missing %q", term)
		}
	}
	docx, err := Render(t.Context(), d, model.ExportDOCX)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 3 {
		t.Fatalf("unexpected DOCX parts: %d", len(archive.File))
	}
	for _, part := range archive.File {
		input, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(input)
		input.Close()
		if err != nil {
			t.Fatal(err)
		}
		parser := xml.NewDecoder(bytes.NewReader(data))
		for {
			_, err := parser.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("invalid %s: %v", part.Name, err)
			}
		}
		if part.Name == "word/document.xml" {
			for _, term := range []string{"<w:bidi/>", "<w:rtl/>", `w:cs="MV Faseyha"`, "ދިވެހި", "English", "&lt;script&gt;"} {
				if !bytes.Contains(data, []byte(term)) {
					t.Errorf("DOCX missing %q", term)
				}
			}
		}
	}
}

func TestStoryOrder(t *testing.T) {
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentStory, Title: "ވާހަކަ",
		Outline:  &model.StoryOutline{Plot: "The plot", Outline: "The outline"},
		Sections: []model.Section{{Title: "First chapter", Body: "ދިވެހި"}, {Title: "Second chapter", Body: "English"}},
	})
	md := string(Markdown(d))
	previous := -1
	for _, term := range []string{"The plot", "The outline", "## First chapter", "## Second chapter"} {
		position := strings.Index(md, term)
		if position <= previous {
			t.Fatalf("missing or out-of-order section %q", term)
		}
		previous = position
	}
}

func TestNativePDF(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("requires macOS WebKit")
	}
	const sentence = "ދިވެހި English 2026."
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentKindCustom, CustomTypeName: "Field Report", Title: "ސިޓީ", Body: strings.Repeat(sentence+"\n\n", 90)})
	data, err := Render(t.Context(), d, model.ExportPDF)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 1000 || !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data, []byte("/ToUnicode")) {
		t.Fatal("PDF is missing pages or searchable font mappings")
	}
	if bytes.Count(data, []byte("/Type /Page ")) < 2 {
		t.Fatal("expected multiple PDF pages")
	}
	if extractor, err := exec.LookPath("pdftotext"); err == nil {
		path := filepath.Join(t.TempDir(), "document.pdf")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		text, err := exec.CommandContext(t.Context(), extractor, path, "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(text, []byte("Field Report")) || !bytes.Contains(text, []byte("English")) || !bytes.Contains(text, []byte("ދ")) {
			t.Fatalf("selectable English and Thaana expected, extracted %.100q", text)
		}
	}
}

func TestCustomContentTypeExport(t *testing.T) {
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentKindCustom, CustomTypeName: "Reports & Reviews", Body: "ދިވެހި"})
	for _, test := range []struct {
		format model.ExportFormat
		label  string
	}{
		{model.ExportMarkdown, `Reports \& Reviews`},
		{model.ExportHTML, "Reports &amp; Reviews"},
		{model.ExportDOCX, "Reports &amp; Reviews"},
	} {
		t.Run(string(test.format), func(t *testing.T) {
			data, err := Render(t.Context(), d, test.format)
			if err != nil {
				t.Fatal(err)
			}
			if test.format == model.ExportDOCX {
				archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil {
					t.Fatal(err)
				}
				document, err := archive.Open("word/document.xml")
				if err != nil {
					t.Fatal(err)
				}
				defer document.Close()
				data, err = io.ReadAll(document)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Contains(data, []byte(test.label)) || !bytes.Contains(data, []byte("ދިވެހި")) {
				t.Fatalf("export missing type name or body")
			}
		})
	}
}
