//go:build darwin

package convert

import (
	"archive/zip"
	"bytes"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func odtFixture(tb testing.TB, contentBytes int) []byte {
	tb.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	// Image data does not compress, like the pictures in a real document.
	pixels := make([]byte, contentBytes)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(pixels)
	content := "<office:document-content>" + strings.Repeat("<text:p>Paragraph of text.</text:p>", contentBytes/35) + "</office:document-content>"
	for _, entry := range []struct{ name, body string }{
		{"mimetype", "application/vnd.oasis.opendocument.text"},
		{"content.xml", content},
		{"styles.xml", "<office:document-styles/>"},
		{"Pictures/photo.png", string(pixels)},
	} {
		writer, err := archive.Create(entry.name)
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.body)); err != nil {
			tb.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

func TestVerifiedODTIsStoredInAnOwnerOnlyFile(t *testing.T) {
	t.Parallel()
	data := odtFixture(t, 64<<10)
	parts, err := archiveParts(data)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "document.odt")
	if err := writeSource(source, data, parts); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(source)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("staged ODT = %v, %v", info, err)
	}
	if err := writeSource(source, data, parts); err == nil {
		t.Fatal("an existing staging file was overwritten")
	}
	staged, err := zip.OpenReader(source)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	if len(staged.File) != len(parts) || staged.File[0].Name != "mimetype" {
		t.Fatalf("staged ODT has %d entries, first %q", len(staged.File), staged.File[0].Name)
	}
	for _, entry := range staged.File {
		if entry.Method != zip.Store {
			t.Fatalf("%s was compressed again", entry.Name)
		}
		want, err := partBytes(parts[entry.Name])
		if err != nil {
			t.Fatal(err)
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s changed while staging: %v", entry.Name, err)
		}
	}

	// An entry that expands past its declared size stops the staging.
	forged, err := archiveParts(forgedZIP(t, "content.xml", []byte(strings.Repeat("x", 4096)), 100))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeVerifiedODF(io.Discard, forged); err == nil {
		t.Fatal("a forged entry was staged")
	}
	// Other formats are written as they are, also owner-only.
	plain := filepath.Join(t.TempDir(), "document.rtf")
	if err := writeSource(plain, []byte("{\\rtf1 text}"), nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(plain); err != nil || info.Mode().Perm() != 0600 || info.Size() != 12 {
		t.Fatalf("staged RTF = %v, %v", info, err)
	}
}

func BenchmarkVerifiedODT(b *testing.B) {
	data := odtFixture(b, 4<<20)
	parts, err := archiveParts(data)
	if err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	source := filepath.Join(dir, "document.odt")
	b.ReportAllocs()
	for b.Loop() {
		if err := writeSource(source, data, parts); err != nil {
			b.Fatal(err)
		}
		if err := os.Remove(source); err != nil {
			b.Fatal(err)
		}
	}
}
