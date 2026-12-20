package spreadsheets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestGoScriptInterpreterFeaturesAndSpill(t *testing.T) {
	wb := NewWorkbook("Sheet1", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1":  "9",
		"A2":  "10",
		"A3":  "20",
		"A4":  "30",
		"A5":  "40",
		"B1":  `=GO("math.Sqrt(arg1) + 1", A1)`,
		"B2":  `=GO("sum(xl(""A2:A5""))")`,
		"B3":  `=GO("total := 0.0; for _, v := range args[0] { total += v }; return total", A2:A5)`,
		"B4":  `=GO("strings.ToUpper(strings.TrimSpace(arg1))", "  edzet  ")`,
		"B5":  `=GO("xs := []any{30, 10, 20}; sort.Float64s(xs); return stats.Median(xs)")`,
		"B6":  `=GO("n, err := strconv.Atoi(""42""); if err != nil { return -1 }; return n * 2")`,
		"B7":  `=GO("regexp.ReplaceAllString(""\\d+"", ""item-123-end"", ""X"")")`,
		"B8":  `=GO("m := map[string]any{""k"": 7}; raw, _ := json.Marshal(m); out, _ := json.Unmarshal(raw); return out[""k""]")`,
		"B9":  `=GO("fn := func(x float64) float64 { return x * x }; return fn(6)")`,
		"B10": `=GO("switch arg1 { case 9: return ""nine""; default: return ""other"" }", A1)`,
		// 2D matrix dynamic array spill
		"D1": `=GO("[][]any{{1, 2}, {3, 4}}")`,
		"F1": `=SUM(D1#)`,
		// 1D slice vertical spill
		"G1": `=GO("rangeSlice(1, 4)")`,
		"H1": `=SUM(G1#)`,
		// Obstructed spill -> #SPILL!
		"J1": `=GO("[][]any{{10, 20}, {30, 40}}")`,
		"K1": `blocker`,
	}

	rm := NewRuntimeManager(RuntimeManagerOptions{RootDir: t.TempDir()})
	cache := map[string]ScriptResult{}
	e := NewEvaluatorWithOptions(wb, EvalOptions{
		ScriptCache:  cache,
		ScriptRunner: rm.ScriptRunner(context.Background()),
	})

	checkValue(t, "B1", e.Value(0, mustCell(t, "B1")), 4.0)
	checkValue(t, "B2", e.Value(0, mustCell(t, "B2")), 100.0)
	checkValue(t, "B3", e.Value(0, mustCell(t, "B3")), 100.0)
	checkValue(t, "B4", e.Value(0, mustCell(t, "B4")), "EDZET")
	checkValue(t, "B5", e.Value(0, mustCell(t, "B5")), 20.0)
	checkValue(t, "B6", e.Value(0, mustCell(t, "B6")), 84.0)
	checkValue(t, "B7", e.Value(0, mustCell(t, "B7")), "item-X-end")
	checkValue(t, "B8", e.Value(0, mustCell(t, "B8")), 7.0)
	checkValue(t, "B9", e.Value(0, mustCell(t, "B9")), 36.0)
	checkValue(t, "B10", e.Value(0, mustCell(t, "B10")), "nine")

	// Verify 2D spill and D1# reference.
	checkValue(t, "D1", e.Value(0, mustCell(t, "D1")), 1.0)
	checkValue(t, "E1", e.Value(0, mustCell(t, "E1")), 2.0)
	checkValue(t, "D2", e.Value(0, mustCell(t, "D2")), 3.0)
	checkValue(t, "E2", e.Value(0, mustCell(t, "E2")), 4.0)
	checkValue(t, "F1", e.Value(0, mustCell(t, "F1")), 10.0)

	// Verify 1D vertical spill and G1# reference.
	checkValue(t, "G1", e.Value(0, mustCell(t, "G1")), 1.0)
	checkValue(t, "G2", e.Value(0, mustCell(t, "G2")), 2.0)
	checkValue(t, "G3", e.Value(0, mustCell(t, "G3")), 3.0)
	checkValue(t, "H1", e.Value(0, mustCell(t, "H1")), 6.0)

	// Verify #SPILL! on obstruction.
	checkValue(t, "J1", e.Value(0, mustCell(t, "J1")), ErrSpill)

	// Verify cache populated for every script call and survives read-only replay.
	if len(cache) < 12 {
		t.Fatalf("expected script cache entries, got %d", len(cache))
	}
	wb.ScriptCache = cache
	stored, err := StoredValidated(wb)
	if err != nil {
		t.Fatalf("StoredValidated failed: %v", err)
	}
	reloaded := FromStored(stored)
	if len(reloaded.ScriptCache) != len(cache) {
		t.Fatalf("reloaded ScriptCache len = %d, want %d", len(reloaded.ScriptCache), len(cache))
	}

	// Read-only (untrusted) evaluator replays cached results including spills with zero execution.
	roEval := NewEvaluator(reloaded)
	checkValue(t, "RO B1", roEval.Value(0, mustCell(t, "B1")), 4.0)
	checkValue(t, "RO E2", roEval.Value(0, mustCell(t, "E2")), 4.0)
	checkValue(t, "RO F1", roEval.Value(0, mustCell(t, "F1")), 10.0)

	// Modifying an input cell invalidates the fingerprint -> #BLOCKED! (never serves stale cache).
	reloaded.Sheets[0].Cells["A1"] = "16"
	staleEval := NewEvaluator(reloaded)
	checkValue(t, "Stale B1", staleEval.Value(0, mustCell(t, "B1")), ErrBlocked)
}

