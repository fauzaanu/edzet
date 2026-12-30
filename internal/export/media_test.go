package export

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/testutil"
	"edzet/internal/vault"
)

func TestVaultMediaExport(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	disk, err := vault.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()

	var raster bytes.Buffer
	photo := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			photo.Set(x, y, color.RGBA{R: uint8(x * 6), G: uint8(y * 12), B: 100, A: 255})
		}
	}
	if err := png.Encode(&raster, photo); err != nil {
		t.Fatal(err)
	}

	files := map[string][]byte{
		"photo (1).png": raster.Bytes(), "large.png": raster.Bytes(),
		"sketch.svg": []byte("<svg></svg>"), "forged.png": []byte("<script></script>"),
	}
	for name, data := range files {
		if err := disk.Write(name, data, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Truncate(filepath.Join(root, "large.png"), maxEmbeddedImage+1); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private.png")
	if err := os.WriteFile(outside, raster.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.png")); err != nil {
		t.Fatal(err)
	}
	body := `![Photo](./photo%20%281%29.png)

![](assets/clip.mp4)

![Recording](assets/voice.mp3)

![Remote](https://example.invalid/no.png)

![Traversal](%2e%2e/private.png)

![](sketch.svg) ![](linked.png) ![](large.png) ![](forged.png)

| Column |
| --- |
| Value |`
	d := FromSnapshot(model.DocumentSnapshot{Title: "ފޮޓޯ Media", Body: body})
	d.Media = disk
	data, err := HTML(d)
	if err != nil {
		t.Fatal(err)
	}
	markup := string(data)
	requireMarkup(t, markup,
		[]string{`src="data:image/png;base64,`, `alt="Photo"`, "clip.mp4", "Recording (voice.mp3)", "Remote",
			"Traversal", "sketch.svg", "linked.png", "large.png", "forged.png", "<table>"},
		[]string{"example.invalid", "private.png", "data:image/svg+xml", "<script>", "<video", "<audio"})
	if strings.Count(markup, `class="vault-image"`) != 1 {
		t.Fatal("expected exactly one bounded raster image")
	}

	docx, err := DOCX(d)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	document, err := pkg.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	xml, err := io.ReadAll(document)
	document.Close()
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, string(xml), []string{"clip.mp4", "Recording (voice.mp3)", "Remote"}, []string{"example.invalid", "private.png"})

	if runtime.GOOS == "darwin" {
		t.Run("pdf", func(t *testing.T) {
			testutil.RequireDesktopSession(t)
			pdf, err := Render(t.Context(), d, model.ExportPDF)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(pdf, []byte("/Subtype /Image")) {
				t.Fatal("WebKit PDF is missing the embedded image")
			}
		})
	}
}

func testPNG(t testing.TB, width, height int) []byte {
	t.Helper()
	var raster bytes.Buffer
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 13), B: uint8(x ^ y), A: 255})
		}
	}
	if err := png.Encode(&raster, picture); err != nil {
		t.Fatal(err)
	}
	return raster.Bytes()
}

func TestRepeatedImageIsEncodedOnceAndStaysCapped(t *testing.T) {
	t.Parallel()
	disk, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	photo := testPNG(t, 40, 20)
	if err := disk.Write("photo.png", photo, true); err != nil {
		t.Fatal(err)
	}

	media := &embeddedMedia{disk: disk, remaining: maxEmbeddedMedia}
	kind, ok := vault.MediaPath("photo.png")
	if !ok {
		t.Fatal("photo.png is not vault media")
	}
	first := media.image("photo.png", kind)
	if want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(photo); first != want {
		t.Fatal("embedded image is not the exact file as a data URI")
	}
	for range 3 {
		if media.image("photo.png", kind) != first {
			t.Fatal("a repeated image was embedded differently")
		}
	}
	if media.remaining != maxEmbeddedMedia-4*len(photo) {
		t.Fatalf("budget charged %d bytes for four uses of a %d byte image", maxEmbeddedMedia-media.remaining, len(photo))
	}

	// A repeated image cannot grow the output past the budget.
	tight := &embeddedMedia{disk: disk, remaining: 2 * len(photo)}
	rendered, err := markdownHTML(newManuscriptRenderer(tight), "![One](photo.png)\n\n![Two](./photo.png)\n\n![Three](photo.png)")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(rendered), `class="vault-image" src="data:image/png;base64,`) != 2 || tight.remaining != 0 {
		t.Fatalf("repeated image: %d embedded, %d bytes left", strings.Count(string(rendered), `class="vault-image"`), tight.remaining)
	}
	requireMarkup(t, string(rendered), []string{`alt="One"`, `alt="Two"`, "media-caption"}, nil)

	// The caps still hold: a second image over the remaining budget is captioned.
	if err := disk.Write("other.png", testPNG(t, 41, 20), true); err != nil {
		t.Fatal(err)
	}
	rendered, err = markdownHTML(newManuscriptRenderer(&embeddedMedia{disk: disk, remaining: len(photo)}),
		"![One](photo.png)\n\n![Other](other.png)\n\n![Other](other.png)")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(rendered), `class="vault-image"`) != 1 || strings.Count(string(rendered), "media-caption") != 2 {
		t.Fatalf("total cap not kept: %s", rendered[:min(len(rendered), 200)])
	}
}

// The renderer built per export must render exactly like the full engine.
func TestExportRendererMatchesTheMarkdownEngine(t *testing.T) {
	t.Parallel()
	body := "# Heading\n\nText with **bold**, ~~struck~~, ==marked==, `code` and a hard\nwrap. ދިވެހި ލިޔުން\n\n" +
		"- [x] done\n- [ ] todo\n\n1. one\n2. two\n\n| A | B |\n| :-- | --: |\n| 1 | 2 |\n\n> quote\n\n```go\nfmt.Println(\"<x>\")\n```\n\n" +
		"<div>raw</div>\n\n[link](https://example.com) <https://example.org> www.example.net [bad](javascript:alert(1))\n\n" +
		"![Remote](https://example.invalid/a.png) ![Local](photo.png)\n\n---\n"
	want, err := markdownHTML(manuscriptMarkdown.Renderer(), body)
	if err != nil {
		t.Fatal(err)
	}
	got, err := markdownHTML(newManuscriptRenderer(nil), body)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("per-export renderer differs from the engine:\n%s\n---\n%s", got, want)
	}
	requireMarkup(t, string(got), []string{"<table>", "<del>struck</del>", "<mark>marked</mark>", `type="checkbox"`, "<br>"},
		[]string{"<div>", "javascript:", "example.invalid"})
}

func BenchmarkHTMLWithMedia(b *testing.B) {
	disk, err := vault.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer disk.Close()
	if err := disk.Write("photo.png", testPNG(b, 400, 300), true); err != nil {
		b.Fatal(err)
	}
	var body strings.Builder
	for i := range 8 {
		body.WriteString("Paragraph ")
		body.WriteString(strings.Repeat("word ", 40))
		body.WriteString("\n\n![Photo](photo.png)\n\n")
		_ = i
	}
	d := FromSnapshot(model.DocumentSnapshot{Title: "Media", Body: body.String()})
	d.Media = disk
	b.ReportAllocs()
	for b.Loop() {
		if _, err := HTML(d); err != nil {
			b.Fatal(err)
		}
	}
}
