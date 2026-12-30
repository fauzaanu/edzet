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

	"edzet/internal/model"
	"edzet/internal/testutil"
)

func TestWritingFormats(t *testing.T) {
	t.Parallel()
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentLetter, Title: "ސިޓީ & Letter",
		Body:   "ދިވެހި English (2026) <script>alert(1)</script>",
		Letter: &model.LetterMetadata{Variant: model.LetterOfficial, Sender: "މާލެ", Recipient: "Reader", Subject: "Test", Closing: "ޝުކުރިއްޔާ"},
	})
	html, err := Render(t.Context(), d, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{`lang="dv" dir="rtl"`, `dir="auto"`, `class="official"`, "--writing-font:", "var(--writing-font)", "MV Faseyha", "&lt;script&gt;", "ޝުކުރިއްޔާ", "English"} {
		if !bytes.Contains(html, []byte(term)) {
			t.Errorf("HTML missing %q", term)
		}
	}
	if bytes.Contains(html, []byte("<script>")) {
		t.Fatal("unescaped HTML")
	}
	md := Markdown(d)
	for _, term := range []string{"# ސިޓީ", "**From**", "މާލެ", "Reader", "English"} {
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
	// The package always has its content types, package and document
	// relationships, the main document, styles, settings, font table and
	// both property parts.
	if len(archive.File) != 9 {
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
		if part.Name == "word/styles.xml" && !bytes.Contains(data, []byte(`w:cs="Faruma"`)) {
			t.Errorf("DOCX styles miss the default Dhivehi font")
		}
		if part.Name == "word/document.xml" {
			for _, term := range []string{"<w:bidi/>", "<w:rtl/>", "ދިވެހި", "English", "&lt;script&gt;"} {
				if !bytes.Contains(data, []byte(term)) {
					t.Errorf("DOCX missing %q", term)
				}
			}
		}
	}
}

func TestStoryOrder(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("requires macOS WebKit")
	}
	testutil.RequireDesktopSession(t)
	const sentence = "ދިވެހި English 2026."
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentKindCustom, CustomTypeName: "Field Report", Title: "ސިޓީ", Body: richManuscript + "\n\n" + strings.Repeat(sentence+"\n\n", 90)})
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
		requireMarkup(t, string(text), []string{
			"Field Report", "English", "ދ", "Research", "removed", "Finished", "Ledger",
			"Code Sample & Text", "<script>literal sample</script>", "Highlighted sample",
		}, []string{
			"## Research", "~~removed~~", "[x] Finished", "| Translation |", "```go", "==Highlighted sample==",
		})
	}
}