func TestGoScriptSandboxAndStepLimits(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{"infinite loop", `for {}`},
		{"infinite recursion", `var f func(int) int; f = func(n int) int { return f(n + 1) }; return f(1)`},
		{"os access", `os.ReadFile("/etc/passwd")`},
		{"exec access", `exec.Command("ls")`},
		{"net access", `net.Dial("tcp", "127.0.0.1:80")`},
		{"syscall access", `syscall.Getpid()`},
		{"import statement", `import "os"; os.Getenv("HOME")`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := RunGoScript(context.Background(), ScriptRequest{Lang: "go", Code: tc.code})
			if res.Error == "" {
				t.Fatalf("expected sandbox/limit error for %q, got value=%+v matrix=%+v", tc.code, res.Value, res.Matrix)
			}
		})
	}
}

func TestScriptUntrustedBlockedAndErrorType(t *testing.T) {
	wb := NewWorkbook("Sheet1", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": `=GO("1+1")`,
		"A2": `=PYTHON("1+1")`,
		"A3": `=PY("1+1")`,
		"A4": `=R("1+1")`,
		"B1": `=ERROR.TYPE(A1)`,
		"B2": `=ISERROR(A2)`,
		"B3": `=ISERR(A3)`,
		"B4": `=IFERROR(A4, "blocked-fallback")`,
	}
	// Even if a malicious file injects scriptTrusted into Extra, Evaluator must ignore it.
	wb.Extra = map[string]any{"scriptTrusted": true, "script_trusted": true}

	e := NewEvaluator(wb)
	for _, ref := range []string{"A1", "A2", "A3", "A4"} {
		checkValue(t, ref, e.Value(0, mustCell(t, ref)), ErrBlocked)
	}
	checkValue(t, "B1", e.Value(0, mustCell(t, "B1")), 13.0)
	checkValue(t, "B2", e.Value(0, mustCell(t, "B2")), true)
	checkValue(t, "B3", e.Value(0, mustCell(t, "B3")), true)
	checkValue(t, "B4", e.Value(0, mustCell(t, "B4")), "blocked-fallback")
}

