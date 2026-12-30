package spreadsheets

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMockScriptWorkerHelper is a deterministic cross-platform worker process
// invoked by unit tests and benchmarks via os.Args[0]. It returns immediately
// during normal `go test` runs unless EDZET_MOCK_SCRIPT_WORKER=1 is set.
func TestMockScriptWorkerHelper(t *testing.T) {
	if os.Getenv("EDZET_MOCK_SCRIPT_WORKER") != "1" {
		return
	}
	if os.Getenv("EDZET_MOCK_ONESHOT") == "1" {
		raw, _ := io.ReadAll(os.Stdin)
		var req scriptWirePayload
		_ = json.Unmarshal(raw, &req)
		resp := scriptWireResponse{
			OK:     true,
			Value:  float64(os.Getpid()),
			Stdout: "oneshot:" + req.Code,
		}
		out, _ := json.Marshal(resp)
		_, _ = os.Stdout.Write(out)
		os.Exit(0)
	}

	proto := protoBinary
	if os.Getenv("EDZET_MOCK_PROTO") == "text" {
		proto = protoTextFramed
	}

	hs, _ := json.Marshal(workerHandshake{Ready: true, PID: os.Getpid(), Protocol: 1})
	if err := writeFrame(os.Stdout, proto, hs); err != nil {
		os.Exit(1)
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		raw, err := readFrame(reader, proto, 16<<20)
		if err != nil {
			os.Exit(0)
		}
		var req scriptWirePayload
		if err := json.Unmarshal(raw, &req); err != nil {
			resp, _ := json.Marshal(scriptWireResponse{OK: false, Error: "bad json"})
			_ = writeFrame(os.Stdout, proto, resp)
			continue
		}

		var resp scriptWireResponse
		switch {
		case req.Code == "PID":
			resp = scriptWireResponse{OK: true, Value: float64(os.Getpid()), Stdout: fmt.Sprintf("pid=%d", os.Getpid())}
		case req.Code == "MATRIX":
			resp = scriptWireResponse{OK: true, Matrix: [][]any{{1.0, 2.0}, {3.0, 4.0}}, Stdout: "matrix-ok"}
		case req.Code == "ECHO":
			if req.Structured {
				resp = scriptWireResponse{
					OK: true,
					Value: map[string]any{
						"input": req.Input,
						"args":  req.Args,
						"xl":    req.XL,
						"pid":   float64(os.Getpid()),
					},
					Stdout: "echo-ok",
				}
			} else {
				resp = scriptWireResponse{OK: true, Value: req.Args[0], Stdout: "echo-scalar"}
			}
		case req.Code == "STDERR_AND_OK":
			fmt.Fprintln(os.Stderr, "harmless warning on stderr")
			resp = scriptWireResponse{OK: true, Value: float64(os.Getpid())}
		case strings.HasPrefix(req.Code, "ERROR:"):
			resp = scriptWireResponse{OK: false, Error: strings.TrimPrefix(req.Code, "ERROR:"), Stdout: "before-err"}
		case strings.HasPrefix(req.Code, "SLEEP:"):
			ms, _ := strconv.Atoi(strings.TrimPrefix(req.Code, "SLEEP:"))
			time.Sleep(time.Duration(ms) * time.Millisecond)
			resp = scriptWireResponse{OK: true, Value: float64(os.Getpid())}
		case req.Code == "CRASH":
			fmt.Fprintln(os.Stderr, "simulated worker crash")
			os.Exit(2)
		case req.Code == "BADFRAME":
			_, _ = os.Stdout.WriteString("CORRUPTED_NON_FRAME_OUTPUT\n")
			os.Exit(0)
		case strings.HasPrefix(req.Code, "OVERSIZE:"):
			n, _ := strconv.Atoi(strings.TrimPrefix(req.Code, "OVERSIZE:"))
			if n < 64 {
				n = 64
			}
			resp = scriptWireResponse{OK: true, Value: strings.Repeat("X", n)}
		default:
			resp = scriptWireResponse{OK: true, Value: req.Code}
		}

		out, _ := json.Marshal(resp)
		if err := writeFrame(os.Stdout, proto, out); err != nil {
			os.Exit(1)
		}
	}
}

