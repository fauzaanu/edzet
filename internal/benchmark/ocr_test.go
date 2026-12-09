package benchmark

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinOCRImages(t *testing.T) {
	items := ocrItems()
	files, err := ocrImages.ReadDir("ocrdata")
	if err != nil || len(items) != 6 || len(files) != 6 {
		t.Fatalf("items %d, files %d, %v", len(items), len(files), err)
	}
	for _, item := range items {
		_, data, err := storage{}.imageData(item.ImageRef)
		if err != nil {
			t.Fatalf("%s: %v", item.ID, err)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width < 800 || config.Width > 1000 || config.Height < 200 || len(data) > 80<<10 {
			t.Errorf("%s: %dx%d, %d bytes, %v", item.ID, config.Width, config.Height, len(data), err)
		}
		picture, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", item.ID, err)
		}
		// Count the separate bands of rows that carry dark ink: the text lines.
		bounds := picture.Bounds()
		lines, ink, inLine := 0, 0, false
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			dark := 0
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				if r, _, _, _ := picture.At(x, y).RGBA(); r>>8 < 128 {
					dark++
				}
			}
			ink += dark
			if dark > 3 && !inLine {
				lines++
			}
			inLine = dark > 3
		}
		if lines < 3 || ink < 2000 {
			t.Errorf("%s: %d inked bands, %d dark pixels", item.ID, lines, ink)
		}
		if item.Reference == "" || ScoreThaana(item.Reference).ThaanaRatio < 0.8 {
			t.Errorf("%s: reference is not Dhivehi", item.ID)
		}
	}
}

func TestOCRScoring(t *testing.T) {
	const reference = "މިއީ ރީތި ދުވަހެކެވެ.\n\nއިރު އަރައިފި."
	runes := float64(len([]rune(ocrText(reference))))
	for name, output := range map[string]string{
		"exact":           reference,
		"fenced":          "```\n" + reference + "\n```",
		"fenced language": "```text\r\n" + reference + "\r\n```",
		"spacing":         "  މިއީ   ރީތި ދުވަހެކެވެ.\nއިރު އަރައިފި.‏ ",
	} {
		if c, n, w := scoreOCR(output, reference); c != 100 || n != 100 || w != 100 {
			t.Errorf("%s = %v %v %v", name, c, n, w)
		}
	}
	c, _, w := scoreOCR(strings.Replace(reference, "ރީތި", "ރީތަ", 1), reference)
	near(t, "one edit CER", c, 100*(1-1/runes))
	near(t, "one edit WER", w, 80)
	c, n, _ := scoreOCR("ހަބަރު, \"ބަސް\"", "ޚަބަރު، “ބަސް”")
	if c >= 100 || n != 100 {
		t.Errorf("normalized = %v %v", c, n)
	}
	for _, output := range []string{"", "  ", "``` \n```", strings.Repeat("ކ", 1000)} {
		if c, n, w := scoreOCR(output, reference); c != 0 || n != 0 || w != 0 {
			t.Errorf("%.10q = %v %v %v", output, c, n, w)
		}
	}
	if d := levenshtein([]rune("kitten"), []rune("sitting")); d != 3 {
		t.Errorf("distance = %d", d)
	}
}

func TestRunKind(t *testing.T) {
	for want, tasks := range map[string][]TaskKind{
		"FENVARU":                 {TaskMT},
		"Dhivehi OCR":             {TaskOCR},
		"Writing Arena":           {TaskWriting},
		"FENVARU + OCR":           {TaskQA, TaskOCR},
		"FENVARU + Writing":       {TaskNER, TaskWriting},
		"OCR + Writing":           {TaskOCR, TaskWriting},
		"FENVARU + OCR + Writing": {TaskMT, TaskOCR, TaskWriting},
	} {
		if got := runKind(tasks); got != want {
			t.Errorf("%v = %q, want %q", tasks, got, want)
		}
	}
}

func testImage(t *testing.T) []byte {
	data, err := ocrImages.ReadFile("ocrdata/ocr-faruma-clean.png")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCustomOCR(t *testing.T) {
	m, _ := testManager(t, &fakeExecutor{})
	encoded := base64.StdEncoding.EncodeToString(testImage(t))
	for name, in := range map[string]AddCustomOCRInput{
		"no text":   {ImageBase64: encoded, Reference: "  "},
		"no image":  {Reference: "ބަސް"},
		"not image": {ImageBase64: base64.StdEncoding.EncodeToString([]byte("hello")), Reference: "ބަސް"},
		"truncated": {ImageBase64: encoded[:20], Reference: "ބަސް"},
		"bad url":   {ImageBase64: "data:text/plain;base64," + encoded, Reference: "ބަސް"},
		"too large": {ImageBase64: strings.Repeat("A", 12<<20), Reference: "ބަސް"},
	} {
		if _, err := m.AddCustomOCR(in); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	added, err := m.AddCustomOCR(AddCustomOCRInput{ImageName: "my shot.png", ImageBase64: "data:image/png;base64," + encoded, Reference: " ބަސް "})
	if err != nil {
		t.Fatal(err)
	}
	if added.Title != "my shot" || added.Reference != "ބަސް" || added.Difficulty != "Custom" ||
		!strings.HasPrefix(added.ImageDataURL, "data:image/png;base64,") || added.ImageName != added.ID+".png" {
		t.Fatalf("added = %+v", added.Title)
	}
	listed, err := m.ListCustomOCR()
	if err != nil || len(listed) != 1 || listed[0] != added {
		t.Fatalf("list: %d %v", len(listed), err)
	}
	catalog := m.Catalog()
	if len(catalog.CustomOCR) != 1 || catalog.Tasks[4].ID != TaskOCR || catalog.Tasks[4].ItemCount != 7 {
		t.Errorf("catalog = %+v", catalog.Tasks)
	}
	for size, want := range map[RunSize]int{SizeQuick: 4, SizeStandard: 7, SizeFull: 7} {
		items, err := m.selectItems(context.Background(), RunConfig{Size: size, Tasks: []TaskKind{TaskOCR}})
		if err != nil || len(items) != want || !slices.ContainsFunc(items, func(i Item) bool { return i.ID == added.ID }) {
			t.Errorf("%s: %d items, %v", size, len(items), err)
		}
	}
	file := filepath.Join(m.store.dir, ocrDir, added.ImageName)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	picked, err := ReadImageFile(file)
	if err != nil || picked.Base64 != encoded || picked.Name != added.ImageName {
		t.Errorf("picked: %v", err)
	}
	if err := m.DeleteCustomOCR(added.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("image not removed")
	}
	if listed, _ := m.ListCustomOCR(); len(listed) != 0 {
		t.Error("pair not removed")
	}
	if err := m.DeleteCustomOCR(added.ID); err == nil {
		t.Error("deleted twice")
	}
}
