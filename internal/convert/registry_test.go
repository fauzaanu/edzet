package convert

import (
	"context"
	"slices"
	"strings"
	"testing"
)

type stubConverter struct {
	name string
	exts []string
}

func (s stubConverter) Name() string         { return s.name }
func (s stubConverter) Extensions() []string { return s.exts }
func (s stubConverter) Convert(_ context.Context, _ string, data []byte, _ AssetSaver) (Result, error) {
	return Result{Body: "converted:" + string(data)}, nil
}

func TestRegistryRegisterUnregisterAndConvert(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	if reg.Supports("deck.csv") {
		t.Fatal("empty registry should not support .csv")
	}

	reg.Register(stubConverter{name: "csv", exts: []string{"csv", ".TSV"}})
	if !reg.Supports("sheet.csv") || !reg.Supports("sheet.tsv") {
		t.Fatal("expected .csv and .tsv to be supported")
	}
	if !slices.Contains(reg.Supported(), ".csv") || !slices.Contains(reg.Supported(), ".tsv") {
		t.Fatalf("unexpected Supported(): %v", reg.Supported())
	}
	if filter := reg.FileFilter(); !strings.Contains(filter, "*.csv") || !strings.Contains(filter, "*.tsv") {
		t.Fatalf("unexpected FileFilter(): %q", filter)
	}

	file, err := reg.Convert(context.Background(), "budget.csv", []byte("a,b"), nil)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	if file.Body != "converted:a,b" {
		t.Fatalf("Body = %q, want %q", file.Body, "converted:a,b")
	}
	if file.Title("budget.csv") != "budget" {
		t.Fatalf("Title = %q, want budget", file.Title("budget.csv"))
	}

	reg.Unregister("csv")
	if reg.Supports("sheet.csv") {
		t.Fatal("expected .csv to be unsupported after Unregister")
	}
}

func TestDefaultRegistryBuiltinParity(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"a.md", "b.markdown", "c.txt", "d.edzet", "e.fuse", "f.dives", "g.docx", "h.html", "i.htm", "j.pdf", "k.odt", "l.doc", "m.rtf", "n.webarchive"} {
		if !Supported(name) {
			t.Errorf("DefaultRegistry should support %s", name)
		}
	}
	if !strings.Contains(FileFilter(), "*.edzet") {
		t.Fatalf("FileFilter missing *.edzet: %q", FileFilter())
	}
}