func TestScriptAllowlistEnforcement(t *testing.T) {
	rm := NewRuntimeManager(RuntimeManagerOptions{RootDir: t.TempDir()})
	ctx := context.Background()

	disallowed := []struct {
		runtimeID string
		libraryID string
	}{
		{RuntimePython, "requests"},
		{RuntimePython, "os"},
		{RuntimePython, "subprocess"},
		{RuntimePython, "--index-url=https://evil.example/simple"},
		{RuntimePython, "../evil"},
		{RuntimePython, "numpy==9.9.9"},
		{RuntimeR, "tidyverse"},
		{RuntimeR, "system('id')"},
		{"ruby", "rails"},
		{"", "numpy"},
	}
	for _, tc := range disallowed {
		if _, err := rm.InstallLibrary(ctx, tc.runtimeID, tc.libraryID); !errors.Is(err, ErrRuntimeValidation) {
			t.Errorf("InstallLibrary(%q, %q) err = %v, want ErrRuntimeValidation", tc.runtimeID, tc.libraryID, err)
		}
		if _, err := rm.RemoveLibrary(ctx, tc.runtimeID, tc.libraryID); !errors.Is(err, ErrRuntimeValidation) {
			t.Errorf("RemoveLibrary(%q, %q) err = %v, want ErrRuntimeValidation", tc.runtimeID, tc.libraryID, err)
		}
	}

	// Verify all documented allowlisted libraries resolve cleanly.
	for _, id := range []string{"numpy", "pandas", "scipy", "statsmodels", "scikit-learn", "polars"} {
		if _, err := LookupLibrarySpec(RuntimePython, id); err != nil {
			t.Errorf("LookupLibrarySpec(python, %q) unexpected error: %v", id, err)
		}
	}
	for _, id := range []string{"dplyr", "tidyr", "data.table", "lubridate", "stringr", "jsonlite", "MASS"} {
		if _, err := LookupLibrarySpec(RuntimeR, id); err != nil {
			t.Errorf("LookupLibrarySpec(r, %q) unexpected error: %v", id, err)
		}
	}
	for _, id := range []string{"math", "strings", "sort", "strconv", "regexp", "json", "stats"} {
		if _, err := LookupLibrarySpec(RuntimeGo, id); err != nil {
			t.Errorf("LookupLibrarySpec(go, %q) unexpected error: %v", id, err)
		}
	}
}

