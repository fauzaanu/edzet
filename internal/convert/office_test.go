package convert

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOfficeXMLRejectsInvalidSourcesBeforeConversion(t *testing.T) {
	t.Parallel()
	ods := zipped(t, part("mimetype", "application/vnd.oasis.opendocument.spreadsheet"), part("content.xml", "<document/>"))
	for _, tc := range []struct {
		ext  string
		data []byte
		want string
	}{
		{".odp", ods, "invalid OpenDocument"},
		{".ods", zipped(t, part("content.xml", "")), "missing OpenDocument"},
		{".ods", zipped(t, part("../escape", "")), "archive path"},
		{".ppt", []byte("plain text"), "binary file"},
		{".xls", ods, "binary file"},
		{".txt", nil, "unsupported"},
	} {
		if _, err := OfficeXML(t.Context(), tc.ext, tc.data, MaxBinaryBytes); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: %v", tc.ext, err)
		}
	}
	if _, err := OfficeXML(t.Context(), ".ods", ods, len(ods)-1); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := OfficeXML(ctx, ".ods", ods, len(ods)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
