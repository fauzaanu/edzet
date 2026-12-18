//go:build !darwin || !cgo

package convert

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// pdf extracts text with Poppler's pdftotext when it is installed. macOS
// builds with cgo use PDFKit instead (pdf_darwin.go).
func pdf(ctx context.Context, data []byte) (string, error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return "", fmt.Errorf("invalid PDF header")
	}
	tool := findPDFToText()
	if tool == "" {
		return "", fmt.Errorf("PDF import needs pdftotext from Poppler. Install poppler-utils (Linux) or Poppler for Windows, then import again")
	}
	dir, err := os.MkdirTemp("", "edzet-import-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "document.pdf")
	if err := os.WriteFile(source, data, 0600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, "-enc", "UTF-8", "-q", source, "-")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TMPDIR=" + dir, "TEMP=" + dir, "TMP=" + dir}
	if root := os.Getenv("SystemRoot"); root != "" {
		cmd.Env = append(cmd.Env, "SystemRoot="+root)
	}
	var out limitedOutput
	cmd.Stdout = &out
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("pdftotext could not extract text. Check that the PDF is unlocked and contains selectable text")
	}
	return out.buffer.String(), nil
}

var pdfToTextCache struct {
	mu      sync.Mutex
	key     string
	path    string
	expires time.Time
}

func findPDFToText() string {
	cacheKey := os.Getenv("PATH")
	now := time.Now()
	pdfToTextCache.mu.Lock()
	if pdfToTextCache.key == cacheKey && now.Before(pdfToTextCache.expires) {
		p := pdfToTextCache.path
		pdfToTextCache.mu.Unlock()
		return p
	}
	pdfToTextCache.mu.Unlock()

	found := lookupPDFToText()
	pdfToTextCache.mu.Lock()
	pdfToTextCache.key = cacheKey
	pdfToTextCache.path = found
	pdfToTextCache.expires = now.Add(30 * time.Second)
	pdfToTextCache.mu.Unlock()
	return found
}

func lookupPDFToText() string {
	if path, err := exec.LookPath("pdftotext"); err == nil && filepath.IsAbs(path) {
		return path
	}
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if !filepath.IsAbs(base) {
				continue
			}
			matches, _ := filepath.Glob(filepath.Join(base, "poppler*", "Library", "bin", "pdftotext.exe"))
			for _, path := range matches {
				if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
					return path
				}
			}
		}
	}
	return ""
}

func pdfAvailable() bool { return findPDFToText() != "" }
