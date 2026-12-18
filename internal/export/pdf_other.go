//go:build !darwin || !cgo

package export

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"edzet/internal/legacy"
	"edzet/internal/model"
)

// Outside the macOS WebKit build, PDFs are printed by a locally installed
// Chromium-family browser (Edge, Chrome or Chromium) in headless mode. The
// browser runs with an argument array, a throwaway profile, a minimal
// environment and a bounded timeout; no shell is involved.

const (
	maxPDFMarkup = 48 << 20
	pdfTimeout   = 60 * time.Second
	// EDZET_PDF_BROWSER names a specific browser executable to use.
	pdfBrowserEnv = "EDZET_PDF_BROWSER"
)

var errNoPDFBrowser = &model.Error{
	Code:    model.ErrUnavailable,
	Message: noBrowserMessage(),
}

func noBrowserMessage() string {
	switch runtime.GOOS {
	case "windows":
		return "PDF export needs Microsoft Edge or Google Chrome. Install one, or set EDZET_PDF_BROWSER to its msedge.exe or chrome.exe path, then export again."
	case "linux":
		return "PDF export needs Chromium or Google Chrome. Install the chromium or google-chrome-stable package, or set EDZET_PDF_BROWSER to the browser path, then export again."
	default:
		return "PDF export needs Google Chrome, Microsoft Edge or Chromium. Install one, or set EDZET_PDF_BROWSER to the browser path, then export again."
	}
}

const richPDFMode = modePagedScript

func renderPagedPDF(ctx context.Context, markup []byte) ([]byte, error) {
	return renderPDF(ctx, markup)
}

func renderProgressivePDF(ctx context.Context, markup []byte, onMeta func(int, []PageDim), onPage func(ProgressivePage)) error {
	data, err := renderPagedPDF(ctx, markup)
	if err != nil {
		return err
	}
	if onMeta != nil {
		onMeta(1, []PageDim{{Width: 595.28, Height: 841.89}})
	}
	if onPage != nil {
		onPage(ProgressivePage{Index: 0, Width: 595.28, Height: 841.89, PDF: data})
	}
	return nil
}

// renderRichPDF lays out fixed pages with the shared paginator, inlined
// and allowed by its script-src hash.
func renderRichPDF(ctx context.Context, d Document, headHTML string) ([]byte, []string, error) {
	markup, warnings, err := richHTML(d, headHTML, modePagedScript)
	if err != nil {
		return nil, nil, err
	}
	data, err := renderPDF(ctx, markup)
	return data, WarningStrings(warnings), err
}

func renderPDF(ctx context.Context, markup []byte) ([]byte, error) {
	if len(markup) > maxPDFMarkup {
		return nil, &model.Error{Code: model.ErrValidation, Message: "PDF input too large"}
	}
	browser, err := findPDFBrowser()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "edzet-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "document.html")
	if err := os.WriteFile(source, markup, 0600); err != nil {
		return nil, err
	}
	output := filepath.Join(dir, "document.pdf")
	profile := filepath.Join(dir, "profile")
	if err := os.Mkdir(profile, 0700); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, pdfBrowserArgs(profile, output, fileURL(source))...)
	cmd.Dir = dir
	cmd.Env = pdfBrowserEnvironment(dir)
	// Browser helper processes can hold the output pipes after a timeout.
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "the browser PDF engine timed out"}
		}
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "the browser PDF engine could not render the document"}
	}
	data, err := os.ReadFile(output)
	if err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "the browser PDF engine produced no PDF"}
	}
	if len(data) < 100 || !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "the browser PDF engine produced an invalid PDF"}
	}
	return data, nil
}

func pdfBrowserArgs(profile, output, source string) []string {
	return []string{
		"--headless",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-component-update",
		"--mute-audio",
		"--hide-scrollbars",
		"--no-pdf-header-footer",
		// Lets the paginator finish (fonts, images, two passes) before printing.
		"--virtual-time-budget=10000",
		"--user-data-dir=" + profile,
		"--print-to-pdf=" + output,
		source,
	}
}

