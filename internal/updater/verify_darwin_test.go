package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// A real signed bundle, zipped the way CI zips it, unpacks and verifies with
// the production checks, and stops verifying once altered.
func TestRealBundleRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	app := filepath.Join(dir, "src", "Edzet Electron.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.ReadFile("../../build/macos/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{"Contents/MacOS/Edzet Electron": program, "Contents/Info.plist": info} {
		if err := os.WriteFile(filepath.Join(app, path), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(dir, "Edzet-macos.zip")
	for _, args := range [][]string{{"codesign", "--force", "--sign", "-", app}, {"ditto", "-c", "-k", "--keepParent", app, archive}} {
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	out := t.TempDir()
	if err := extract(t.Context(), archive, "Edzet-macos.zip", out, defaultLimits); err != nil {
		t.Fatal(err)
	}
	u := New(Options{GOOS: "darwin", GOARCH: runtime.GOARCH})
	values, err := plistStrings(info)
	if err != nil || values["CFBundleIdentifier"] != bundleID {
		t.Fatal(values, err)
	}
	staged := filepath.Join(out, "Edzet Electron.app")
	if err := u.checkBundle(t.Context(), staged, values["CFBundleShortVersionString"]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "Contents", "Info.plist"), append(info, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := u.checkBundle(t.Context(), staged, values["CFBundleShortVersionString"]); err == nil {
		t.Fatal("an altered bundle verified")
	}
}
