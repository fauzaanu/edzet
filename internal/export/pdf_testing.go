package export

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/legacy"
)

// RequirePDFBrowser ensures a PDF rendering engine is available for the test.
// It fails loudly when a browser was explicitly configured via EDZET_PDF_BROWSER
// or on linux/amd64 GitHub Actions runners (where /usr/bin/google-chrome must
// be installed), and skips cleanly on hosts without a headless browser such as
// ubuntu-24.04-arm.
func RequirePDFBrowser(t testing.TB) {
	t.Helper()
	ok, err := PDFEngineAvailable()
	skipReason, failMsg := pdfBrowserDecision(
		ok,
		err,
		runtime.GOOS,
		runtime.GOARCH,
		os.Getenv("GITHUB_ACTIONS"),
		legacy.Getenv("PDF_BROWSER"),
	)
	if failMsg != "" {
		t.Fatal(failMsg)
	}
	if skipReason != "" {
		t.Skip(skipReason)
	}
}

func pdfBrowserDecision(available bool, availErr error, goos, goarch, githubActions, browserEnv string) (skipReason, failMsg string) {
	if availErr != nil {
		return "", "PDF engine misconfigured: " + availErr.Error()
	}
	if available {
		return "", ""
	}
	if strings.TrimSpace(browserEnv) != "" {
		return "", "PDF browser configured via EDZET_PDF_BROWSER is unavailable"
	}
	if goos == "linux" && goarch == "amd64" && githubActions == "true" {
		return "", "headless PDF browser is required on linux/amd64 GitHub Actions runners"
	}
	return "headless PDF browser unavailable", ""
}