func makeTestTarGz(t *testing.T, files map[string]string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func TestRuntimeChecksumVerificationAndLifecycle(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()

	// 1. Checksum mismatch must fail and leave no installed dir or leftover staging dir.
	badData, _ := makeTestTarGz(t, map[string]string{"bin/python3": "#!/bin/sh\necho hi\n"})
	rmBad := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:  root,
		Platform: "darwin-arm64",
		ArchiveFetcher: func(_ context.Context, _ RuntimePlatformArchive) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(badData)), nil
		},
	})
	if _, err := rmBad.InstallRuntime(ctx, RuntimePython); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "python")); !os.IsNotExist(err) {
		t.Fatalf("python runtime dir should not exist after checksum mismatch")
	}
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".staging-") {
			t.Fatalf("staging directory %q was not cleaned up", entry.Name())
		}
	}

	// 2. ZipSlip / path traversal archive must fail even with matching checksum.
	evilData, evilHash := makeTestTarGz(t, map[string]string{"../escape.txt": "pwned"})
	rmEvil := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:  root,
		Platform: "darwin-arm64",
		ArchiveResolver: func(_, _ string) (RuntimePlatformArchive, bool) {
			return RuntimePlatformArchive{OS: "darwin", Arch: "arm64", Format: "tar.gz", SHA256: evilHash}, true
		},
		ArchiveFetcher: func(_ context.Context, _ RuntimePlatformArchive) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(evilData)), nil
		},
	})
	if _, err := rmEvil.InstallRuntime(ctx, RuntimePython); err == nil || !strings.Contains(err.Error(), "unsafe archive path") {
		t.Fatalf("expected unsafe archive path error, got %v", err)
	}

	// 3. Valid archive installs cleanly and allows allowlisted library install/remove.
	goodData, goodHash := makeTestTarGz(t, map[string]string{"bin/python3": "#!/bin/sh\nexit 0\n"})
	var installedSpec LibrarySpec
	rmGood := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:  root,
		Platform: "darwin-arm64",
		ArchiveResolver: func(_, _ string) (RuntimePlatformArchive, bool) {
			return RuntimePlatformArchive{OS: "darwin", Arch: "arm64", Format: "tar.gz", SHA256: goodHash}, true
		},
		ArchiveFetcher: func(_ context.Context, _ RuntimePlatformArchive) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(goodData)), nil
		},
		LibraryInstaller: func(_ context.Context, _ string, spec LibrarySpec) error {
			installedSpec = spec
			return nil
		},
		LibraryRemover: func(_ context.Context, _ string, _ LibrarySpec) error {
			return nil
		},
	})
	st, err := rmGood.InstallRuntime(ctx, RuntimePython)
	if err != nil {
		t.Fatalf("InstallRuntime(python) failed: %v", err)
	}
	findRT := func(s ScriptRuntimeStatus, id string) RuntimeStatus {
		for _, rt := range s.Runtimes {
			if rt.ID == id {
				return rt
			}
		}
		t.Fatalf("runtime %q not found in status", id)
		return RuntimeStatus{}
	}
	py := findRT(st, RuntimePython)
	if !py.Installed || !py.Ready {
		t.Fatalf("expected python installed & ready: %+v", py)
	}

	st, err = rmGood.InstallLibrary(ctx, RuntimePython, "numpy")
	if err != nil {
		t.Fatalf("InstallLibrary(python, numpy) failed: %v", err)
	}
	if installedSpec.PackageSpec != "numpy==2.1.3" {
		t.Fatalf("expected pinned PackageSpec numpy==2.1.3, got %q", installedSpec.PackageSpec)
	}
	foundNumpy := false
	for _, lib := range findRT(st, RuntimePython).Libraries {
		if lib.ID == "numpy" && lib.Installed {
			foundNumpy = true
		}
	}
	if !foundNumpy {
		t.Fatalf("expected numpy to be marked installed")
	}

	st, err = rmGood.RemoveLibrary(ctx, RuntimePython, "numpy")
	if err != nil {
		t.Fatalf("RemoveLibrary(python, numpy) failed: %v", err)
	}
	for _, lib := range findRT(st, RuntimePython).Libraries {
		if lib.ID == "numpy" && lib.Installed {
			t.Fatalf("expected numpy to be uninstalled")
		}
	}

	st, err = rmGood.RemoveRuntime(ctx, RuntimePython)
	if err != nil {
		t.Fatalf("RemoveRuntime(python) failed: %v", err)
	}
	if findRT(st, RuntimePython).Installed {
		t.Fatalf("expected python uninstalled after RemoveRuntime")
	}
	if _, err := rmGood.RemoveRuntime(ctx, RuntimeGo); !errors.Is(err, ErrRuntimeValidation) {
		t.Fatalf("RemoveRuntime(go) err = %v, want ErrRuntimeValidation", err)
	}
}