func newMockPool(t testing.TB, cfg ScriptPoolConfig, proto workerProtocol) (*ScriptWorkerPool, string, string) {
	t.Helper()
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runtimeDir := filepath.Join(t.TempDir(), "mock-runtime")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		t.Fatal(err)
	}
	protoEnv := "binary"
	if proto == protoTextFramed {
		protoEnv = "text"
	}
	cfg.CustomSpecBuilder = func(_, _, _, tempWork string) ([]string, []string, workerProtocol, error) {
		args := []string{"-test.run=^TestMockScriptWorkerHelper$"}
		env := append(os.Environ(),
			"EDZET_MOCK_SCRIPT_WORKER=1",
			"EDZET_MOCK_PROTO="+protoEnv,
			"TMPDIR="+tempWork,
		)
		return args, env, proto, nil
	}
	pool := NewScriptWorkerPool(cfg)
	t.Cleanup(func() { _ = pool.Close() })
	return pool, runtimeDir, testBin
}

func mustMockCall(t testing.TB, pool *ScriptWorkerPool, lang, runtimeDir, binPath string, req ScriptRequest) (ScriptResult, int) {
	t.Helper()
	payload, err := buildScriptWirePayload(req)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	poolRes, _, execErr := pool.exec(ctx, lang, runtimeDir, binPath, payload)
	if execErr != nil {
		t.Fatalf("pool.exec(%q) failed: %v (stderr=%q)", req.Code, execErr, poolRes.Stderr)
	}
	res, ok := parseScriptWireResponse(lang, poolRes.RawResponse, req.JSON != nil)
	if !ok {
		t.Fatalf("invalid wire response: %s", string(poolRes.RawResponse))
	}
	return res, poolRes.WorkerPID
}

func TestScriptPoolMockBinaryAndTextProtocols(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lang  string
		proto workerProtocol
	}{
		{"binary_python", RuntimePython, protoBinary},
		{"text_r", RuntimeR, protoTextFramed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{MaxWorkersPerKey: 2}, tc.proto)

			// 1. Scalar + PID reuse across calls.
			res1, pid1 := mustMockCall(t, pool, tc.lang, runtimeDir, bin, ScriptRequest{Code: "PID"})
			res2, pid2 := mustMockCall(t, pool, tc.lang, runtimeDir, bin, ScriptRequest{Code: "PID"})
			if res1.Error != "" || res2.Error != "" {
				t.Fatalf("unexpected error: %+v / %+v", res1, res2)
			}
			if pid1 <= 0 || pid1 != pid2 {
				t.Fatalf("expected warm worker reuse: pid1=%d pid2=%d", pid1, pid2)
			}
			if res1.Value == nil || int(res1.Value.Num) != pid1 {
				t.Fatalf("unexpected scalar value: %+v (want pid %d)", res1.Value, pid1)
			}
			if res1.Stdout != fmt.Sprintf("pid=%d", pid1) {
				t.Fatalf("stdout = %q, want pid=%d", res1.Stdout, pid1)
			}

			// 2. Matrix output.
			matRes, pid3 := mustMockCall(t, pool, tc.lang, runtimeDir, bin, ScriptRequest{Code: "MATRIX"})
			if pid3 != pid1 || len(matRes.Matrix) != 2 || matRes.Matrix[1][1].Num != 4 {
				t.Fatalf("unexpected matrix result (pid=%d): %+v", pid3, matRes)
			}

			// 3. Structured JSON + Unicode / Dhivehi (Thaana) UTF-8 byte lengths.
			input := map[string]any{"greeting": "ދިވެހި", "nums": []any{1.5, 2.5}}
			echoReq := ScriptRequest{
				Code: "ECHO",
				JSON: &ScriptBindings{Input: input, Args: []any{"އ", true}},
			}
			echoRes, pid4 := mustMockCall(t, pool, tc.lang, runtimeDir, bin, echoReq)
			if pid4 != pid1 || echoRes.Error != "" {
				t.Fatalf("structured echo failed: %+v", echoRes)
			}
			gotMap, ok := echoRes.JSONValue.(map[string]any)
			if !ok || !reflect.DeepEqual(gotMap["input"], input) {
				t.Fatalf("structured round-trip mismatch: %#v", echoRes.JSONValue)
			}

			// 4. Script error does NOT kill warm worker.
			errRes, pid5 := mustMockCall(t, pool, tc.lang, runtimeDir, bin, ScriptRequest{Code: "ERROR:ValueError: bad input"})
			if pid5 != pid1 || errRes.Error != "ValueError: bad input" || errRes.Stdout != "before-err" {
				t.Fatalf("unexpected error result: pid=%d res=%+v", pid5, errRes)
			}

			// 5. Stderr output does NOT corrupt framing.
			stderrRes, pid6 := mustMockCall(t, pool, tc.lang, runtimeDir, bin, ScriptRequest{Code: "STDERR_AND_OK"})
			if pid6 != pid1 || stderrRes.Error != "" || int(stderrRes.Value.Num) != pid1 {
				t.Fatalf("stderr corrupted worker: pid=%d res=%+v", pid6, stderrRes)
			}

			st := pool.Stats()
			if st.Spawns != 1 || st.Reuses < 5 {
				t.Fatalf("expected 1 spawn and >=5 reuses, got %+v", st)
			}
		})
	}
}

