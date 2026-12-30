package export

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/vault"
)

func TestXSParity(t *testing.T) {
	t.Parallel()
	ref := func(s string) string {
		stripped := strings.Map(func(r rune) rune {
			if r == 0x9 || r == 0xA || r == 0xD || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF {
				return r
			}
			return -1
		}, s)
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(stripped))
		return b.String()
	}
	inputs := []string{
		"",
		"Hello, world!",
		"ދިވެހި ބަހުން ލިޔެފައިވާ ލިޔުމެއް",
		`<tag attr="a&b" single='c'>`,
		"line1\nline2\tcol\rret",
		"ctrl:\x00\x01\x07\x0b\x0c\x1fend",
		"badutf8:\xff\xfevalid",
		"nonchar:\ufffe\uffffok",
		"emoji: 😀 and Thaana: އައިޝަތު & <test>",
	}
	for _, in := range inputs {
		got := xs(in)
		want := ref(in)
		if got != want {
			t.Errorf("xs(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConcurrentDOCXPageSizesNoRace(t *testing.T) {
	t.Parallel()
	doc := Document{
		Title:   "Concurrent Sections",
		Dialect: 2,
		Source:  ":::section {size=A4 orientation=landscape}\nHello\n:::\n\n:::section {size=Letter}\nWorld\n:::\n",
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := DOCX(doc)
			if err != nil {
				t.Errorf("DOCX failed: %v", err)
			}
			if len(data) == 0 {
				t.Errorf("DOCX empty")
			}
		}()
	}
	wg.Wait()
}

func TestRemoteSlideHTMLSharedAssetBudget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Create a ~1 MiB valid PNG (small 10x10 PNG padded with trailing tEXt chunk or uncompressed RGBA PNG)
	// Use a 600x600 noisy image so PNG size is >800 KiB; 50 slides * 800 KiB = 40 MiB > 32 MiB if double-charged!
	img := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 600; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*37 + y*17) ^ (x * y)),
				G: uint8((x*13 + y*53) ^ (x + y)),
				B: uint8((x*29 + y*41) ^ (x - y)),
				A: 255,
			})
		}
	}
	var pngBuf bytes.Buffer
	enc := &png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if pngBuf.Len() < 800<<10 {
		t.Fatalf("expected >800 KiB PNG, got %d bytes", pngBuf.Len())
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "logo.png"), pngBuf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	disk, err := vault.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()

	deck := presentations.Deck{Settings: presentations.DefaultSettings(presentations.Size16x9)}
	for i := 0; i < 50; i++ {
		s := deck.NewSlide(presentations.LayoutBlank)
		s.Elements = []presentations.Element{
			{ID: fmt.Sprintf("img-%d", i), Type: presentations.ElementImage, Src: "assets/logo.png", X: 20, Y: 20, W: 120, H: 120},
		}
		deck.Slides = append(deck.Slides, s)
	}
	markup, err := remoteSlideHTML(context.Background(), deck, disk)
	if err != nil {
		t.Fatalf("remoteSlideHTML failed on 50-slide shared asset deck: %v", err)
	}
	if len(markup) == 0 {
		t.Fatal("expected non-empty slide HTML")
	}
}

func makeRichBenchDoc(paragraphs int) Document {
	var b strings.Builder
	b.WriteString("# Document Title — ދިވެހި ލިޔުން\n\n")
	for i := 0; i < paragraphs; i++ {
		fmt.Fprintf(&b, "Paragraph %d with **bold**, *italic*, [accent]{color=#0055aa}, and Dhivehi text ދިވެހި ބަސް %d.\n\n", i+1, i+1)
	}
	return Document{
		Title:   "Benchmark Document",
		Dialect: 2,
		Source:  b.String(),
		Layout: map[string]any{
			"dialect": 2,
			"headers": map[string]any{"default": map[string]any{"start": "Ref: {{ref}}"}},
			"footers": map[string]any{"default": map[string]any{"end": "Page {page}"}},
		},
	}
}

func BenchmarkDOCXExport_500Paragraphs(b *testing.B) {
	doc := makeRichBenchDoc(500)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, err := DOCX(doc)
		if err != nil || len(data) == 0 {
			b.Fatalf("DOCX failed: %v", err)
		}
	}
}

func BenchmarkRenderMergedZIP_DOCX_50Records(b *testing.B) {
	doc := makeRichBenchDoc(20)
	doc.Source = "# Notice for {{name}}\n\n" + doc.Source
	records := make([]MergedRecordInput, 50)
	for i := range records {
		records[i] = MergedRecordInput{
			Filename: fmt.Sprintf("rec-%03d.docx", i+1),
			Title:    fmt.Sprintf("Notice %d", i+1),
			Values:   map[string]string{"name": fmt.Sprintf("Client %d", i+1), "ref": fmt.Sprintf("R-%03d", i+1)},
		}
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, _, err := RenderMergedZIP(ctx, doc, records, model.ExportDOCX, "", nil)
		if err != nil || len(data) == 0 {
			b.Fatalf("RenderMergedZIP DOCX failed: %v", err)
		}
	}
}

func BenchmarkRenderMergedZIP_HTML_50Records(b *testing.B) {
	doc := makeRichBenchDoc(20)
	doc.Source = "# Notice for {{name}}\n\n" + doc.Source
	records := make([]MergedRecordInput, 50)
	for i := range records {
		records[i] = MergedRecordInput{
			Filename: fmt.Sprintf("rec-%03d.html", i+1),
			Title:    fmt.Sprintf("Notice %d", i+1),
			Values:   map[string]string{"name": fmt.Sprintf("Client %d", i+1), "ref": fmt.Sprintf("R-%03d", i+1)},
		}
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, _, err := RenderMergedZIP(ctx, doc, records, model.ExportHTML, "", nil)
		if err != nil || len(data) == 0 {
			b.Fatalf("RenderMergedZIP HTML failed: %v", err)
		}
	}
}

func BenchmarkRenderMergedCombinedHTML_50Records(b *testing.B) {
	doc := makeRichBenchDoc(20)
	doc.Source = "# Notice for {{name}}\n\n" + doc.Source
	records := make([]MergedRecordInput, 50)
	for i := range records {
		records[i] = MergedRecordInput{
			Filename: fmt.Sprintf("rec-%03d.html", i+1),
			Title:    fmt.Sprintf("Notice %d", i+1),
			Values:   map[string]string{"name": fmt.Sprintf("Client %d", i+1), "ref": fmt.Sprintf("R-%03d", i+1)},
		}
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, _, err := RenderMergedCombined(ctx, doc, records, model.ExportHTML, "")
		if err != nil || len(data) == 0 {
			b.Fatalf("RenderMergedCombined HTML failed: %v", err)
		}
	}
}