func TestSubprocessEnvIsolationAndProtocol(t *testing.T) {
	t.Setenv("EDZET_HOST_SECRET_CANARY", "super-secret-value")
	t.Setenv("OPENAI_API_KEY", "sk-should-never-leak")

	root := t.TempDir()
	tempWork := t.TempDir()

	// Verify BuildPythonExecSpec isolation.
	pyBin, pyArgs, pyEnv := BuildPythonExecSpec(filepath.Join(root, "python"), tempWork)
	if !strings.HasPrefix(pyBin, filepath.Join(root, "python")) {
		t.Fatalf("python binary %q is outside managed root", pyBin)
	}
	if len(pyArgs) < 2 || pyArgs[0] != "-I" {
		t.Fatalf("python args must start with -I, got %v", pyArgs)
	}
	pyEnvMap := envToMap(pyEnv)
	if pyEnvMap["PYTHONNOUSERSITE"] != "1" || pyEnvMap["PYTHONDONTWRITEBYTECODE"] != "1" || pyEnvMap["PYTHONUTF8"] != "1" {
		t.Fatalf("missing python isolation env vars: %v", pyEnvMap)
	}
	if _, leaked := pyEnvMap["EDZET_HOST_SECRET_CANARY"]; leaked {
		t.Fatalf("host secret leaked into python env")
	}
	if _, leaked := pyEnvMap["OPENAI_API_KEY"]; leaked {
		t.Fatalf("API key leaked into python env")
	}
	if strings.Contains(pyEnvMap["PATH"], "/usr/bin") {
		t.Fatalf("host PATH leaked into python env: %q", pyEnvMap["PATH"])
	}

	// Verify BuildRExecSpec isolation.
	rBin, rArgs, rEnv := BuildRExecSpec(filepath.Join(root, "r"), tempWork)
	if !strings.HasPrefix(rBin, filepath.Join(root, "r")) {
		t.Fatalf("R binary %q is outside managed root", rBin)
	}
	if len(rArgs) < 2 || rArgs[0] != "--vanilla" {
		t.Fatalf("R args must start with --vanilla, got %v", rArgs)
	}
	rEnvMap := envToMap(rEnv)
	if rEnvMap["R_LIBS_USER"] != filepath.Join(root, "r", "library") {
		t.Fatalf("unexpected R_LIBS_USER: %q", rEnvMap["R_LIBS_USER"])
	}
	if rEnvMap["R_ENVIRON_USER"] == "" || rEnvMap["R_PROFILE_USER"] == "" {
		t.Fatalf("missing R isolation env vars: %v", rEnvMap)
	}
	if _, leaked := rEnvMap["EDZET_HOST_SECRET_CANARY"]; leaked {
		t.Fatalf("host secret leaked into R env")
	}

	// On Unix, test real subprocess execution with a fake managed binary to verify
	// stripped env, JSON matrix spill protocol, timeout enforcement, and 4 MiB output cap.
	if runtime.GOOS == "windows" {
		return
	}
	pyBinDir := filepath.Join(root, "python", "bin")
	if err := os.MkdirAll(pyBinDir, 0755); err != nil {
		t.Fatal(err)
	}
	fakePy := filepath.Join(pyBinDir, "python3")
	script := `#!/bin/sh
if [ -n "$EDZET_HOST_SECRET_CANARY" ] || [ -n "$OPENAI_API_KEY" ]; then
  printf '{"ok":false,"error":"SECRET_LEAKED"}'
  exit 0
fi
INPUT=$(/bin/cat)
case "$INPUT" in
  *TIMEOUT_TEST*)
    exec /bin/sleep 5
    ;;
  *OVERFLOW_TEST*)
    /usr/bin/head -c 5000000 /dev/zero | /usr/bin/tr '\0' 'A'
    ;;
  *)
    printf '{"ok":true,"matrix":[[10,20],[30,40]],"stdout":"ok"}'
    ;;
esac
`
	if err := os.WriteFile(fakePy, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	rm := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:       root,
		ScriptTimeout: 5 * time.Second,
	})
	runner := rm.ScriptRunner(context.Background())

	// Normal matrix response + zero secret leak.
	wb := NewWorkbook("Sheet1", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": `=PY("df_result")`,
		"C1": `=SUM(A1#)`,
	}
	e := NewEvaluatorWithOptions(wb, EvalOptions{ScriptRunner: runner})
	checkValue(t, "A1", e.Value(0, mustCell(t, "A1")), 10.0)
	checkValue(t, "B1", e.Value(0, mustCell(t, "B1")), 20.0)
	checkValue(t, "A2", e.Value(0, mustCell(t, "A2")), 30.0)
	checkValue(t, "B2", e.Value(0, mustCell(t, "B2")), 40.0)
	checkValue(t, "C1", e.Value(0, mustCell(t, "C1")), 100.0)

	// Timeout enforcement.
	rmShort := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:       root,
		ScriptTimeout: 200 * time.Millisecond,
	})
	timeoutRes := rmShort.ScriptRunner(context.Background())(ScriptRequest{Lang: RuntimePython, Code: "TIMEOUT_TEST"})
	if !strings.Contains(timeoutRes.Error, "timed out") {
		t.Fatalf("expected timeout error, got %+v", timeoutRes)
	}

	// Output size limit enforcement (> 4 MiB).
	overflowRes := runner(ScriptRequest{Lang: RuntimePython, Code: "OVERFLOW_TEST"})
	if !strings.Contains(overflowRes.Error, "exceeded") {
		t.Fatalf("expected output limit error, got %+v", overflowRes)
	}
}

func envToMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok {
			out[k] = v
		}
	}
	return out
}

func TestScriptXlfnRoundTripAndFingerprintParity(t *testing.T) {
	for expr, want := range map[string]string{
		`GO("1+1")`:         `_xlfn.GO("1+1")`,
		`PYTHON("1+1",A1)`:  `_xlfn.PYTHON("1+1",A1)`,
		`PY("1+1",A1:A3)`:   `_xlfn.PY("1+1",A1:A3)`,
		`R("sum(arg1)",A1)`: `_xlfn.R("sum(arg1)",A1)`,
	} {
		if got := addXlfnPrefixes(expr); got != want {
			t.Errorf("addXlfnPrefixes(%q) = %q, want %q", expr, got, want)
		}
		if back := stripXlfnPrefixes(want); back != expr {
			t.Errorf("stripXlfnPrefixes(%q) = %q, want %q", want, back, expr)
		}
	}

	// Deterministic fingerprint check (same golden vector checked in spreadsheets.test.mjs).
	v9 := ScriptValue{Kind: "number", Num: 9}
	const wantFP = "v1:2436891d070f8059b00e8867a17710131ac4532b657fba58720363948d381fd5"
	fp := ScriptFingerprint("go", `math.Sqrt(arg1) + 1`, []ScriptArg{{Scalar: &v9}}, nil)
	if fp != wantFP {
		t.Fatalf("fingerprint = %q, want %q", fp, wantFP)
	}
}

// Echo the wire payload through real managed processes. Neither executable is
// looked up in PATH, and the result must survive without scalar conversion.
func TestStructuredScriptProtocol(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("synthetic managed runtimes use shell scripts")
	}
	for lang, name := range map[string]string{RuntimePython: "python3", RuntimeR: "Rscript"} {
		t.Run(lang, func(t *testing.T) {
			manager := NewRuntimeManager(RuntimeManagerOptions{RootDir: t.TempDir()})
			dir := manager.RuntimeDir(lang)
			bin := filepath.Join(dir, "bin", name)
			if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
				t.Fatal(err)
			}
			const echo = `#!/bin/sh
printf '{"ok":true,"value":'
/bin/cat
printf '}'`
			if err := os.WriteFile(bin, []byte(echo), 0700); err != nil {
				t.Fatal(err)
			}
			input := map[string]any{"nested": []any{3.5, true, nil, "އ"}}
			args := []any{nil, input, false}
			req := ScriptRequest{Lang: lang, Code: "input", JSON: &ScriptBindings{Input: input, Args: args}}
			run := manager.ScriptRunner(t.Context())
			if res := run(req); !strings.Contains(res.Error, "not installed") {
				t.Fatal("ran unmanaged binary without a manifest", res)
			}
			if err := writeRuntimeManifest(dir, runtimeManifest{RuntimeID: lang}); err != nil {
				t.Fatal(err)
			}
			res := run(req)
			wire, ok := res.JSONValue.(map[string]any)
			if res.Error != "" || !ok || wire["structured"] != true || wire["code"] != req.Code || !reflect.DeepEqual(wire["input"], input) || !reflect.DeepEqual(wire["args"], args) {
				t.Fatalf("structured request did not round-trip: %+v", res)
			}
			outside := filepath.Join(t.TempDir(), name)
			if err := os.Rename(bin, outside); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, bin); err != nil {
				t.Fatal(err)
			}
			if res := run(req); !strings.Contains(res.Error, "not installed") {
				t.Fatal("ran interpreter outside the managed installation", res)
			}
		})
	}
}
