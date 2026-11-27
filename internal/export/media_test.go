package export

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"fusedocs/internal/model"
	"fusedocs/internal/vault"
)

func TestVaultMediaExport(t *testing.T) {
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
		pdf, err := Render(t.Context(), d, model.ExportPDF)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(pdf, []byte("/Subtype /Image")) {
			t.Fatal("WebKit PDF is missing the embedded image")
		}
	}
}
