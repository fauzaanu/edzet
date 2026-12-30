package spreadsheets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	defaultScriptTimeout = 5 * time.Second
	maxScriptOutputBytes = 4 << 20 // 4 MiB stdout/stderr cap
)

// BuildPythonExecSpec constructs the exact binary path, arguments, and minimal
// stripped environment for Edzet's managed Python runtime. It never inspects
// os.Environ() or the host PATH.
func BuildPythonExecSpec(runtimeDir, tempWork string) (binPath string, args []string, env []string) {
	binPath = findPythonBinary(runtimeDir)
	if binPath == "" {
		if runtime.GOOS == "windows" {
			binPath = filepath.Join(runtimeDir, "python.exe")
		} else {
			binPath = filepath.Join(runtimeDir, "bin", "python3")
		}
	}
	binDir := filepath.Dir(binPath)
	venvSite := filepath.Join(runtimeDir, "venv", "site-packages")
	args = []string{"-I", "-c", pythonBridgeScript}
	env = []string{
		"PATH=" + binDir,
		"HOME=" + tempWork,
		"TMPDIR=" + tempWork,
		"TEMP=" + tempWork,
		"TMP=" + tempWork,
		"PYTHONNOUSERSITE=1",
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONUTF8=1",
		"EDZET_VENV_SITE=" + venvSite,
	}
	return binPath, args, env
}

// BuildRExecSpec constructs the exact binary path, arguments, and minimal
// stripped environment for Edzet's managed R runtime. It never inspects
// os.Environ() or the host PATH.
func BuildRExecSpec(runtimeDir, tempWork string) (binPath string, args []string, env []string) {
	binPath = findRscriptBinary(runtimeDir)
	if binPath == "" {
		if runtime.GOOS == "windows" {
			binPath = filepath.Join(runtimeDir, "bin", "Rscript.exe")
		} else {
			binPath = filepath.Join(runtimeDir, "bin", "Rscript")
		}
	}
	binDir := filepath.Dir(binPath)
	nullDev := "/dev/null"
	if runtime.GOOS == "windows" {
		nullDev = "NUL"
	}
	args = []string{"--vanilla", filepath.Join(tempWork, "runner.R")}
	env = []string{
		"PATH=" + binDir,
		"HOME=" + tempWork,
		"TMPDIR=" + tempWork,
		"TEMP=" + tempWork,
		"TMP=" + tempWork,
		"R_LIBS_USER=" + filepath.Join(runtimeDir, "library"),
		"R_ENVIRON_USER=" + nullDev,
		"R_PROFILE_USER=" + nullDev,
		"LC_ALL=C.UTF-8",
	}
	return binPath, args, env
}

// ScriptRunner returns an Evaluator ScriptRunnerFunc backed by this manager:
// =GO(...) runs in Edzet's built-in Go sandbox; =PYTHON(...)/=PY(...) and
// =R(...) run in isolated Edzet-managed subprocesses.
func (m *RuntimeManager) ScriptRunner(ctx context.Context) ScriptRunnerFunc {
	return func(req ScriptRequest) ScriptResult {
		switch req.Lang {
		case RuntimeGo:
			return RunGoScript(ctx, req)
		case RuntimePython:
			return m.runSubprocess(ctx, RuntimePython, req)
		case RuntimeR:
			return m.runSubprocess(ctx, RuntimeR, req)
		default:
			return ScriptResult{Lang: req.Lang, Error: fmt.Sprintf("unsupported script language %q", req.Lang)}
		}
	}
}

type scriptWirePayload struct {
	Input      any            `json:"input"`
	Structured bool           `json:"structured,omitempty"`
	Code       string         `json:"code"`
	Args       []any          `json:"args"`
	XL         map[string]any `json:"xl"`
}

type scriptWireResponse struct {
	OK     bool    `json:"ok"`
	Value  any     `json:"value,omitempty"`
	Matrix [][]any `json:"matrix,omitempty"`
	Error  string  `json:"error,omitempty"`
	Stdout string  `json:"stdout,omitempty"`
}

