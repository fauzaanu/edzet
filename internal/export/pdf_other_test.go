//go:build !darwin || !cgo

package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestFileURL(t *testing.T) {
	if runtime.GOOS == "windows" {
		if got := fileURL(`C:\Users\A B\doc.html`); got != "file:///C:/Users/A%20B/doc.html" {
			t.Fatalf("fileURL = %q", got)
		}
		return
	}
	if got := fileURL("/tmp/a b/doc.html"); got != "file:///tmp/a%20b/doc.html" {
		t.Fatalf("fileURL = %q", got)
	}
}

func TestRenderPDFRejectsMissingBrowserOverride(t *testing.T) {
	t.Setenv(pdfBrowserEnv, filepath.Join(t.TempDir(), "missing-browser"))
	_, err := renderPDF(context.Background(), []byte("<p>x</p>"))
	var domain *model.Error
	if !errors.As(err, &domain) || domain.Code != model.ErrUnavailable {
		t.Fatalf("renderPDF error = %v, want unavailable", err)
	}
}

// A stand-in browser records its arguments and writes a minimal PDF where
// --print-to-pdf points, which exercises the argument and output contract.
func TestRenderPDFWithBrowserOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stand-in browser is a POSIX shell script")
	}
	dir := t.TempDir()
	record := filepath.Join(dir, "args.txt")
	browser := filepath.Join(dir, "browser")
	script := `#!/bin/sh
printf '%s\n' "$@" > '` + record + `'
for arg in "$@"; do
  case "$arg" in
    --print-to-pdf=*) out="${arg#--print-to-pdf=}" ;;
  esac
done
{
  printf '%%PDF-1.4\n'
  i=0; while [ $i -lt 8 ]; do printf '%% padding line for minimum size\n'; i=$((i+1)); done
  printf '%%%%EOF\n'
} > "$out"
`
	if err := os.WriteFile(browser, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(pdfBrowserEnv, browser)
	data, err := renderPDF(context.Background(), []byte("<p>ދިވެހި</p>"))
	if err != nil {
		t.Fatalf("renderPDF: %v", err)
	}
	if !strings.HasPrefix(string(data), "%PDF-") {
		t.Fatalf("output is not a PDF: %q", data[:8])
	}
	args, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--headless", "--user-data-dir=", "--print-to-pdf=", "file:///"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("browser args missing %q:\n%s", want, args)
		}
	}
}

func TestPDFBrowserArgsGiveThePaginatorTime(t *testing.T) {
	args := pdfBrowserArgs("/p", "/o.pdf", "file:///s.html")
	if !slices.Contains(args, "--virtual-time-budget=10000") || args[len(args)-1] != "file:///s.html" {
		t.Fatalf("args = %v", args)
	}
}
