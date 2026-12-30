package plugins

import (
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/convert"
	"edzet/internal/vault"
)

func TestFileFormats(t *testing.T) {
	t.Parallel()
	parse := func(formats ...FileFormatSpec) (Manifest, error) {
		data, err := json.Marshal(Manifest{ID: "boards", Name: "Boards", FileFormats: formats})
		if err != nil {
			t.Fatal(err)
		}
		return parseManifest(data)
	}
	valid := FileFormatSpec{ID: "board-1", Label: "Board", Extensions: []string{"Excalidraw", ".CANVAS.JSON"}, Icon: "PenTool", DefaultExtension: "Canvas.JSON"}
	binary := FileFormatSpec{ID: "raw", Label: "Bytes", Extensions: []string{"raw-board"}, Binary: true}
	m, err := parse(valid, binary)
	if err != nil || len(m.Warnings) != 0 || len(m.FileFormats) != 2 {
		t.Fatal(m, err)
	}
	if f := m.FileFormats[0]; f.DefaultExtension != ".canvas.json" || f.Extensions[0] != ".excalidraw" || f.Extension("Folder/File.Canvas.JSON") != ".Canvas.JSON" || f.Binary {
		t.Fatal(f)
	}
	if f := m.FileFormats[1]; f.DefaultExtension != ".raw-board" || !f.Binary {
		t.Fatal(f)
	}
	for _, bad := range []FileFormatSpec{
		{ID: "X", Label: "Test", Extensions: []string{"abcd"}},
		{ID: "abc", Label: " ", Extensions: []string{"abcd"}},
		{ID: "abc", Label: "line\nbreak", Extensions: []string{"abcd"}},
		{ID: "abc", Label: "Test", Extensions: []string{"abcd"}, Icon: "invalid icon"},
		{ID: "abc", Label: "Test", Extensions: []string{"abcd"}, DefaultExtension: "other"},
		{ID: "abc", Label: "Test"},
		{ID: "abc", Label: "Test", Extensions: []string{"x", ".X"}},
		{ID: "abc", Label: "Test", Extensions: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
	} {
		if _, err := parse(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for _, second := range []FileFormatSpec{
		{ID: valid.ID, Label: "Second", Extensions: []string{"new"}},
		{ID: "other", Label: "Other", Extensions: []string{".EXCALIDRAW"}},
		{ID: "other", Label: "Other", Extensions: []string{".a.excalidraw"}},
	} {
		if _, err := parse(valid, second); err == nil {
			t.Errorf("accepted duplicate %+v", second)
		}
	}
	invalidExtensions := []string{"", " ", ".", "..", "my file", "*.test", "/todo", `a\b`, "a..b", "a:", "?", " .todo", ".foo.EDZET",
		".canvas", ".pptx", ".ppt", ".odp", ".csv", ".tsv", ".xlsx", ".xls", ".ods", ".db", ".sqlite", ".sqlite3", ".db-wal", ".sqlite-shm", ".json"}
	invalidExtensions = append(invalidExtensions, convert.DefaultRegistry.Supported()...)
	for _, kind := range []string{"image", "video", "audio"} {
		for _, pattern := range strings.Split(vault.MediaFilter(kind), ";") {
			invalidExtensions = append(invalidExtensions, strings.TrimPrefix(pattern, "*"))
		}
	}
	for _, ext := range invalidExtensions {
		binary.Extensions = []string{ext}
		if _, err := parse(binary); err == nil {
			t.Errorf("accepted extension %q", ext)
		}
	}
}