func TestScriptPoolMaxCallsRecycling(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey:  1,
		MaxCallsPerWorker: 3,
	}, protoBinary)

	pids := make([]int, 7)
	for i := range pids {
		res, pid := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
		if res.Error != "" {
			t.Fatalf("call %d failed: %+v", i, res)
		}
		pids[i] = pid
	}

	// Calls 0, 1, 2 share worker 1; calls 3, 4, 5 share worker 2; call 6 spawns worker 3.
	if pids[0] != pids[1] || pids[1] != pids[2] {
		t.Fatalf("expected same PID within maxCalls=3, got %v", pids[:3])
	}
	if pids[3] == pids[2] {
		t.Fatalf("expected worker recycle after 3 calls, got same PID %d (%v)", pids[3], pids)
	}
	if pids[3] != pids[4] || pids[4] != pids[5] {
		t.Fatalf("expected same PID for calls 4-6, got %v", pids[3:6])
	}
	if pids[6] == pids[5] {
		t.Fatalf("expected second recycle on call 7, got %v", pids)
	}

	st := pool.Stats()
	if st.Spawns != 3 || st.Recycles != 2 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}

func TestScriptPoolTimeoutKillsAndReplacesWorker(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey: 1,
	}, protoBinary)

	_, pidBefore := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})

	// Run a call that exceeds its timeout -> worker must be killed immediately.
	payload, _ := buildScriptWirePayload(ScriptRequest{Code: "SLEEP:5000"})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := pool.exec(ctx, RuntimePython, runtimeDir, bin, payload)
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout took too long to kill worker: %v", elapsed)
	}

	// Next call must spawn a brand-new worker (new PID) and succeed immediately.
	resAfter, pidAfter := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if resAfter.Error != "" {
		t.Fatalf("call after timeout failed: %+v", resAfter)
	}
	if pidAfter == pidBefore {
		t.Fatalf("tainted timed-out worker %d was returned to pool!", pidBefore)
	}
}

