package convert

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"
)

// forgedZIP writes one entry whose header declares a size that differs from
// the size it expands to.
func forgedZIP(t *testing.T, name string, body []byte, declared uint64) []byte {
	t.Helper()
	var compressed bytes.Buffer
	deflate, err := flate.NewWriter(&compressed, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deflate.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := deflate.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	entry, err := archive.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(body),
		CompressedSize64: uint64(compressed.Len()), UncompressedSize64: declared})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(compressed.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestArchiveEntriesMustExpandToTheirDeclaredSize(t *testing.T) {
	t.Parallel()
	body := []byte("<document><body><p><r><t>" + strings.Repeat("streamed text ", 2000) + "</t></r></p></body></document>")
	for _, tc := range []struct {
		name     string
		declared uint64
		valid    bool
	}{
		{"exact", uint64(len(body)), true},
		{"declares fewer bytes", uint64(len(body)) - 1, false},
		{"declares far fewer bytes", 16, false},
		{"declares more bytes", uint64(len(body)) + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts, err := archiveParts(forgedZIP(t, "word/document.xml", body, tc.declared))
			if err != nil {
				t.Fatal(err)
			}
			entry := parts["word/document.xml"]
			data, err := partBytes(entry)
			if (err == nil) != tc.valid || (tc.valid && !bytes.Equal(data, body)) {
				t.Fatalf("partBytes: %d bytes, %v", len(data), err)
			}
			root, err := wordPart(entry)
			if (err == nil) != tc.valid {
				t.Fatalf("wordPart: %v", err)
			}
			if tc.valid && (root.Name.Local != "document" || !strings.HasPrefix(root.child("body").child("p").child("r").child("t").text.String(), "streamed text")) {
				t.Fatal("streamed OOXML was not decoded")
			}
			if _, err := Document(t.Context(), "forged.docx", forgedZIP(t, "word/document.xml", body, tc.declared), nil); err == nil && !tc.valid {
				t.Fatal("Document accepted a forged entry")
			}
		})
	}
	if _, err := partBytes(nil); err == nil {
		t.Fatal("a missing part was read")
	}
	if _, err := wordPart(nil); err == nil {
		t.Fatal("a missing part was decoded")
	}
}

func TestStreamedOOXMLKeepsMarkupLimits(t *testing.T) {
	t.Parallel()
	wide := "<document><body>" + strings.Repeat("<p/>", maxMarkupNodes) + "</body></document>"
	deep := strings.Repeat("<a>", maxMarkupDepth+2) + strings.Repeat("</a>", maxMarkupDepth+2)
	for name, body := range map[string]string{"too many nodes": wide, "too deep": deep, "two roots": "<a/><b/>", "stray text": "<a/>text"} {
		t.Run(name, func(t *testing.T) {
			parts, err := archiveParts(zipped(t, part("word/document.xml", body)))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := wordPart(parts["word/document.xml"]); err == nil {
				t.Fatal("expected the OOXML to be rejected")
			}
		})
	}
}

func benchDOCX(b *testing.B) []byte {
	var body strings.Builder
	body.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for i := range 20_000 {
		fmt.Fprintf(&body, `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Paragraph %d of the benchmark document. ދިވެހި ލިޔުން</w:t></w:r></w:p>`, i)
	}
	body.WriteString(`</w:body></w:document>`)
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	entry, err := archive.Create("word/document.xml")
	if err != nil {
		b.Fatal(err)
	}
	if _, err := entry.Write([]byte(body.String())); err != nil {
		b.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		b.Fatal(err)
	}
	return out.Bytes()
}

func BenchmarkConvertDOCX(b *testing.B) {
	data := benchDOCX(b)
	b.ReportAllocs()
	for b.Loop() {
		file, err := Document(b.Context(), "bench.docx", data, nil)
		if err != nil || len(file.Body) == 0 {
			b.Fatalf("Document: %d bytes, %v", len(file.Body), err)
		}
	}
}
