package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidateCustomLibrarySpec(t *testing.T) {
	data, err := os.ReadFile("testdata/custom_libraries.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]struct{ Valid, Invalid []string }
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for lang, cases := range cases {
		for _, spec := range append(cases.Valid, strings.Repeat("a", 64)) {
			got, err := ValidateCustomLibrarySpec(lang, spec)
			if err != nil || got.PackageSpec != strings.TrimSpace(spec) {
				t.Errorf("validate %s %q = %+v, %v", lang, spec, got, err)
			}
		}
		for _, spec := range append(cases.Invalid, strings.Repeat("a", 65)) {
			if _, err := ValidateCustomLibrarySpec(lang, spec); !errors.Is(err, ErrRuntimeValidation) {
				t.Errorf("accepted %s %q", lang, spec)
			}
		}
	}
	for _, lang := range []string{RuntimeGo, "", "../python", "unknown"} {
		if _, err := ValidateCustomLibrarySpec(lang, "pkg"); !errors.Is(err, ErrRuntimeValidation) {
			t.Errorf("accepted runtime %q", lang)
		}
	}
	maxSpec := "a==" + strings.Repeat("1", 125)
	if _, err := ValidateCustomLibrarySpec(RuntimePython, maxSpec+"1"); !errors.Is(err, ErrRuntimeValidation) {
		t.Fatal("accepted more than 128 characters")
	}
	for _, tc := range []struct{ lang, spec, name, id, version, source string }{
		{RuntimePython, maxSpec, "a", "a", maxSpec[3:], "pypi"},
		{RuntimePython, "A.b_-C==2.0", "A.b_-C", "a-b-c", "2.0", "pypi"},
		{RuntimePython, "scikit_learn", "scikit_learn", "scikit-learn", "custom", "pypi"},
		{RuntimePython, "pydantic>=2.0,<3", "pydantic", "pydantic", "custom", "pypi"},
		{RuntimeR, "Matrix", "Matrix", "Matrix", "cran", "cran"},
	} {
		got, err := ValidateCustomLibrarySpec(tc.lang, tc.spec)
		if err != nil || got.Name != tc.name || got.ID != tc.id || got.Version != tc.version || got.Source != tc.source {
			t.Errorf("validate %q = %+v, %v", tc.spec, got, err)
		}
	}
}

func managedTestRuntime(t *testing.T, m *RuntimeManager, lang, script string) string {
	t.Helper()
	dir := m.RuntimeDir(lang)
	name := map[string]string{RuntimePython: "python3", RuntimeR: "Rscript"}[lang]
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntimeManifest(dir, runtimeManifest{RuntimeID: lang}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCustomLibraryLifecycle(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct{ lang, spec, id, other string }{
		{RuntimePython, "Requests==2.32.3", "requests", "matplotlib"},
		{RuntimeR, "ggplot2", "ggplot2", "Matrix"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			var installed, removed []LibrarySpec
			var fail error
			opts := RuntimeManagerOptions{RootDir: t.TempDir()}
			hook := func(calls *[]LibrarySpec) func(context.Context, string, LibrarySpec) error {
				return func(_ context.Context, dir string, spec LibrarySpec) error {
					if dir != filepath.Join(opts.RootDir, tc.lang) || spec.RuntimeID != tc.lang {
						t.Fatal(dir, spec)
					}
					*calls = append(*calls, spec)
					return fail
				}
			}
			opts.LibraryInstaller, opts.LibraryRemover = hook(&installed), hook(&removed)
			m := NewRuntimeManager(opts)
			if _, err := m.InstallCustomLibrary(ctx, tc.lang, tc.spec, true); !errors.Is(err, ErrRuntimeValidation) {
				t.Fatal("missing runtime", err)
			}
			dir := managedTestRuntime(t, m, tc.lang, "")
			if _, err := m.InstallCustomLibrary(ctx, tc.lang, tc.spec, false); !errors.Is(err, ErrRuntimeValidation) || !strings.Contains(err.Error(), "approval") {
				t.Fatal("missing approval", err)
			}
			if _, err := m.InstallCustomLibrary(ctx, tc.lang, "../bad", true); !errors.Is(err, ErrRuntimeValidation) || len(installed) != 0 {
				t.Fatal("invalid request reached installer", err, installed)
			}
			fail = errors.New("installer offline")
			if _, err := m.InstallCustomLibrary(ctx, tc.lang, tc.spec, true); !errors.Is(err, fail) {
				t.Fatal(err)
			}
			if manifest, _ := readRuntimeManifest(dir); len(manifest.CustomLibraries)+len(manifest.Libraries) != 0 {
				t.Fatal(manifest)
			}
			fail = nil
			for _, spec := range []string{tc.spec, tc.spec, tc.other} {
				if _, err := m.InstallCustomLibrary(ctx, tc.lang, spec, true); err != nil {
					t.Fatal(err)
				}
			}
			if installed[1].ID != tc.id || installed[1].PackageSpec != tc.spec {
				t.Fatal(installed)
			}
			m = NewRuntimeManager(opts)
			catalog, _ := LookupRuntimeSpec(tc.lang)
			status := m.Status(ctx)
			rt := status.Runtimes[slices.Index(runtimeCatalogOrder, tc.lang)]
			if len(rt.Libraries) != len(catalog.Libraries)+2 {
				t.Fatal(rt.Libraries)
			}
			for i, curated := range catalog.Libraries {
				if rt.Libraries[i].ID != curated.ID || rt.Libraries[i].Custom {
					t.Fatal(rt.Libraries)
				}
			}
			custom := rt.Libraries[len(catalog.Libraries):]
			record, _ := ValidateCustomLibrarySpec(tc.lang, tc.spec)
			lib := custom[1]
			if custom[0].ID != tc.other || lib.ID != tc.id || !lib.Installed || !lib.Custom || lib.Source != record.Source || lib.PackageSpec != tc.spec || lib.Version != record.Version {
				t.Fatal(custom)
			}
			if _, err := time.Parse(time.RFC3339, lib.ApprovedAt); err != nil {
				t.Fatal(err)
			}
			if _, err := m.RemoveLibrary(ctx, tc.lang, "unknown"); !errors.Is(err, ErrRuntimeValidation) || len(removed) != 0 {
				t.Fatal(err, removed)
			}
			fail = errors.New("removal failed")
			if _, err := m.RemoveLibrary(ctx, tc.lang, tc.id); !errors.Is(err, fail) {
				t.Fatal(err)
			}
			if manifest, _ := readRuntimeManifest(dir); len(manifest.CustomLibraries) != 2 || !slices.Contains(manifest.Libraries, tc.id) {
				t.Fatal(manifest)
			}
			fail = nil
			if _, err := m.RemoveLibrary(ctx, tc.lang, tc.id); err != nil || len(removed) != 2 || removed[1] != installed[1] {
				t.Fatal(err, removed)
			}
			if manifest, ok := readRuntimeManifest(dir); !ok || len(manifest.CustomLibraries) != 1 || manifest.CustomLibraries[0].ID != tc.other || !slices.Equal(manifest.Libraries, []string{tc.other}) {
				t.Fatal(manifest)
			}
		})
	}
}

func TestCustomLibraryCuratedCollision(t *testing.T) {
	var pkg string
	m := NewRuntimeManager(RuntimeManagerOptions{RootDir: t.TempDir(),
		LibraryInstaller: func(_ context.Context, _ string, spec LibrarySpec) error { pkg = spec.PackageSpec; return nil },
		LibraryRemover:   func(context.Context, string, LibrarySpec) error { return nil },
	})
	managedTestRuntime(t, m, RuntimePython, "")
	check := func(st ScriptRuntimeStatus, err error, installed, custom bool) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var count int
		for _, lib := range st.Runtimes[1].Libraries {
			if lib.ID == "scikit-learn" {
				count++
				if lib.Custom != custom || lib.Installed != installed {
					t.Fatal(lib)
				}
			}
		}
		if count != 1 {
			t.Fatal(st)
		}
	}
	ctx := t.Context()
	st, err := m.InstallCustomLibrary(ctx, RuntimePython, "Scikit_Learn", true)
	check(st, err, true, false)
	if pkg != "scikit-learn==1.5.2" {
		t.Fatal(pkg)
	}
	st, err = m.InstallCustomLibrary(ctx, RuntimePython, "scikit_learn==1.6", true)
	check(st, err, true, true)
	if pkg != "scikit_learn==1.6" {
		t.Fatal(pkg)
	}
	st, err = m.RemoveLibrary(ctx, RuntimePython, "scikit-learn")
	check(st, err, false, false)
}

func TestCustomLibraryManagedCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("synthetic managed interpreters are shell scripts")
	}
	t.Setenv("EDZET_HOST_CANARY", "untrusted")
	t.Setenv("PATH", t.TempDir())
	for lang, spec := range map[string]string{RuntimePython: "pydantic>=2.0,<3", RuntimeR: "ggplot2"} {
		t.Run(lang, func(t *testing.T) {
			m := NewRuntimeManager(RuntimeManagerOptions{RootDir: t.TempDir()})
			dir := managedTestRuntime(t, m, lang, `#!/bin/sh
set -eu
test -z "${EDZET_HOST_CANARY:-}"
test "$PATH" = "${0%/*}"
test "$HOME" = "$TMPDIR"
printf '%s\n' "$@" > "$PATH/args"
printf '%s\n' "${EDZET_PACKAGE:-}" "${R_LIBS_USER:-}" > "$PATH/package"
test ! -e "$PATH/fail"
`)
			read := func(name string) string {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(dir, "bin", name))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			if _, err := m.InstallCustomLibrary(t.Context(), lang, spec, true); err != nil {
				t.Fatal(err)
			}
			args := read("args")
			if lang == RuntimePython {
				if !strings.HasPrefix(args, "-I\n-m\npip\ninstall\n") || !strings.Contains(args, "--no-input\n--disable-pip-version-check\n--isolated\n") ||
					!strings.HasSuffix(args, "--target\n"+filepath.Join(dir, "venv", "site-packages")+"\n--\n"+spec+"\n") {
					t.Fatal(args)
				}
			} else if !strings.HasPrefix(args, "--vanilla\n-e\n") || strings.Contains(args, spec) || read("package") != spec+"\n"+filepath.Join(dir, "library")+"\n" {
				t.Fatal(args, read("package"))
			}
			if err := os.WriteFile(filepath.Join(dir, "bin", "fail"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			record, _ := ValidateCustomLibrarySpec(lang, spec)
			if _, err := m.RemoveLibrary(t.Context(), lang, record.ID); err == nil {
				t.Fatal("ignored subprocess failure")
			}
			if manifest, _ := readRuntimeManifest(dir); len(manifest.CustomLibraries) != 1 {
				t.Fatal(manifest)
			}
			args = read("args")
			if lang == RuntimePython && !strings.HasSuffix(args, "--\npydantic\n") || lang == RuntimeR && !strings.Contains(args, "remove.packages") {
				t.Fatal(args)
			}
		})
	}
}

func TestPythonConstraintsPreserveOtherPins(t *testing.T) {
	m := runtimeManifest{
		Libraries: []string{"numpy", "scipy", "pandas", "requests", "--bad"},
		CustomLibraries: []CustomLibraryRecord{
			{ID: "numpy", PackageSpec: "NumPy==2.0.0"},
			{ID: "requests", PackageSpec: "requests>=2,<3"},
		},
	}
	if got := m.pythonConstraints("scipy"); !slices.Equal(got, []string{"NumPy==2.0.0", "pandas==2.2.3", "requests>=2,<3"}) {
		t.Fatal(got)
	}
}

func TestCustomLibraryUntrustedManifestAndTarget(t *testing.T) {
	m := NewRuntimeManager(RuntimeManagerOptions{RootDir: t.TempDir()})
	dir := managedTestRuntime(t, m, RuntimeR, "#!/bin/sh\nexit 0\n")
	record, err := ValidateCustomLibrarySpec(RuntimeR, "ggplot2")
	if err != nil {
		t.Fatal(err)
	}
	record.ApprovedAt = time.Now().UTC().Format(time.RFC3339)
	record.ID = "bad');system('id')"
	if err := writeRuntimeManifest(dir, runtimeManifest{RuntimeID: RuntimeR, CustomLibraries: []CustomLibraryRecord{record}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RemoveLibrary(t.Context(), RuntimeR, record.ID); !errors.Is(err, ErrRuntimeValidation) {
		t.Fatalf("trusted a modified approval: %v", err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "library")); err != nil {
		t.Skip("cannot create symlink on this platform")
	}
	if _, err := m.InstallCustomLibrary(t.Context(), RuntimeR, "ggplot2", true); err == nil {
		t.Fatal("accepted a library directory outside the managed runtime")
	}
}