// fileURL builds a file URL that browsers accept on every platform,
// including drive-letter paths such as file:///C:/Users/... on Windows.
func fileURL(path string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

// pdfBrowserEnvironment passes only what a headless browser needs to locate
// fonts, temporary space and system libraries. Temporary and home paths point
// at the throwaway directory so the user's browser profile stays untouched.
func pdfBrowserEnvironment(dir string) []string {
	keep := []string{
		"PATH", "LANG", "LC_ALL", "LC_CTYPE", "FONTCONFIG_PATH", "FONTCONFIG_FILE",
		"XDG_DATA_DIRS", "XDG_RUNTIME_DIR",
		"SystemRoot", "SYSTEMROOT", "windir", "SystemDrive", "ProgramFiles", "ProgramFiles(x86)",
		"ProgramW6432", "CommonProgramFiles", "ProgramData", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
	}
	env := []string{"TMPDIR=" + dir, "TEMP=" + dir, "TMP=" + dir}
	if runtime.GOOS == "windows" {
		// Edge and Chrome resolve per-user state through these on Windows.
		env = append(env, "LOCALAPPDATA="+dir, "APPDATA="+dir, "USERPROFILE="+dir)
	} else {
		env = append(env, "HOME="+dir)
	}
	for _, name := range keep {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

var pdfBrowserCache struct {
	mu      sync.Mutex
	key     string
	path    string
	err     error
	expires time.Time
}

func findPDFBrowser() (string, error) {
	override := strings.TrimSpace(legacy.Getenv("PDF_BROWSER"))
	if override != "" {
		if !filepath.IsAbs(override) {
			return "", &model.Error{Code: model.ErrValidation, Message: pdfBrowserEnv + " must be an absolute path to a browser executable"}
		}
		if executableFile(override) {
			return override, nil
		}
		return "", &model.Error{Code: model.ErrUnavailable, Message: pdfBrowserEnv + " does not name an executable browser"}
	}
	cacheKey := os.Getenv("PATH")
	now := time.Now()
	pdfBrowserCache.mu.Lock()
	if pdfBrowserCache.key == cacheKey && now.Before(pdfBrowserCache.expires) {
		p, err := pdfBrowserCache.path, pdfBrowserCache.err
		pdfBrowserCache.mu.Unlock()
		return p, err
	}
	pdfBrowserCache.mu.Unlock()

	var found string
	for _, name := range browserCommands() {
		if path, err := exec.LookPath(name); err == nil && filepath.IsAbs(path) {
			found = path
			break
		}
	}
	if found == "" {
		for _, path := range browserPaths() {
			if executableFile(path) {
				found = path
				break
			}
		}
	}
	var findErr error
	if found == "" {
		findErr = errNoPDFBrowser
	}
	pdfBrowserCache.mu.Lock()
	pdfBrowserCache.key = cacheKey
	pdfBrowserCache.path = found
	pdfBrowserCache.err = findErr
	pdfBrowserCache.expires = now.Add(30 * time.Second)
	pdfBrowserCache.mu.Unlock()
	return found, findErr
}

func browserCommands() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"msedge.exe", "chrome.exe", "chromium.exe", "brave.exe"}
	case "darwin":
		return nil
	default:
		return []string{
			"chromium", "chromium-browser", "google-chrome-stable", "google-chrome",
			"microsoft-edge-stable", "microsoft-edge", "brave-browser",
		}
	}
}

func browserPaths() []string {
	switch runtime.GOOS {
	case "windows":
		var paths []string
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if base == "" || !filepath.IsAbs(base) {
				continue
			}
			paths = append(paths,
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Chromium", "Application", "chrome.exe"),
				filepath.Join(base, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
			)
		}
		return paths
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	default:
		return []string{"/snap/bin/chromium", "/usr/lib/chromium/chromium", "/opt/google/chrome/chrome", "/opt/microsoft/msedge/msedge"}
	}
}

func executableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0111 != 0
}

// PDFEngineAvailable reports whether a headless Chromium-family browser is
// available to render PDFs on this host. A non-nil error indicates a
// misconfigured EDZET_PDF_BROWSER override rather than a missing browser.
func PDFEngineAvailable() (bool, error) {
	if _, err := findPDFBrowser(); err == errNoPDFBrowser {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// PrintHTML reports that the native print panel is macOS-only. Elsewhere,
// export a PDF and print it from the system PDF viewer.
func PrintHTML([]byte) (bool, error) {
	return false, &model.Error{
		Code:    model.ErrUnavailable,
		Message: "Direct printing is available on macOS. Export a PDF, then print it from your PDF viewer.",
	}
}
