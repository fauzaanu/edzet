package convert

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/export"
)

type fixturePart struct {
	name string
	body []byte
	mode os.FileMode
}

func zipped(t *testing.T, parts ...fixturePart) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, part := range parts {
		header := &zip.FileHeader{Name: part.name, Method: zip.Deflate}
		if part.mode != 0 {
			header.SetMode(part.mode)
		}
		entry, err := archive.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(part.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func part(name, body string) fixturePart { return fixturePart{name: name, body: []byte(body)} }

func assertContains(t *testing.T, text string, expected ...string) {
	t.Helper()
	for _, want := range expected {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in:\n%s", want, text)
		}
	}
}

func TestDOCXFromEdzetExport(t *testing.T) {
	t.Parallel()
	d := export.Document{Title: "Edzet export", Blocks: []export.Block{{Text: "## Chapter\n\n**bold** *italic* ~~old~~ ==marked==\n\n3. Outer\n   - Nested\n\n| A | B |\n| --- | --- |\n| X | Y |\n\n[Safe](https://example.com)"}}}
	data, err := export.DOCX(d)
	if err != nil {
		t.Fatal(err)
	}
	file, err := Document(t.Context(), "roundtrip.docx", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if file.String("title") != d.Title {
		t.Fatalf("DOCX title: %q", file.String("title"))
	}
	assertContains(t, file.Body, "# Edzet export", "## Chapter", "**bold**", "*italic*", "~~old~~", "==marked==",
		"3. Outer\n   - Nested", "| A | B |\n| --- | --- |\n| X | Y |", "[Safe](<https://example.com>)")
}

func TestDOCXNumberingAndRaster(t *testing.T) {
	t.Parallel()
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	doc := `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><w:body>
<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:t>My title</w:t></w:r></w:p>
<w:p><w:pPr><w:pStyle w:val="Heading6"/></w:pPr><w:r><w:t>Deep</w:t></w:r></w:p>
<w:p><w:r><w:rPr><w:b/><w:i/><w:highlight w:val="yellow"/></w:rPr><w:t>three</w:t></w:r><w:r><w:rPr><w:b w:val="0"/></w:rPr><w:t> plain</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="2"/></w:numPr></w:pPr><w:r><w:t>First</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="2"/></w:numPr></w:pPr><w:r><w:t>Sub</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="2"/></w:numPr></w:pPr><w:r><w:t>Next</w:t></w:r></w:p>
<w:p><w:r><w:drawing><wp:inline><wp:docPr descr="A picture"/><a:blip r:embed="img"/></wp:inline></w:drawing></w:r></w:p>
<w:p><w:r><w:drawing><wp:inline><a:blip r:embed="img"/></wp:inline></w:drawing></w:r></w:p>
<w:p><w:hyperlink r:id="unsafe"><w:r><w:t>Skip link</w:t></w:r></w:hyperlink></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Header</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>A | B</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
</w:body></w:document>`
	rels := `<Relationships><Relationship Id="img" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/photo.png"/><Relationship Id="unsafe" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="javascript:bad()"/></Relationships>`
	numbering := `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:abstractNum w:abstractNumId="3"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum><w:num w:numId="2"><w:abstractNumId w:val="3"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="8"/></w:lvlOverride></w:num></w:numbering>`
	saves := 0
	data := zipped(t, part("word/document.xml", doc), part("word/_rels/document.xml.rels", rels),
		part("word/numbering.xml", numbering), fixturePart{name: "word/media/photo.png", body: raster.Bytes()})
	file, err := Document(t.Context(), "sample.docx", data, func(name string, data []byte) (string, error) {
		saves++
		if name != "photo.png" || !bytes.Equal(data, raster.Bytes()) {
			t.Fatalf("unexpected raster: %q (%d bytes)", name, len(data))
		}
		return "assets/sample (1).png", nil
	})
	if err != nil || saves != 1 {
		t.Fatalf("DOCX conversion: saves=%d err=%v", saves, err)
	}
	assertContains(t, file.Body, "# My title", "###### Deep", "==***three***== plain", "8. First\n   - Sub\n9. Next",
		"![A picture](assets/sample%20%281%29.png)", "| Header |\n| --- |\n| A \\| B |", "Skip link")
	if strings.Contains(file.Body, "javascript") {
		t.Fatalf("unsafe link survived: %s", file.Body)
	}
}

func TestHTML(t *testing.T) {
	t.Parallel()
	data := []byte(`<!doctype html><title>ignore me</title><h1>Title &amp; test</h1><p>Hello<br>there. <b>Bold</b> <em>Italic</em> <del>Old</del> <mark>Marked</mark> <code>a&lt;b</code></p>
	<ol start="3"><li>First<ul><li>Nested</li></ul></li><li>Second</li></ol>
	<blockquote><p>Quote</p></blockquote><hr><pre><code>&lt;body&gt;
  code</code></pre>
	<table><thead><tr><th>A</th><th>B</th></tr></thead><tbody><tr><td>X</td><td>Y</td></tr></tbody></table>
	<p><a href="https://example.org/a?q=a%20b">Web</a> <a href="mailto:test@example.org">Mail</a> <a href="javascript:bad()">Unsafe</a> <a href="file:///private/demo">Local</a></p>
	<script>omit_script</script><style>omit_style</style><iframe>omit_frame</iframe><noscript>omit_noscript</noscript>`)
	file, err := Document(t.Context(), "sample.html", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, file.Body, "# Title &amp; test", "Hello  \nthere.", "**Bold**", "*Italic*", "~~Old~~", "==Marked==", "`a<b`",
		"3. First", "   - Nested", "4. Second", "> Quote", "\n---\n", "<body>\n  code",
		"| A | B |\n| --- | --- |\n| X | Y |", "[Web](<https://example.org/a?q=a%20b>)", "[Mail](<mailto:test@example.org>)", "Unsafe Local")
	for _, forbidden := range []string{"omit_", "ignore me", "javascript", "file://"} {
		if strings.Contains(file.Body, forbidden) {
			t.Errorf("unexpected HTML content %q in %s", forbidden, file.Body)
		}
	}
}

func TestHTMLLegacyEncoding(t *testing.T) {
	t.Parallel()
	data := []byte("<meta charset=windows-1252><h1>Caf\xe9</h1><p>Fran\xe7ais</p>")
	file, err := Document(t.Context(), "legacy.htm", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, file.Body, "# Café", "Français")
}

func TestTextMetadata(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, input, title, lang, dir string }{
		{"meta.md", "\xef\xbb\xbf---\r\ntitle: Existing\r\ntags: [one, two]\r\n---\r\n\r\n# Heading\r\n\r\nމިއީ ދިވެހިބަހުގެ ލިޔުމެއް", "Existing", "dv", "rtl"},
		{"header.markdown", "# Heading\n\nهذه جملة عربية واضحة", "Heading", "ar", "rtl"},
		{"note.txt", "Only plain English.", "note", "en", "ltr"},
		{"unicode.txt", "\xff\xfeH\x00i\x00", "unicode", "en", "ltr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := Document(t.Context(), tc.name, []byte(tc.input), nil)
			if err != nil {
				t.Fatal(err)
			}
			if file.String("title") != tc.title || file.String("lang") != tc.lang || file.String("dir") != tc.dir {
				t.Fatalf("title=%q lang=%q dir=%q", file.String("title"), file.String("lang"), file.String("dir"))
			}
			if tc.name == "meta.md" {
				var tags []string
				if _, err := file.Decode("tags", &tags); err != nil || strings.Join(tags, ",") != "one,two" {
					t.Fatalf("frontmatter lost: %v %v", tags, err)
				}
			}
			if tc.name == "unicode.txt" && file.Body != "Hi" {
				t.Fatalf("UTF-16 body: %q", file.Body)
			}
		})
	}
}