func TestScriptPoolCrashAndMalformedFrameRecovery(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey: 1,
	}, protoBinary)

	_, pid1 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})

	// 1. Mid-call crash (process exits with code 2 and stderr message).
	crashPayload, _ := buildScriptWirePayload(ScriptRequest{Code: "CRASH"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	poolRes, _, err := pool.exec(ctx, RuntimePython, runtimeDir, bin, crashPayload)
	if err == nil {
		t.Fatalf("expected error on worker crash, got nil")
	}
	if !strings.Contains(poolRes.Stderr, "simulated worker crash") {
		t.Fatalf("expected captured stderr from crash, got %q", poolRes.Stderr)
	}

	// Next call spawns a fresh worker cleanly.
	_, pid2 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if pid2 == pid1 {
		t.Fatalf("expected new worker after crash, got same PID %d", pid2)
	}

	// 2. Malformed frame on stdout kills & recycles worker.
	badPayload, _ := buildScriptWirePayload(ScriptRequest{Code: "BADFRAME"})
	_, _, err = pool.exec(ctx, RuntimePython, runtimeDir, bin, badPayload)
	if !errors.Is(err, errBadProtocolMagic) {
		t.Fatalf("expected errBadProtocolMagic on malformed frame, got %v", err)
	}

	_, pid3 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if pid3 == pid2 {
		t.Fatalf("expected new worker after malformed frame, got same PID %d", pid3)
	}
}

func TestScriptPoolOversizedResponseRecyclesWorker(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey: 1,
		MaxOutputBytes:   1024,
	}, protoBinary)

	_, pid1 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})

	bigPayload, _ := buildScriptWirePayload(ScriptRequest{Code: "OVERSIZE:4096"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := pool.exec(ctx, RuntimePython, runtimeDir, bin, bigPayload)
	if !errors.Is(err, errResponseTooLarge) {
		t.Fatalf("expected errResponseTooLarge, got %v", err)
	}

	_, pid2 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if pid2 == pid1 {
		t.Fatalf("expected worker recycle after oversized response, got same PID %d", pid2)
	}
}

func TestScriptPoolIdleReaperAndClose(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey: 2,
		IdleTimeout:      120 * time.Millisecond,
		ReapInterval:     30 * time.Millisecond,
	}, protoBinary)

	_, pid1 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if st := pool.Stats(); st.IdleWorkers != 1 {
		t.Fatalf("expected 1 idle worker, got %+v", st)
	}

	// Wait for background reaper to evict the idle worker.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := pool.Stats(); st.IdleWorkers == 0 && st.Reaped >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st := pool.Stats(); st.IdleWorkers != 0 || st.Reaped < 1 {
		t.Fatalf("idle worker was not reaped: %+v", st)
	}

	// Next call spawns a fresh worker.
	_, pid2 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if pid2 == pid1 {
		t.Fatalf("expected fresh worker after idle reap, got same PID %d", pid2)
	}

	// Close shuts down idle workers cleanly and rejects future calls.
	if err := pool.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if st := pool.Stats(); st.IdleWorkers != 0 || st.Buckets != 0 {
		t.Fatalf("expected 0 idle workers & buckets after Close, got %+v", st)
	}
	payload, _ := buildScriptWirePayload(ScriptRequest{Code: "PID"})
	if _, _, err := pool.exec(context.Background(), RuntimePython, runtimeDir, bin, payload); !errors.Is(err, errPoolClosed) {
		t.Fatalf("expected errPoolClosed after Close, got %v", err)
	}
}

func TestScriptPoolManifestChangeInvalidatesWorkers(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey: 1,
	}, protoBinary)

	if err := writeRuntimeManifest(runtimeDir, runtimeManifest{RuntimeID: filepath.Base(runtimeDir), Libraries: []string{"numpy"}}); err != nil {
		t.Fatal(err)
	}
	_, pid1 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	_, pid2 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if pid1 != pid2 {
		t.Fatalf("expected reuse before manifest change: %d vs %d", pid1, pid2)
	}

	// Simulate installing another library (updates manifest.json).
	if err := writeRuntimeManifest(runtimeDir, runtimeManifest{RuntimeID: filepath.Base(runtimeDir), Libraries: []string{"numpy", "pandas"}}); err != nil {
		t.Fatal(err)
	}
	_, pid3 := mustMockCall(t, pool, RuntimePython, runtimeDir, bin, ScriptRequest{Code: "PID"})
	if pid3 == pid1 {
		t.Fatalf("expected fresh worker after manifest.json update, got same PID %d", pid3)
	}
}