func TestCustomContentTypeExport(t *testing.T) {
	t.Parallel()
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

const richManuscript = "# ދިވެހި\n\n## Research\n\n### Three\n\n#### Four\n\n##### Five\n\n###### Six\n\n" +
	"**އަކުރު** and _italic_ and ~~removed~~ and `inline<&`.  \nNext line.\n\n" +
	"==Highlighted sample== and ==**ދިވެހި** <span> & English==.\n" +
	"Code `==literal code==`, \\==escaped==, ===triple=== and ==unclosed.\n\n" +
	"---\n\n- [x] Finished\n- [ ] Pending\n  1. Nested\n  2. Ordered\n\n7. Restarted\n\n" +
	"> މިސާލު & English\n>\n> Quoted paragraph.\n\n" +
	"| ބަސް | Translation |\n| ---: | :--- |\n| ފޮތް | Ledger |\n\n" +
	"```go\nif x < y {\n\n\tfmt.Println(\"Code Sample & Text\")\n}\n```\n\n" +
	"[Source](https://example.com/?x=1&y=2) [Relative](/secret) [Blocked](javascript:alert%281%29)\n" +
	"![Image alt](https://example.com/private.png)\n\n<script>literal sample</script>"

func TestMarkdownManuscriptExports(t *testing.T) {
	t.Parallel()
	d := FromSnapshot(model.DocumentSnapshot{Title: "A *literal* title", Body: richManuscript})
	md, err := Render(t.Context(), d, model.ExportMarkdown)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(md, []byte(richManuscript)) || !bytes.Contains(md, []byte(`# A \*literal\* title`)) {
		t.Fatalf("Markdown source or title escaping changed: %s", md)
	}

	html, err := Render(t.Context(), d, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, string(html), []string{
		"<h1>ދިވެހި</h1>", "<h2>Research</h2>", "<h3>Three</h3>",
		"<h4>Four</h4>", "<h5>Five</h5>", "<h6>Six</h6>",
		"<strong>އަކުރު</strong>", "<em>italic</em>", "<del>removed</del>",
		"<mark>Highlighted sample</mark>", "<mark><strong>ދިވެހި</strong> &lt;span&gt; &amp; English</mark>",
		"<code>==literal code==</code>", "==escaped==", "===triple===", "==unclosed",
		"<code>inline&lt;&amp;</code>", "<br>", "<hr>", "<ul>", "<ol>",
		`<ol start="7">`, "<input", "checked", "Pending", "<blockquote>",
		"<table>", "text-align:right", "<td", "Ledger", `<pre dir="ltr"><code>if x &lt; y {`,
		"\n\n\tfmt.Println", `href="https://example.com/?x=1&amp;y=2"`,
		"Image alt", "&lt;script&gt;literal sample&lt;/script&gt;",
	}, []string{"<script>", "<span>", "<img", "javascript:", `href="/secret"`, "private.png", "<mark>literal code"})

	docx, err := Render(t.Context(), d, model.ExportDOCX)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range archive.File {
		payload := readWordPart(t, archive, part.Name)
		parser := xml.NewDecoder(strings.NewReader(payload))
		for {
			_, err := parser.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("invalid %s: %v", part.Name, err)
			}
		}
	}
	documentXML := readWordPart(t, archive, "word/document.xml")
	requireMarkup(t, documentXML, []string{
		"<w:bidi/>", "<w:rtl/>", `<w:pStyle w:val="Heading6"/>`, "<w:b/>", "<w:i/>", "<w:strike/>",
		"<w:numPr>", "☑ ", "☐ ", `<w:pStyle w:val="Quote"/>`, "<w:pBdr><w:bottom",
		"<w:tbl>", "<w:tblHeader/>", "Ledger", `<w:bidi w:val="0"/>`,
		`w:ascii="Courier New"`, "if x &lt; y", "<w:tab/>", "<w:br/>",
		"inline&lt;&amp;", "&lt;script&gt;literal sample&lt;/script&gt;", "<w:hyperlink",
		`<w:highlight w:val="yellow"/><w:lang w:val="en-US" w:bidi="dv-MV"/></w:rPr><w:t xml:space="preserve">Highlighted sample</w:t>`,
	}, []string{"**އަކުރު**", "~~removed~~", "<script>", "private.png", "==Highlighted sample=="})
	// Heading levels and the quote rule live in the named styles.
	requireMarkup(t, readWordPart(t, archive, "word/styles.xml"), []string{
		`<w:outlineLvl w:val="5"/>`, `w:styleId="Quote"`, `<w:pBdr><w:left`,
	}, nil)
	decoder := xml.NewDecoder(strings.NewReader(documentXML))
	var wordText strings.Builder
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if element, ok := token.(xml.StartElement); ok && element.Name.Local == "t" {
			var text string
			if err := decoder.DecodeElement(&text, &element); err != nil {
				t.Fatal(err)
			}
			wordText.WriteString(text)
		}
	}
	requireMarkup(t, wordText.String(), []string{"==literal code==", "==escaped==", "===triple===", "==unclosed"}, nil)
	requireMarkup(t, readWordPart(t, archive, "word/numbering.xml"), []string{
		`w:val="bullet"`, `w:val="decimal"`, `<w:startOverride w:val="7"/>`, `w:left="720"`,
	}, nil)
	requireMarkup(t, readWordPart(t, archive, "word/_rels/document.xml.rels"), []string{
		`Target="numbering.xml"`, `Target="https://example.com/?x=1&amp;y=2"`,
	}, []string{"javascript:", "/secret", "private.png"})
}

func readWordPart(t *testing.T, archive *zip.Reader, name string) string {
	t.Helper()
	part, err := archive.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Close()
	data, err := io.ReadAll(part)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func requireMarkup(t *testing.T, markup string, present, absent []string) {
	t.Helper()
	for _, term := range present {
		if !strings.Contains(markup, term) {
			t.Errorf("missing %q", term)
		}
	}
	for _, term := range absent {
		if strings.Contains(markup, term) {
			t.Errorf("unexpected %q", term)
		}
	}
}

func TestEnglishDocumentExportsLeftToRight(t *testing.T) {
	t.Parallel()
	d := FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentNote, Title: "Notes", Body: "Plain English text"})
	if d.Language != "en" || d.Direction != "ltr" {
		t.Fatalf("English document exported as %s/%s", d.Language, d.Direction)
	}
	d = FromSnapshot(model.DocumentSnapshot{Kind: model.DocumentNote, Title: "Notes", Body: "Mostly English with ދިވެހި"})
	if d.Language != "dv" || d.Direction != "rtl" {
		t.Fatalf("Dhivehi document exported as %s/%s", d.Language, d.Direction)
	}
}

