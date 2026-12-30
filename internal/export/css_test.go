package export

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/testutil"
)

func TestSanitizeCSS(t *testing.T) {
	t.Parallel()
	for _, unsafe := range []string{
		`body { color: teal; } </StYlE ><script>alert(1)</script>`,
		`<script`, `p { content: "javascript:alert(1)"; }`,
		`@import url(https://example.invalid/design.css);`,
		`@IMPORT "//example.invalid/design.css";`,
		`@im\70ort "https://example.invalid/design.css";`,
		`body { background: u/**/rl(//example.invalid/image); }`,
		`p { background: image-set("https://example.invalid/pixel" 1x); }`,
		`body { background: src("https://example.invalid/file"); }`,
	} {
		if _, err := SanitizeCSS(unsafe); !errors.Is(err, model.ErrValidation) {
			t.Errorf("accepted unsafe CSS %q, error = %v", unsafe, err)
		}
		d := Document{HTMLCSS: &unsafe}
		if _, err := HTML(d); !errors.Is(err, model.ErrValidation) {
			t.Errorf("rendered unsafe CSS %q, error = %v", unsafe, err)
		}
	}
	const safe = `/* Ministry stationery */ @page { margin: 16mm; } main { color: #076869; } p::before { content: "ދިވެހި"; }`
	if css, err := SanitizeCSS("\n" + safe + "\n"); err != nil || css != safe {
		t.Fatalf("valid CSS returned %q, %v", css, err)
	}
}

func TestPublicationDesignExports(t *testing.T) {
	t.Parallel()
	const styledMarker = "Designed edition"
	css := fmt.Sprintf(`p::before { content: "%s "; color: teal; }`, styledMarker)
	d := FromSnapshot(model.DocumentSnapshot{
		Title: "Report", Body: "ދިވެހި English manuscript.", HTMLCSS: &css,
	})
	html, err := Render(t.Context(), d, model.ExportHTML)
	if err != nil {
		t.Fatal(err)
	}
	requireMarkup(t, string(html), []string{css, "English manuscript", "Content-Security-Policy"}, nil)
	if strings.Index(string(html), css) < strings.Index(string(html), "</style>") {
		t.Fatal("custom CSS must follow the base stylesheet")
	}

	for _, format := range []model.ExportFormat{model.ExportPDF, model.ExportHTMLPDF} {
		t.Run(string(format), func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS != "darwin" {
				t.Skip("requires macOS WebKit")
			}
			testutil.RequireDesktopSession(t)
			pdf, err := Render(t.Context(), d, format)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(pdf), "%PDF-") {
				t.Fatal("WebKit did not return a PDF")
			}
			extractor, err := exec.LookPath("pdftotext")
			if err != nil {
				t.Skip("pdftotext is required to verify the rendered PDF text")
			}
			path := filepath.Join(t.TempDir(), "publication.pdf")
			if err := os.WriteFile(path, pdf, 0600); err != nil {
				t.Fatal(err)
			}
			text, err := exec.CommandContext(t.Context(), extractor, path, "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			requireMarkup(t, string(text), []string{"English manuscript", "ދ"}, nil)
			if hasDesign := strings.Contains(string(text), styledMarker); hasDesign != (format == model.ExportHTMLPDF) {
				t.Fatalf("incorrect design in PDF %q: %q", format, text)
			}
		})
	}
}

func TestDesignDiagnostics(t *testing.T) {
	t.Parallel()
	// These messages are also sent on repair. Keep them actionable, bounded,
	// and independent of user text and resource locations.
	for _, tc := range []struct{ css, reason string }{
		{strings.Repeat("ދ", 32769), "65538 bytes"},
		{"\xff", "UTF-8"},
		{"/* < */", "cannot contain <"},
		{`p { content: "\1234" }`, "backslashes"},
		{"\x00", "control character"},
		{"@IM/**/PORT 'private';", "@import"},
		{"javascript:private", "javascript:"},
		{"url(data:private)", "url()"},
		{"u/**/RL (private)", "url()"},
		{"src(private)", "src()"},
		{"image(private)", "image()"},
		{"image-set(private)", "image-set()"},
	} {
		_, err := SanitizeCSS(tc.css)
		if !errors.Is(err, model.ErrValidation) || !strings.HasPrefix(err.Error(), "Design CSS ") ||
			!strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private") || len(err.Error()) > 240 {
			t.Errorf("expected safe diagnostic for %q, got %v", tc.reason, err)
		}
	}
	if _, err := SanitizeCSS(strings.Repeat("ދ", 32768)); err != nil {
		t.Fatalf("64 KiB allowed: %v", err)
	}
}