func TestScriptPoolConcurrencyRace(t *testing.T) {
	pool, runtimeDir, bin := newMockPool(t, ScriptPoolConfig{
		MaxWorkersPerKey:  3,
		MaxCallsPerWorker: 7,
		IdleTimeout:       5 * time.Second,
	}, protoBinary)

	const workers = 12
	const callsPerWorker = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*callsPerWorker)

	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < callsPerWorker; i++ {
				switch {
				case (id+i)%19 == 0:
					// Exercise concurrent crash + recycle.
					payload, _ := buildScriptWirePayload(ScriptRequest{Code: "CRASH"})
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_, _, err := pool.exec(ctx, RuntimePython, runtimeDir, bin, payload)
					cancel()
					if err == nil {
						errCh <- fmt.Errorf("goroutine %d iter %d: expected crash error", id, i)
					}
				case (id+i)%23 == 0:
					// Exercise concurrent timeout + kill + recycle.
					payload, _ := buildScriptWirePayload(ScriptRequest{Code: "SLEEP:2000"})
					ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
					_, _, err := pool.exec(ctx, RuntimePython, runtimeDir, bin, payload)
					cancel()
					if !errors.Is(err, context.DeadlineExceeded) {
						errCh <- fmt.Errorf("goroutine %d iter %d: expected DeadlineExceeded, got %v", id, i, err)
					}
				default:
					want := fmt.Sprintf("val-%d-%d", id, i)
					payload, _ := buildScriptWirePayload(ScriptRequest{Code: want})
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					res, _, err := pool.exec(ctx, RuntimePython, runtimeDir, bin, payload)
					cancel()
					if err != nil {
						errCh <- fmt.Errorf("goroutine %d iter %d: unexpected err %v", id, i, err)
						continue
					}
					parsed, ok := parseScriptWireResponse(RuntimePython, res.RawResponse, false)
					if !ok || parsed.Error != "" || parsed.Value == nil || parsed.Value.Text != want {
						errCh <- fmt.Errorf("goroutine %d iter %d: got %+v, want %q", id, i, parsed, want)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatalf("pool.Close failed: %v", err)
	}
}

// installManagedWrapper installs a tiny regular executable wrapper inside a
// temp managed runtime directory that delegates to a host interpreter (e.g.
// python3 or Rscript) while keeping runtimeBinaryPath's confinement check happy.
func installManagedWrapper(t testing.TB, root, lang, hostBin string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell wrapper helper is Unix-only")
	}
	dir := filepath.Join(root, lang)
	binName := "python3"
	if lang == RuntimeR {
		binName = "Rscript"
	}
	binPath := filepath.Join(dir, "bin", binName)
	if err := os.MkdirAll(filepath.Dir(binPath), 0700); err != nil {
		t.Fatal(err)
	}
	wrapper := fmt.Sprintf("#!/bin/sh\nexec %q \"$@\"\n", hostBin)
	if err := os.WriteFile(binPath, []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntimeManifest(dir, runtimeManifest{RuntimeID: lang}); err != nil {
		t.Fatal(err)
	}
	return binPath
}

func TestScriptPoolRealPythonParityAndIsolation(t *testing.T) {
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed in PATH")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell wrapper test is Unix-only")
	}

	root := t.TempDir()
	installManagedWrapper(t, root, RuntimePython, pyBin)

	rm := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:       root,
		ScriptTimeout: 5 * time.Second,
	})
	t.Cleanup(rm.CloseScriptPool)

	// 1. Functional parity through Evaluator: =PYTHON(), =PY(), args, xl(), spill, print().
	wb := NewWorkbook("Sheet1", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": "10",
		"A2": "20",
		"A3": "30",
		"B1": `=PYTHON("sum(xl('A1:A3')) + arg1", 5)`,
		"B2": "=PY(\"x = arg1 * 2\nprint('hello-py')\nx + 1\", A1)",
		"D1": `=PYTHON("[[1, 2], [3, 4]]")`,
		"F1": `=SUM(D1#)`,
	}
	e := NewEvaluatorWithOptions(wb, EvalOptions{ScriptRunner: rm.ScriptRunner(context.Background())})
	checkValue(t, "B1", e.Value(0, mustCell(t, "B1")), 65.0)
	checkValue(t, "B2", e.Value(0, mustCell(t, "B2")), 21.0)
	checkValue(t, "D1", e.Value(0, mustCell(t, "D1")), 1.0)
	checkValue(t, "E2", e.Value(0, mustCell(t, "E2")), 4.0)
	checkValue(t, "F1", e.Value(0, mustCell(t, "F1")), 10.0)

	// 2. Per-cell state isolation on the SAME warm Python worker PID.
	pool := NewScriptWorkerPool(ScriptPoolConfig{
		MaxWorkersPerKey:  1,
		MaxCallsPerWorker: 10,
	})
	t.Cleanup(func() { _ = pool.Close() })

	runPy := func(ctx context.Context, req ScriptRequest) ScriptResult {
		req.Lang = RuntimePython
		return rm.runSubprocessWithPool(ctx, pool, RuntimePython, req)
	}

	// Cell A attempts to leak globals, env vars, sys.path, cwd, temp files, raw fd 1 output, and stdin reads.
	cellACode := `
import os, sys
leaked_secret = "SHOULD_NOT_LEAK"
os.environ["EDZET_LEAK_TEST"] = "leaked"
sys.path.append("/tmp/edzet_fake_path_leak")
with open("cell_a_temp.txt", "w") as f:
    f.write("dirty")
os.chdir("..")
os.write(1, b"RAW_FD1_CORRUPTION_ATTEMPT\n")
stdin_attempt = sys.stdin.read()
print("captured-print-from-cell-a")
[os.getpid(), stdin_attempt]
`
	resA := runPy(context.Background(), ScriptRequest{Code: cellACode})
	if resA.Error != "" {
		t.Fatalf("cell A failed: %+v", resA)
	}
	if len(resA.Matrix) != 2 || resA.Matrix[1][0].Text != "" {
		t.Fatalf("unexpected cell A result: %+v", resA)
	}
	if !strings.Contains(resA.Stdout, "captured-print-from-cell-a") {
		t.Fatalf("cell A stdout missing print output: %q", resA.Stdout)
	}
	pidA := int(resA.Matrix[0][0].Num)

	// Cell B must execute on the SAME warm PID with zero leaked state from Cell A.
	cellBCode := `
import os, sys
assert "leaked_secret" not in globals(), "global leaked"
assert "leaked_secret" not in locals(), "local leaked"
assert "EDZET_LEAK_TEST" not in os.environ, "env leaked"
assert "/tmp/edzet_fake_path_leak" not in sys.path, "sys.path leaked"
assert not os.path.exists("cell_a_temp.txt"), "temp file leaked"
os.getpid()
`
	resB := runPy(context.Background(), ScriptRequest{Code: cellBCode})
	if resB.Error != "" {
		t.Fatalf("cell B isolation assertion failed: %+v", resB)
	}
	pidB := int(resB.Value.Num)
	if pidB != pidA {
		t.Fatalf("expected cell B to reuse warm worker PID %d, got %d", pidA, pidB)
	}

	// 3. Structured JSON with Dhivehi/Unicode + syntax/runtime error handling.
	structRes := runPy(context.Background(), ScriptRequest{
		Code: `{"text": input["text"], "sum": args[0] + args[1]}`,
		JSON: &ScriptBindings{Input: map[string]any{"text": "އެޑްޒެޓް"}, Args: []any{2.5, 3.5}},
	})
	if structRes.Error != "" {
		t.Fatalf("structured python call failed: %+v", structRes)
	}
	mVal, ok := structRes.JSONValue.(map[string]any)
	if !ok || mVal["text"] != "އެޑްޒެޓް" || mVal["sum"] != 6.0 {
		t.Fatalf("unexpected structured result: %#v", structRes.JSONValue)
	}

	errRes := runPy(context.Background(), ScriptRequest{Code: "1 / 0"})
	if !strings.Contains(errRes.Error, "ZeroDivisionError") {
		t.Fatalf("expected ZeroDivisionError, got %+v", errRes)
	}

	// 4. Timeout kills real Python worker and next call gets a fresh PID.
	shortCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	rmShort := NewRuntimeManager(RuntimeManagerOptions{RootDir: root, ScriptTimeout: 150 * time.Millisecond})
	timeoutRes := rmShort.runSubprocessWithPool(shortCtx, pool, RuntimePython, ScriptRequest{
		Lang: RuntimePython,
		Code: "import time; time.sleep(5); 1",
	})
	if !strings.Contains(timeoutRes.Error, "timed out") {
		t.Fatalf("expected python timeout error, got %+v", timeoutRes)
	}
	afterTimeout := runPy(context.Background(), ScriptRequest{Code: "import os; os.getpid()"})
	if afterTimeout.Error != "" || int(afterTimeout.Value.Num) == pidA {
		t.Fatalf("expected fresh worker PID after timeout (old=%d), got %+v", pidA, afterTimeout)
	}

	// 5. Hard crash (os._exit) replaces real Python worker cleanly.
	pidBeforeCrash := int(afterTimeout.Value.Num)
	crashRes := runPy(context.Background(), ScriptRequest{Code: "import os; os._exit(1)"})
	if crashRes.Error == "" {
		t.Fatalf("expected error on os._exit(1), got %+v", crashRes)
	}
	afterCrash := runPy(context.Background(), ScriptRequest{Code: "import os; os.getpid()"})
	if afterCrash.Error != "" || int(afterCrash.Value.Num) == pidBeforeCrash {
		t.Fatalf("expected fresh worker PID after crash (old=%d), got %+v", pidBeforeCrash, afterCrash)
	}

	// 6. Oversized response (> 4 MiB) rejects cleanly and recycles worker.
	pidBeforeBig := int(afterCrash.Value.Num)
	bigRes := runPy(context.Background(), ScriptRequest{Code: `"A" * (5 * 1024 * 1024)`})
	if !strings.Contains(bigRes.Error, "exceeded") {
		t.Fatalf("expected output limit error, got %+v", bigRes)
	}
	afterBig := runPy(context.Background(), ScriptRequest{Code: "import os; os.getpid()"})
	if afterBig.Error != "" || int(afterBig.Value.Num) == pidBeforeBig {
		t.Fatalf("expected fresh worker PID after oversized output (old=%d), got %+v", pidBeforeBig, afterBig)
	}
}

