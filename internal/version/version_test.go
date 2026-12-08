package version

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// Every place that states or consumes the version must agree with VERSION.
func TestVersionAgrees(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(Version) {
		t.Fatalf("VERSION %q is not MAJOR.MINOR.PATCH", Version)
	}
	quoted := regexp.QuoteMeta(Version)
	for path, pattern := range map[string]string{
		"build/macos/Info.plist":     `<key>CFBundleShortVersionString</key>\s*<string>` + quoted + `</string>\s*<key>CFBundleVersion</key>\s*<string>` + quoted + `</string>`,
		"frontend/package.json":      `(?m)^  "version": "` + quoted + `",$`,
		"frontend/package-lock.json": `^\{\s*"name": "edzet-desktop",\s*"version": "` + quoted + `",[\s\S]*?"": \{\s*"name": "edzet-desktop",\s*"version": "` + quoted + `",`,
		"CHANGELOG.md":               `(?m)^## ` + quoted + `\b`,
		"Makefile":                   `(?m)^EDZET_VERSION \?= \$\(shell cat internal/version/VERSION\)$`,
		"build/windows/package.sh":   `version=\$\{EDZET_VERSION:-\$\(cat internal/version/VERSION\)\}`,
		"build/linux/package.sh":     `version=\$\(cat internal/version/VERSION\)`,
		"frontend/vite.config.ts":    `internal/version/VERSION`,
	} {
		if !regexp.MustCompile(pattern).MatchString(read(t, path)) {
			t.Errorf("%s does not agree with version %s", path, Version)
		}
	}
	if strings.Contains(read(t, ".github/workflows/build.yml"), "EDZET_VERSION") {
		t.Error("build.yml must not set its own version")
	}
}
