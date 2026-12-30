package convert

import (
	"strings"
	"testing"
)

func TestPDFPages(t *testing.T) {
	t.Parallel()
	got, err := pdfPages("English\r\n\r\n:::pagebreak\f\fދިވެހި\f")
	if err != nil {
		t.Fatal(err)
	}
	if got.File.Body != "English\n\n\\:::pagebreak\n\n:::pagebreak\n\nދިވެހި\n" || got.File.Layout() == nil {
		t.Fatalf("%q, %+v", got.File.Body, got.File.Layout())
	}
	for _, s := range []string{" \f\n", strings.Repeat("a\f", 2001)} {
		if _, err := pdfPages(s); err == nil {
			t.Fatal("expected an empty or oversized PDF to fail")
		}
	}
}