func TestScriptPoolRealRParityAndIsolation(t *testing.T) {
	rBin, err := exec.LookPath("Rscript")
	if err != nil {
		t.Skip("Rscript not installed in PATH")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell wrapper test is Unix-only")
	}

	root := t.TempDir()
	installManagedWrapper(t, root, RuntimeR, rBin)

	rm := NewRuntimeManager(RuntimeManagerOptions{
		RootDir:       root,
		ScriptTimeout: 5 * time.Second,
	})
	pool := NewScriptWorkerPool(ScriptPoolConfig{
		MaxWorkersPerKey:  1,
		MaxCallsPerWorker: 10,
	})
	t.Cleanup(func() { _ = pool.Close() })

	runR := func(req ScriptRequest) ScriptResult {
		req.Lang = RuntimeR
		return rm.runSubprocessWithPool(context.Background(), pool, RuntimeR, req)
	}

	// Cell A writes into .GlobalEnv via <<- and prints via cat().
	resA := runR(ScriptRequest{Code: `leaked_global <<- 99; cat("hello-r\n"); Sys.getpid()`})
	if resA.Error != "" || resA.Value == nil {
		t.Fatalf("R cell A failed: %+v", resA)
	}
	if !strings.Contains(resA.Stdout, "hello-r") {
		t.Fatalf("expected captured cat() output, got %q", resA.Stdout)
	}
	pidA := int(resA.Value.Num)

	// Cell B must reuse the SAME R PID while .GlobalEnv is clean.
	resB := runR(ScriptRequest{Code: `if (exists("leaked_global", envir = .GlobalEnv)) stop("leaked"); Sys.getpid()`})
	if resB.Error != "" || resB.Value == nil {
		t.Fatalf("R cell B isolation failed: %+v", resB)
	}
	if int(resB.Value.Num) != pidA {
		t.Fatalf("expected R warm worker reuse PID %d, got %v", pidA, resB.Value.Num)
	}
}

