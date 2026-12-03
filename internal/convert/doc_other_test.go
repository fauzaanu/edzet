//go:build !darwin

package convert

import (
	"strings"
	"testing"
)

func TestODTMarkdown(t *testing.T) {
	content := `<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0">
<office:body><office:text>
<text:h text:outline-level="2">ސުރުޚީ Title</text:h>
<text:p>First<text:s text:c="2"/>paragraph.<text:line-break/>Next line</text:p>
<text:list><text:list-item><text:p>Item one</text:p></text:list-item></text:list>
</office:text></office:body></office:document-content>`
	data := zipped(t, part("mimetype", "application/vnd.oasis.opendocument.text"), part("content.xml", content))
	file, err := Document(t.Context(), "legacy.odt", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## ސުރުޚީ Title", "First  paragraph.  \nNext line", "- Item one"} {
		if !strings.Contains(file.Body, want) {
			t.Fatalf("body missing %q:\n%s", want, file.Body)
		}
	}
}

func TestLegacyDocumentWithoutOfficeExplainsFix(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ProgramFiles", t.TempDir())
	t.Setenv("ProgramFiles(x86)", t.TempDir())
	_, err := Document(t.Context(), "legacy.rtf", []byte(`{\rtf1 text}`), nil)
	if err == nil || !strings.Contains(err.Error(), "LibreOffice") {
		t.Fatalf("error = %v, want LibreOffice guidance", err)
	}
}
