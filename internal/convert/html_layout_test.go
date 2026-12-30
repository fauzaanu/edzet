package convert

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"edzet/internal/docmodel"
)

func TestHTMLEmbeddedImages(t *testing.T) {
	t.Parallel()
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raster.Bytes())
	data := []byte(`<p dir="rtl">ދިވެހި<img src="` + src + `" alt="photo" style="float:right;width:192px;height:36pt"></p>
	<p style="break-before:page"><b style="color:teal;font-size:18pt">Title</b> {page} <img width="72" src="` + src + `"></p>
	<p><img src="file:///private/file.png" alt="local"><img src="https://example.org/secret" alt="remote"><img src="data:image/svg+xml;base64,AA==" alt="vector"></p>`)
	saves := 0
	f, err := Document(t.Context(), "example.htm", data, func(name string, data []byte) (string, error) {
		saves++
		if name != "image-1.png" || !bytes.Equal(data, raster.Bytes()) {
			t.Fatal("wrong raster")
		}
		return "assets/photo.png", nil
	})
	if err != nil || saves != 1 {
		t.Fatalf("saves=%d err=%v", saves, err)
	}
	assertContains(t, f.Body, ":::pagebreak", "localremotevector", "size=18pt", "color=teal")
	for _, bad := range []string{"file:", "https:", "data:"} {
		if strings.Contains(f.Body, bad) {
			t.Fatalf("unsafe image retained: %s", f.Body)
		}
	}
	layout, _ := docmodel.ParseLayoutJSON(f.Layout())
	d := docmodel.Parse(f.Body, layout, docmodel.Options{})
	if len(d.Warnings) != 0 {
		t.Fatalf("%+v\n%s", d.Warnings, f.Body)
	}
	html, _ := docmodel.HTML(docmodel.Resolve(d, docmodel.ResolveBase{}), docmodel.HTMLOptions{})
	assertContains(t, html, "ez-wrap-end", "width:144pt;height:36pt", "width:54pt", `dir="rtl"`, "{page}")
	if strings.Index(html, "<figure") > strings.Index(html, "ދިވެހި") {
		t.Fatal("float follows the text")
	}
	saveErr := errors.New("asset write failed")
	if _, err := Document(t.Context(), "example.htm", data, func(string, []byte) (string, error) { return "", saveErr }); !errors.Is(err, saveErr) {
		t.Fatalf("save error = %v", err)
	}
	for _, invalid := range []string{"data:image/png;base64,AAAA", strings.Replace(src, "png", "jpeg", 1)} {
		_, err := Document(t.Context(), "bad.html", []byte(`<img src="`+invalid+`">`), func(string, []byte) (string, error) { t.Fatal("invalid image saved"); return "", nil })
		if err == nil {
			t.Fatal("expected invalid data error")
		}
	}
}

func TestHTMLLayoutWithoutAssetSaver(t *testing.T) {
	t.Parallel()
	f, err := Document(t.Context(), "example.html", []byte(`<p dir="rtl" style="break-after:page">ދިވެހި<img src="data:image/png;base64,AAAA" alt="logo"></p><p>Next</p>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, f.Body, "{dir=rtl}", "ދިވެހިlogo", ":::pagebreak")
}