func TestRejectInvalidDocuments(t *testing.T) {
	t.Parallel()
	bigZIP := zipped(t, fixturePart{name: "oversize", body: make([]byte, maxArchiveBytes+1)})
	many := make([]fixturePart, maxArchiveEntries+1)
	for i := range many {
		many[i] = part(fmt.Sprintf("part%d", i), "")
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"bad.md", []byte("---\ntags: [\n---\n")},
		{"bad.txt", []byte{0xff}},
		{"../escape.txt", []byte("text")},
		{"big.txt", make([]byte, MaxSourceBytes+1)},
		{"bad.pdf", []byte("malformed")},
		{"broken.docx", []byte("not a zip")},
		{"xml.docx", zipped(t, part("word/document.xml", "<document><body></document>"))},
		{"duplicate.docx", zipped(t, part("word/document.xml", "<document/>"), part("word/document.xml", "<document/>"))},
		{"traversal.docx", zipped(t, part("../../outside", ""))},
		{"symlink.docx", zipped(t, fixturePart{name: "word/document.xml", mode: os.ModeSymlink | 0777, body: []byte("/outside")})},
		{"bomb.docx", bigZIP},
		{"entries.docx", zipped(t, many...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Document(t.Context(), tc.name, tc.data, nil); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
}

func TestNativeLegacyDocument(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("requires macOS textutil")
	}
	// A minimal RTF fixture and a Word 97 compound file produced by textutil.
	rtf := []byte(`{\rtf1\ansi First paragraph.\par\b Bold\b0  legacy document.}`)
	for _, ext := range []string{".rtf", ".doc", ".odt", ".webarchive"} {
		t.Run(ext, func(t *testing.T) {
			data := rtf
			if ext != ".rtf" {
				data = nativeFixture(t, ext, rtf)
			}
			name := "legacy" + ext
			file, err := Document(t.Context(), name, data, nil)
			if err != nil {
				t.Fatal(err)
			}
			assertContains(t, file.Body, "First paragraph.", "**Bold** legacy document.")
		})
	}
}

func nativeFixture(t *testing.T, extension string, content []byte) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/usr/bin/textutil", "-convert", extension[1:], "-stdin", "-stdout", "-format", "rtf")
	cmd.Stdin = bytes.NewReader(content)
	data, err := cmd.Output()
	if err != nil || len(data) == 0 {
		t.Fatalf("create %s fixture: %v", extension, err)
	}
	return data
}

func TestLargeOfficeSource(t *testing.T) {
	t.Parallel()
	// A stored media entry pushes a small text document above the old 16 MiB limit.
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for name, data := range map[string][]byte{
		"word/document.xml":     []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Large file</w:t></w:r></w:p></w:body></w:document>`),
		"word/media/unused.bin": make([]byte, MaxSourceBytes),
	} {
		f, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := Document(t.Context(), "large.docx", buf.Bytes(), nil)
	if err != nil || !strings.Contains(file.Body, "Large file") {
		t.Fatalf("large DOCX: %q %v", file.Body, err)
	}
}