func (req ScriptRequest) nativeArgs() []any {
	if req.JSON != nil {
		return req.JSON.Args
	}
	args := make([]any, len(req.Args))
	for i, arg := range req.Args {
		args[i] = arg.ToNative()
	}
	return args
}

func buildScriptWirePayload(req ScriptRequest) ([]byte, error) {
	payload := scriptWirePayload{Code: req.Code, Args: req.nativeArgs()}
	if req.JSON != nil {
		payload.Structured, payload.Input = true, req.JSON.Input
	}
	xlMap := make(map[string]any, len(req.XLSnapshots))
	for k, snap := range req.XLSnapshots {
		xlMap[k] = snap.ToNative()
	}
	payload.XL = xlMap
	return json.Marshal(payload)
}

func (m *RuntimeManager) runSubprocess(ctx context.Context, runtimeID string, req ScriptRequest) ScriptResult {
	return m.runSubprocessWithPool(ctx, defaultScriptPool, runtimeID, req)
}

func (m *RuntimeManager) runSubprocessWithPool(ctx context.Context, pool *ScriptWorkerPool, runtimeID string, req ScriptRequest) ScriptResult {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	runtimeDir := m.RuntimeDir(runtimeID)

	if m.subprocessRunner != nil {
		res := m.subprocessRunner(ctx, req, runtimeDir)
		if res.Lang == "" {
			res.Lang = runtimeID
		}
		res.RuntimeMs = time.Since(start).Milliseconds()
		return res
	}

	binPath := m.runtimeBinaryPath(runtimeID, runtimeDir)
	if req.JSON != nil {
		if _, installed := readRuntimeManifest(runtimeDir); !installed || !filepath.IsAbs(binPath) {
			binPath = ""
		}
	}
	if binPath == "" {
		name := "Python"
		if runtimeID == RuntimeR {
			name = "R"
		}
		return ScriptResult{
			Lang:      runtimeID,
			Error:     fmt.Sprintf("%s runtime is not installed. Install it in Settings -> Runtimes.", name),
			RuntimeMs: time.Since(start).Milliseconds(),
		}
	}

	payload, err := buildScriptWirePayload(req)
	if err != nil {
		return ScriptResult{Lang: runtimeID, Error: err.Error(), RuntimeMs: time.Since(start).Milliseconds()}
	}

	timeout := m.scriptTimeout
	if deadline, ok := ctx.Deadline(); ok && req.JSON != nil {
		timeout = max(time.Nanosecond, time.Until(deadline))
	}
	if timeout <= 0 {
		timeout = defaultScriptTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if pool == nil {
		return runSubprocessOneShot(runCtx, runtimeID, runtimeDir, binPath, payload, req.JSON != nil, timeout, start)
	}

	poolRes, bucket, execErr := pool.exec(runCtx, runtimeID, runtimeDir, binPath, payload)
	if execErr != nil {
		if errors.Is(execErr, errWarmUnsupported) {
			if bucket != nil {
				bucket.markOneShotOnly()
			}
			return runSubprocessOneShot(runCtx, runtimeID, runtimeDir, binPath, payload, req.JSON != nil, timeout, start)
		}
		if errors.Is(execErr, errHandshakeTimeout) {
			oneShotStart := time.Now()
			res := runSubprocessOneShot(runCtx, runtimeID, runtimeDir, binPath, payload, req.JSON != nil, timeout, start)
			// If a custom stub binary blocked on open stdin during warm handshake
			// yet completed promptly when stdin closed in one-shot mode, remember
			// it as one-shot-only for this exact binary fingerprint.
			if bucket != nil && runCtx.Err() == nil && time.Since(oneShotStart) < pool.cfg.HandshakeTimeout/2 {
				bucket.markOneShotOnly()
			}
			return res
		}

		elapsed := time.Since(start).Milliseconds()
		if errors.Is(execErr, errResponseTooLarge) {
			return ScriptResult{
				Lang:      runtimeID,
				Error:     fmt.Sprintf("script output exceeded %d bytes limit", pool.cfg.MaxOutputBytes),
				RuntimeMs: elapsed,
			}
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return ScriptResult{
				Lang:      runtimeID,
				Error:     fmt.Sprintf("%s script timed out after %s", runtimeID, timeout),
				RuntimeMs: elapsed,
			}
		}
		errMsg := strings.TrimSpace(poolRes.Stderr)
		if errMsg == "" {
			errMsg = execErr.Error()
		}
		return ScriptResult{
			Lang:      runtimeID,
			Error:     errMsg,
			RuntimeMs: elapsed,
		}
	}

	elapsed := time.Since(start).Milliseconds()
	res, ok := parseScriptWireResponse(runtimeID, poolRes.RawResponse, req.JSON != nil)
	if !ok {
		return ScriptResult{
			Lang:      runtimeID,
			Error:     "invalid JSON response from script runtime",
			RuntimeMs: elapsed,
		}
	}
	res.RuntimeMs = elapsed
	return res
}

func runSubprocessOneShot(runCtx context.Context, runtimeID, runtimeDir, binPath string, payload []byte, structured bool, timeout time.Duration, start time.Time) ScriptResult {
	tempWork, err := os.MkdirTemp("", "edzet-script-*")
	if err != nil {
		return ScriptResult{Lang: runtimeID, Error: err.Error(), RuntimeMs: time.Since(start).Milliseconds()}
	}
	defer os.RemoveAll(tempWork)

	var cmdArgs []string
	var cmdEnv []string
	if runtimeID == RuntimePython {
		_, cmdArgs, cmdEnv = BuildPythonExecSpec(runtimeDir, tempWork)
	} else {
		_, cmdArgs, cmdEnv = BuildRExecSpec(runtimeDir, tempWork)
		if err := os.WriteFile(filepath.Join(tempWork, "runner.R"), []byte(rBridgeScript), 0600); err != nil {
			return ScriptResult{Lang: runtimeID, Error: err.Error(), RuntimeMs: time.Since(start).Milliseconds()}
		}
	}

	cmd := exec.CommandContext(runCtx, binPath, cmdArgs...)
	cmd.Dir = tempWork
	cmd.Env = cmdEnv
	cmd.Stdin = bytes.NewReader(payload)
	cmd.WaitDelay = 200 * time.Millisecond

	stdoutBuf := &cappedBuffer{limit: maxScriptOutputBytes}
	stderrBuf := &cappedBuffer{limit: 256 << 10}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	runErr := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	if stdoutBuf.overflow {
		return ScriptResult{
			Lang:      runtimeID,
			Error:     fmt.Sprintf("script output exceeded %d bytes limit", maxScriptOutputBytes),
			RuntimeMs: elapsed,
		}
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return ScriptResult{
			Lang:      runtimeID,
			Error:     fmt.Sprintf("%s script timed out after %s", runtimeID, timeout),
			RuntimeMs: elapsed,
		}
	}
	if runErr != nil {
		if len(bytes.TrimSpace(stdoutBuf.buf.Bytes())) > 0 {
			if parsed, ok := parseScriptWireResponse(runtimeID, stdoutBuf.buf.Bytes(), structured); ok {
				parsed.RuntimeMs = elapsed
				return parsed
			}
		}
		errMsg := strings.TrimSpace(stderrBuf.buf.String())
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		return ScriptResult{
			Lang:      runtimeID,
			Error:     errMsg,
			RuntimeMs: elapsed,
		}
	}

	res, ok := parseScriptWireResponse(runtimeID, stdoutBuf.buf.Bytes(), structured)
	if !ok {
		return ScriptResult{
			Lang:      runtimeID,
			Error:     "invalid JSON response from script runtime",
			RuntimeMs: elapsed,
		}
	}
	res.RuntimeMs = elapsed
	return res
}

func parseScriptWireResponse(lang string, raw []byte, structured bool) (ScriptResult, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ScriptResult{}, false
	}
	var wire scriptWireResponse
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return ScriptResult{}, false
	}
	if !wire.OK {
		errMsg := strings.TrimSpace(wire.Error)
		if errMsg == "" {
			errMsg = ErrParse
		}
		return ScriptResult{
			Lang:   lang,
			Error:  errMsg,
			Stdout: wire.Stdout,
		}, true
	}
	if structured && wire.Matrix == nil {
		return ScriptResult{Lang: lang, JSONValue: wire.Value, Stdout: wire.Stdout}, true
	}
	if wire.Matrix != nil {
		res := NativeToScriptResult(lang, wire.Matrix)
		res.Stdout = wire.Stdout
		return res, true
	}
	res := NativeToScriptResult(lang, wire.Value)
	res.Stdout = wire.Stdout
	return res, true
}

type cappedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.overflow = true
		rem := b.limit - b.buf.Len()
		if rem > 0 {
			_, _ = b.buf.Write(p[:rem])
		}
		return 0, errors.New("output limit exceeded")
	}
	return b.buf.Write(p)
}

const pythonBridgeScript = `
import ast
import contextlib
import io
import json
import math
import os
import sys

venv_site = os.environ.get("EDZET_VENV_SITE", "")
if venv_site and os.path.isdir(venv_site) and venv_site not in sys.path:
    sys.path.insert(0, venv_site)

def to_scalar(v):
    if v is None:
        return None
    if isinstance(v, bool):
        return v
    if isinstance(v, (int, float)):
        f = float(v)
        if math.isnan(f) or math.isinf(f):
            return "#NUM!"
        return v
    if isinstance(v, str):
        return v
    if hasattr(v, "item") and callable(v.item):
        try:
            return to_scalar(v.item())
        except Exception:
            pass
    return str(v)

def normalize_output(val):
    if val is None:
        return {"ok": True, "value": None}
    # pandas DataFrame
    cls_name = type(val).__name__
    mod_name = type(val).__module__
    if mod_name.startswith("pandas") and cls_name == "DataFrame":
        rows = [[to_scalar(c) for c in row] for row in val.values.tolist()]
        return {"ok": True, "matrix": rows}
    if mod_name.startswith("pandas") and cls_name == "Series":
        rows = [[to_scalar(c)] for c in val.tolist()]
        return {"ok": True, "matrix": rows}
    if mod_name.startswith("polars") and cls_name == "DataFrame":
        rows = [[to_scalar(c) for c in row] for row in val.rows()]
        return {"ok": True, "matrix": rows}
    if mod_name.startswith("polars") and cls_name == "Series":
        rows = [[to_scalar(c)] for c in val.to_list()]
        return {"ok": True, "matrix": rows}
    if hasattr(val, "tolist") and callable(val.tolist):
        val = val.tolist()
    if isinstance(val, (list, tuple)):
        if len(val) == 0:
            return {"ok": True, "matrix": []}
        if any(isinstance(item, (list, tuple)) for item in val):
            rows = []
            for item in val:
                if isinstance(item, (list, tuple)):
                    rows.append([to_scalar(c) for c in item])
                else:
                    rows.append([to_scalar(item)])
            return {"ok": True, "matrix": rows}
        return {"ok": True, "matrix": [[to_scalar(item)] for item in val]}
    return {"ok": True, "value": to_scalar(val)}

def main():
    raw = sys.stdin.read()
    payload = json.loads(raw) if raw.strip() else {}
    code = payload.get("code", "")
    args = payload.get("args") or []
    xl_data = payload.get("xl") or {}
    xl_lower = {str(k).lower(): v for k, v in xl_data.items()}

    def xl(ref):
        key = str(ref).strip()
        if key in xl_data:
            return xl_data[key]
        low = key.lower()
        if low in xl_lower:
            return xl_lower[low]
        raise KeyError(f"xl reference not found: {ref}")

    ns = {"args": args, "xl": xl}
    if payload.get("structured"):
        ns["input"] = payload.get("input")
    for idx, val in enumerate(args):
        ns[f"arg{idx + 1}"] = val

    out_buf = io.StringIO()
    try:
        with contextlib.redirect_stdout(out_buf):
            try:
                expr_code = compile(code, "<edzet>", "eval")
                res = eval(expr_code, ns, ns)
            except SyntaxError:
                tree = ast.parse(code, "<edzet>", "exec")
                if tree.body and isinstance(tree.body[-1], ast.Expr):
                    last_expr = ast.Expression(body=tree.body[-1].value)
                    tree.body = tree.body[:-1]
                    if tree.body:
                        exec(compile(tree, "<edzet>", "exec"), ns, ns)
                    res = eval(compile(last_expr, "<edzet>", "eval"), ns, ns)
                else:
                    exec(compile(tree, "<edzet>", "exec"), ns, ns)
                    res = ns.get("result", None)
        if payload.get("structured") and isinstance(res, (dict, list, tuple)):
            resp = {"ok": True, "value": res}
        else:
            resp = normalize_output(res)
        resp["stdout"] = out_buf.getvalue()
    except Exception as exc:
        resp = {"ok": False, "error": f"{type(exc).__name__}: {exc}", "stdout": out_buf.getvalue()}
    sys.stdout.write(json.dumps(resp, allow_nan=False))

if __name__ == "__main__":
    main()
`

