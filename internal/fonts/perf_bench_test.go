package fonts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanDirsDeduplicatesOverlappingDirs(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Supplemental")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "root.ttf"), buildMinimalTTF("Root Sans", "", []rune{'A', 'a'}))
	writeTestFile(t, filepath.Join(sub, "supp.ttf"), buildMinimalTTF("Supp Sans", "", []rune{'A', 'a'}))

	// Passing both parent and child directory must yield each family once without error.
	got, err := ScanDirs(t.Context(), []string{dir, sub, dir})
	if err != nil {
		t.Fatalf("ScanDirs: %v", err)
	}
	if len(got) != 2 || got[0].Family != "Root Sans" || got[1].Family != "Supp Sans" {
		t.Fatalf("unexpected fonts: %+v", got)
	}
}

func BenchmarkFontsList(b *testing.B) {
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		list, err := List(ctx, true)
		if err != nil || len(list) == 0 {
			b.Fatalf("List: %d, %v", len(list), err)
		}
	}
}