func BenchmarkScriptPythonColdSpawn(b *testing.B) {
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		b.Skip("python3 not installed in PATH")
	}
	if runtime.GOOS == "windows" {
		b.Skip("shell wrapper benchmark is Unix-only")
	}
	root := b.TempDir()
	binPath := installManagedWrapper(b, root, RuntimePython, pyBin)
	runtimeDir := filepath.Join(root, RuntimePython)
	payload, err := buildScriptWirePayload(ScriptRequest{Lang: RuntimePython, Code: "sum(range(100))"})
	if err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		res := runSubprocessOneShot(ctx, RuntimePython, runtimeDir, binPath, payload, false, 5*time.Second, time.Now())
		cancel()
		if res.Error != "" || res.Value == nil || res.Value.Num != 4950 {
			b.Fatalf("cold python failed: %+v", res)
		}
	}
}

func BenchmarkScriptPythonWarmPool(b *testing.B) {
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		b.Skip("python3 not installed in PATH")
	}
	if runtime.GOOS == "windows" {
		b.Skip("shell wrapper benchmark is Unix-only")
	}
	root := b.TempDir()
	installManagedWrapper(b, root, RuntimePython, pyBin)
	rm := NewRuntimeManager(RuntimeManagerOptions{RootDir: root, ScriptTimeout: 5 * time.Second})
	pool := NewScriptWorkerPool(ScriptPoolConfig{MaxWorkersPerKey: 1, MaxCallsPerWorker: 10000})
	b.Cleanup(func() { _ = pool.Close() })

	req := ScriptRequest{Lang: RuntimePython, Code: "sum(range(100))"}
	// Prime one warm worker before timing steady-state per-cell execution.
	if res := rm.runSubprocessWithPool(context.Background(), pool, RuntimePython, req); res.Error != "" {
		b.Fatalf("warmup failed: %+v", res)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := rm.runSubprocessWithPool(context.Background(), pool, RuntimePython, req)
		if res.Error != "" || res.Value == nil || res.Value.Num != 4950 {
			b.Fatalf("warm python failed: %+v", res)
		}
	}
}

