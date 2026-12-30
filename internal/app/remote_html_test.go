package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestRemoteHTML(t *testing.T) {
	t.Parallel()
	w, id := mediaWorkspace(t)
	folder, err := w.GetOpenFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(folder.Path, "assets")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 180, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 180; x++ {
			img.SetRGBA(x, y, color.RGBA{35, uint8(100 + x/2), 166, 255})
		}
	}
	var b bytes.Buffer
	if err = png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	b.WriteString("private trailing metadata")
	for name, data := range map[string][]byte{"blue sky.png": b.Bytes(), "wrong.jpg": b.Bytes(), "bad.png": []byte("<svg/>"), "bad.svg": []byte("<svg/>"), "../outside.png": b.Bytes()} {
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.Symlink(filepath.Join(folder.Path, "outside.png"), filepath.Join(dir, "link.png")); err != nil {
		t.Fatal(err)
	}
	css := "body{background:url(https://design.invalid)}"
	doc := model.Document{ProjectID: id, Kind: model.DocumentNote, HTMLCSS: &css, Body: `# Island journal

ދިވެހި ބަސް

A **quiet** afternoon with [a friend](https://secret.invalid).

- Reef
- Lagoon

| Place | Time |
| --- | --- |
| Beach | 12:00 |

![Sea](assets/blue%20sky.png)

![Missing image](assets/bad.png) ![Vector](assets/bad.svg) ![Mismatch](assets/wrong.jpg)
![Outside](assets/%2e%2e/outside.png) ![Local](file:///private/foo.png) ![Link](assets/link.png)
![External](https://secret.invalid/image.png) ![Inline](data:image/png;base64,AAAA)

<script>alert(1)</script>`}
	got, err := w.RenderRemoteHTML(t.Context(), folder.Path, doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Content-Security-Policy", "default-src 'none'", "<h1", "<strong>quiet</strong>", "ދިވެހި", `dir="rtl"`, "<table", "a friend", "Missing image", "data:image/png;base64,"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"<script", "href=", "secret.invalid", "design.invalid", "assets/", "file:///", "outside.png", "base64,AAAA", "<svg", "<iframe"} {
		if strings.Contains(got, bad) {
			t.Errorf("unsafe output %q", bad)
		}
	}
	if strings.Count(got, "<img ") != 1 {
		t.Fatal("expected one embedded image")
	}
	_, src, _ := strings.Cut(got, "data:image/png;base64,")
	encoded, _, _ := strings.Cut(src, `"`)
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || bytes.Contains(data, []byte("private")) {
		t.Fatal("invalid image or metadata leak")
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.RenderRemoteHTML(t.Context(), t.TempDir(), doc); err == nil {
		t.Fatal("wrong vault accepted")
	}
}