// rBridgeScript executes =R(...) code inside Edzet's isolated Rscript --vanilla
// process. It includes a pure base-R JSON parser/serializer fallback so basic
// =R(...) formulas work with zero external CRAN packages installed, and uses
// jsonlite automatically when present in R_LIBS_USER.
const rBridgeScript = `
edzet_has_jsonlite <- requireNamespace("jsonlite", quietly = TRUE)

# Pure base-R JSON decoder (RFC 8259 subset sufficient for spreadsheet payloads).
edzet_from_json <- function(txt) {
  if (edzet_has_jsonlite) {
    return(jsonlite::fromJSON(txt, simplifyVector = FALSE))
  }
  chars <- strsplit(txt, "", fixed = TRUE)[[1]]
  n <- length(chars)
  pos <- 1L
  skip_ws <- function() {
    while (pos <= n && chars[pos] %in% c(" ", "\t", "\r", "\n")) pos <<- pos + 1L
  }
  parse_str <- function() {
    pos <<- pos + 1L # opening quote
    out <- character()
    while (pos <= n) {
      ch <- chars[pos]
      pos <<- pos + 1L
      if (ch == '"') return(paste0(out, collapse = ""))
      if (ch == "\\") {
        esc <- chars[pos]; pos <<- pos + 1L
        if (esc == "n") out <- c(out, "\n")
        else if (esc == "r") out <- c(out, "\r")
        else if (esc == "t") out <- c(out, "\t")
        else if (esc == "u") {
          hex <- paste0(chars[pos:(pos + 3L)], collapse = "")
          pos <<- pos + 4L
          out <- c(out, intToUtf8(strtoi(hex, 16L)))
        } else {
          out <- c(out, esc)
        }
      } else {
        out <- c(out, ch)
      }
    }
    stop("unterminated JSON string")
  }
  parse_val <- function() {
    skip_ws()
    if (pos > n) stop("unexpected end of JSON")
    ch <- chars[pos]
    if (ch == '"') return(parse_str())
    if (ch == "{") {
      pos <<- pos + 1L
      obj <- structure(list(), names = character())
      skip_ws()
      if (pos <= n && chars[pos] == "}") { pos <<- pos + 1L; return(obj) }
      repeat {
        skip_ws()
        k <- parse_str()
        skip_ws()
        if (chars[pos] != ":") stop("expected :")
        pos <<- pos + 1L
        obj[k] <- list(parse_val())
        skip_ws()
        if (pos <= n && chars[pos] == ",") { pos <<- pos + 1L; next }
        if (pos <= n && chars[pos] == "}") { pos <<- pos + 1L; break }
        stop("expected , or }")
      }
      return(obj)
    }
    if (ch == "[") {
      pos <<- pos + 1L
      arr <- list()
      skip_ws()
      if (pos <= n && chars[pos] == "]") { pos <<- pos + 1L; return(arr) }
      repeat {
        arr[length(arr) + 1L] <- list(parse_val())
        skip_ws()
        if (pos <= n && chars[pos] == ",") { pos <<- pos + 1L; next }
        if (pos <= n && chars[pos] == "]") { pos <<- pos + 1L; break }
        stop("expected , or ]")
      }
      return(arr)
    }
    start <- pos
    while (pos <= n && !(chars[pos] %in% c(" ", "\t", "\r", "\n", ",", "}", "]"))) pos <<- pos + 1L
    tok <- paste0(chars[start:(pos - 1L)], collapse = "")
    if (tok == "true") return(TRUE)
    if (tok == "false") return(FALSE)
    if (tok == "null") return(NULL)
    val <- suppressWarnings(as.numeric(tok))
    if (is.na(val)) stop(paste("invalid JSON token:", tok))
    val
  }
  parse_val()
}

edzet_escape_str <- function(s) {
  s <- gsub("\\\\", "\\\\\\\\", s)
  s <- gsub("\"", "\\\\\"", s)
  s <- gsub("\n", "\\\\n", s, fixed = TRUE)
  s <- gsub("\r", "\\\\r", s, fixed = TRUE)
  s <- gsub("\t", "\\\\t", s, fixed = TRUE)
  paste0("\"", s, "\"")
}

edzet_to_json <- function(x) {
  if (is.null(x)) return("null")
  if (is.logical(x) && length(x) == 1L) {
    if (is.na(x)) return("null")
    return(if (x) "true" else "false")
  }
  if (is.numeric(x) && length(x) == 1L) {
    if (is.na(x) || is.nan(x) || is.infinite(x)) return("\"#NUM!\"")
    return(format(x, digits = 15, trim = TRUE, scientific = FALSE))
  }
  if (is.character(x) && length(x) == 1L) {
    if (is.na(x)) return("null")
    return(edzet_escape_str(x))
  }
  if (is.list(x)) {
    nms <- names(x)
    if (!is.null(nms)) {
      parts <- vapply(seq_along(x), function(i) {
        paste0(edzet_escape_str(nms[[i]]), ":", edzet_to_json(x[[i]]))
      }, character(1))
      return(paste0("{", paste0(parts, collapse = ","), "}"))
    }
    parts <- vapply(x, edzet_to_json, character(1))
    return(paste0("[", paste0(parts, collapse = ","), "]"))
  }
  edzet_escape_str(as.character(x)[[1]])
}

edzet_simplify_arg <- function(x) {
  if (is.null(x)) return(NULL)
  if (!is.list(x)) return(x)
  if (length(x) == 0L) return(numeric(0))
  is_nested <- any(vapply(x, is.list, logical(1)))
  if (!is_nested) {
    if (all(vapply(x, function(el) is.numeric(el) && length(el) == 1L, logical(1)))) {
      return(unlist(x, use.names = FALSE))
    }
    if (all(vapply(x, function(el) is.character(el) && length(el) == 1L, logical(1)))) {
      return(unlist(x, use.names = FALSE))
    }
    if (all(vapply(x, function(el) is.logical(el) && length(el) == 1L, logical(1)))) {
      return(unlist(x, use.names = FALSE))
    }
    return(x)
  }
  lapply(x, edzet_simplify_arg)
}

edzet_scalar <- function(v) {
  if (is.null(v) || length(v) == 0L) return(NULL)
  if (is.factor(v)) v <- as.character(v)
  v1 <- v[[1]]
  if (is.na(v1)) return(NULL)
  if (is.numeric(v1) && (is.nan(v1) || is.infinite(v1))) return("#NUM!")
  v1
}

edzet_normalize_out <- function(val) {
  if (is.null(val)) return(list(ok = TRUE, value = NULL))
  if (is.data.frame(val)) {
    nr <- nrow(val); nc <- ncol(val)
    rows <- vector("list", nr)
    for (r in seq_len(nr)) {
      row <- vector("list", nc)
      for (c in seq_len(nc)) row[[c]] <- edzet_scalar(val[[c]][[r]])
      rows[[r]] <- row
    }
    return(list(ok = TRUE, matrix = rows))
  }
  if (is.matrix(val)) {
    nr <- nrow(val); nc <- ncol(val)
    rows <- vector("list", nr)
    for (r in seq_len(nr)) {
      row <- vector("list", nc)
      for (c in seq_len(nc)) row[[c]] <- edzet_scalar(val[r, c])
      rows[[r]] <- row
    }
    return(list(ok = TRUE, matrix = rows))
  }
  if (is.atomic(val)) {
    if (length(val) == 1L) return(list(ok = TRUE, value = edzet_scalar(val)))
    rows <- lapply(seq_along(val), function(i) list(edzet_scalar(val[[i]])))
    return(list(ok = TRUE, matrix = rows))
  }
  if (is.list(val)) {
    if (length(val) == 0L) return(list(ok = TRUE, matrix = list()))
    has_nested <- any(vapply(val, function(it) is.list(it) || (is.atomic(it) && length(it) > 1L), logical(1)))
    if (has_nested) {
      rows <- lapply(val, function(it) {
        if (is.list(it)) lapply(it, edzet_scalar)
        else if (is.atomic(it) && length(it) > 1L) lapply(seq_along(it), function(i) edzet_scalar(it[[i]]))
        else list(edzet_scalar(it))
      })
      return(list(ok = TRUE, matrix = rows))
    }
    rows <- lapply(val, function(it) list(edzet_scalar(it)))
    return(list(ok = TRUE, matrix = rows))
  }
  list(ok = TRUE, value = edzet_scalar(val))
}

raw_lines <- readLines(file("stdin"), warn = FALSE)
payload_txt <- paste(raw_lines, collapse = "\n")
payload <- if (nzchar(trimws(payload_txt))) edzet_from_json(payload_txt) else list()
code <- if (!is.null(payload$code)) as.character(payload$code) else ""
raw_args <- if (!is.null(payload$args)) payload$args else list()
xl_raw <- if (!is.null(payload$xl)) payload$xl else list()

env <- new.env(parent = globalenv())
structured <- isTRUE(payload$structured)
if (structured) env$input <- payload$input
sargs <- if (structured) raw_args else lapply(raw_args, edzet_simplify_arg)
env$args <- sargs
for (i in seq_along(sargs)) {
  assign(paste0("arg", i), sargs[[i]], envir = env)
}
xl_names <- names(xl_raw)
xl_lower <- if (!is.null(xl_names)) tolower(xl_names) else character(0)
env$xl <- function(ref) {
  k <- trimws(as.character(ref)[[1]])
  if (!is.null(xl_raw[[k]])) return(edzet_simplify_arg(xl_raw[[k]]))
  idx <- match(tolower(k), xl_lower)
  if (!is.na(idx)) return(edzet_simplify_arg(xl_raw[[idx]]))
  stop(paste0("xl reference not found: ", k))
}

resp <- tryCatch({
  exprs <- parse(text = code)
  val <- NULL
  captured <- capture.output({
    for (i in seq_along(exprs)) {
      val <- eval(exprs[[i]], envir = env)
    }
  })
  if (is.null(val) && exists("result", envir = env, inherits = FALSE)) {
    val <- get("result", envir = env, inherits = FALSE)
  }
  out <- if (structured && is.list(val) && !is.data.frame(val)) {
    list(ok = TRUE, value = val)
  } else edzet_normalize_out(val)
  out$stdout <- paste(captured, collapse = "\n")
  out
}, error = function(e) {
  list(ok = FALSE, error = conditionMessage(e), stdout = "")
})

cat(edzet_to_json(resp))
`
