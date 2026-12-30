package export

import (
	"errors"
	"strings"
	"testing"
)

func TestPDFBrowserDecision(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		available     bool
		availErr      error
		goos          string
		goarch        string
		githubActions string
		browserEnv    string
		wantSkip      bool
		wantFailSub   string
	}{
		{
			name:      "available_engine",
			available: true,
			goos:      "darwin",
			goarch:    "arm64",
		},
		{
			name:        "misconfigured_override_error",
			available:   false,
			availErr:    errors.New("EDZET_PDF_BROWSER does not name an executable browser"),
			goos:        "linux",
			goarch:      "arm64",
			wantFailSub: "misconfigured",
		},
		{
			name:        "explicit_browser_env_unavailable",
			available:   false,
			goos:        "linux",
			goarch:      "arm64",
			browserEnv:  "/usr/bin/google-chrome",
			wantFailSub: "EDZET_PDF_BROWSER",
		},
		{
			name:          "linux_amd64_ci_requires_browser",
			available:     false,
			goos:          "linux",
			goarch:        "amd64",
			githubActions: "true",
			wantFailSub:   "linux/amd64 GitHub Actions",
		},
		{
			name:          "linux_arm64_ci_skips_cleanly",
			available:     false,
			goos:          "linux",
			goarch:        "arm64",
			githubActions: "true",
			wantSkip:      true,
		},
		{
			name:      "local_linux_without_chrome_skips",
			available: false,
			goos:      "linux",
			goarch:    "amd64",
			wantSkip:  true,
		},
		{
			name:          "windows_without_browser_skips",
			available:     false,
			goos:          "windows",
			goarch:        "amd64",
			githubActions: "true",
			wantSkip:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			skipReason, failMsg := pdfBrowserDecision(
				tc.available, tc.availErr, tc.goos, tc.goarch, tc.githubActions, tc.browserEnv,
			)
			if tc.wantFailSub != "" {
				if !strings.Contains(failMsg, tc.wantFailSub) {
					t.Fatalf("failMsg = %q, want substring %q", failMsg, tc.wantFailSub)
				}
				if skipReason != "" {
					t.Fatalf("unexpected skipReason %q alongside failMsg", skipReason)
				}
				return
			}
			if failMsg != "" {
				t.Fatalf("unexpected failMsg: %q", failMsg)
			}
			if gotSkip := skipReason != ""; gotSkip != tc.wantSkip {
				t.Fatalf("skip = %v (%q), want %v", gotSkip, skipReason, tc.wantSkip)
			}
		})
	}
}