func BenchmarkScriptMockColdSpawn(b *testing.B) {
	testBin, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	payload, err := buildScriptWirePayload(ScriptRequest{Lang: RuntimePython, Code: "PID"})
	if err != nil {
		b.Fatal(err)
	}
	env := append(os.Environ(), "EDZET_MOCK_SCRIPT_WORKER=1", "EDZET_MOCK_ONESHOT=1")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cmd := exec.Command(testBin, "-test.run=^TestMockScriptWorkerHelper$")
		cmd.Env = env
		cmd.Stdin = strings.NewReader(string(payload))
		out, err := cmd.Output()
		if err != nil {
			b.Fatalf("mock cold spawn failed: %v", err)
		}
		if _, ok := parseScriptWireResponse(RuntimePython, out, false); !ok {
			b.Fatalf("invalid mock cold output: %s", string(out))
		}
	}
}

func BenchmarkScriptMockWarmPool(b *testing.B) {
	pool, runtimeDir, bin := newMockPool(b, ScriptPoolConfig{
		MaxWorkersPerKey:  1,
		MaxCallsPerWorker: 100000,
	}, protoBinary)
	payload, err := buildScriptWirePayload(ScriptRequest{Lang: RuntimePython, Code: "PID"})
	if err != nil {
		b.Fatal(err)
	}
	// Prime warm worker.
	if _, _, err := pool.exec(context.Background(), RuntimePython, runtimeDir, bin, payload); err != nil {
		b.Fatalf("warmup failed: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, _, err := pool.exec(context.Background(), RuntimePython, runtimeDir, bin, payload)
		if err != nil {
			b.Fatalf("warm mock call failed: %v", err)
		}
		if _, ok := parseScriptWireResponse(RuntimePython, res.RawResponse, false); !ok {
			b.Fatalf("invalid mock warm output: %s", string(res.RawResponse))
		}
	}
}