func TestExplicitDocumentDirectionExports(t *testing.T) {
	t.Parallel()
	rtlEnglish := FromSnapshot(model.DocumentSnapshot{
		Kind:      model.DocumentNote,
		Title:     "Worksheet",
		Body:      "1. First item\n\n```go\nfmt.Println(1)\n```",
		Direction: model.DirectionRTL,
	})
	if rtlEnglish.Direction != "rtl" {
		t.Fatalf("expected rtl, got %q", rtlEnglish.Direction)
	}
	html, err := Render(t.Context(), rtlEnglish, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, string(html), []string{`lang="en" dir="rtl"`, "li { text-align: start; }", `<pre dir="ltr"><code>`}, []string{`<h1 dir="auto">`})

	ltrDhivehi := FromSnapshot(model.DocumentSnapshot{
		Kind:      model.DocumentNote,
		Title:     "ސިޓީ",
		Body:      "1. މުސްކުޅި\n   - ހ. މ",
		Direction: model.DirectionLTR,
	})
	if ltrDhivehi.Direction != "ltr" {
		t.Fatalf("expected ltr, got %q", ltrDhivehi.Direction)
	}
	html, err = Render(t.Context(), ltrDhivehi, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, string(html), []string{`lang="dv" dir="ltr"`}, []string{`dir="rtl"`})

	docx, err := Render(t.Context(), ltrDhivehi, model.ExportDOCX)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	numberingXML := readWordPart(t, archive, "word/numbering.xml")
	requireMarkup(t, numberingXML, []string{`w:lvlJc w:val="left"`, `w:left="720"`}, []string{`w:lvlJc w:val="right"`})
	documentXML := readWordPart(t, archive, "word/document.xml")
	// An explicitly LTR document writes no RTL paragraph, even for Thaana text.
	requireMarkup(t, documentXML, []string{`<w:rtl/>`}, []string{`<w:bidiVisual/>`, `<w:bidi/>`})
}

func TestTypographyExports(t *testing.T) {
	t.Parallel()
	// Automatic defaults.
	auto := Typography{}
	wantAuto := `"Source Serif 4", system-ui, -apple-system, "Segoe UI", "Faruma", "MV Faseyha", "Noto Sans Thaana", sans-serif`
	if got := auto.Stack(); got != wantAuto {
		t.Fatalf("auto.Stack() = %q, want %q", got, wantAuto)
	}

	// Custom Dhivehi & English fonts (including XML special char "&").
	d := FromSnapshot(model.DocumentSnapshot{
		Kind:  model.DocumentNote,
		Title: "Typography Test",
		Body:  "ދިވެހި English `code`",
	})
	d.Typography = Typography{
		Dhivehi: "A_Waheed",
		English: "Inter & Serif",
	}
	wantCustom := `"Inter & Serif", system-ui, -apple-system, "Segoe UI", "A_Waheed", sans-serif`
	if got := d.Typography.Stack(); got != wantCustom {
		t.Fatalf("custom.Stack() = %q, want %q", got, wantCustom)
	}

	html, err := Render(t.Context(), d, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, string(html), []string{
		`--writing-font: "Inter & Serif", system-ui, -apple-system, "Segoe UI", "A_Waheed", sans-serif;`,
		`font-family: var(--writing-font);`,
	}, []string{"Edzet MV Faseyha"})

	docx, err := Render(t.Context(), d, model.ExportDOCX)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	// The writing fonts are the document defaults; code runs switch the Latin
	// slot. Word output takes font names through the one shared font-family
	// rule, which refuses "&", so the document profile supplies the Latin fallback.
	requireMarkup(t, readWordPart(t, archive, "word/styles.xml"), []string{`<w:rFonts w:ascii="Source Serif 4" w:hAnsi="Source Serif 4" w:eastAsia="Source Serif 4" w:cs="A_Waheed"/>`}, []string{"Inter &amp; Serif"})
	d.Typography.English = "Inter Serif"
	docx, err = Render(t.Context(), d, model.ExportDOCX)
	if err != nil {
		t.Fatal(err)
	}
	archive, err = zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, readWordPart(t, archive, "word/styles.xml"), []string{
		`w:ascii="Inter Serif" w:hAnsi="Inter Serif" w:eastAsia="Inter Serif" w:cs="A_Waheed"`,
	}, nil)
	requireMarkup(t, readWordPart(t, archive, "word/document.xml"), []string{`w:ascii="Courier New"`}, nil)
}
