package plugins

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"edzet/internal/spreadsheets"
)

const (
	maxScriptCode    = 512 << 10
	maxScriptPayload = 4 << 20
	maxPluginRuns    = 3
)

type ScriptRequest struct {
	Code      string `json:"code,omitempty"`
	File      string `json:"file,omitempty"`
	Input     any    `json:"input,omitempty"`
	Args      []any  `json:"args,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type ScriptResult struct {
	OK        bool    `json:"ok"`
	Lang      string  `json:"lang"`
	Value     any     `json:"value"`
	Matrix    [][]any `json:"matrix,omitempty"`
	Stdout    string  `json:"stdout,omitempty"`
	Error     string  `json:"error,omitempty"`
	RuntimeMs int64   `json:"runtimeMs"`
}

type RuntimeInfo struct {
	Ready     bool     `json:"ready"`
	Installed bool     `json:"installed"`
	Builtin   bool     `json:"builtin"`
	Libraries []string `json:"libraries"`
}

type RuntimeStatus struct {
	Go     RuntimeInfo `json:"go"`
	Python RuntimeInfo `json:"python"`
	R      RuntimeInfo `json:"r"`
}

// Return only the installed allowlisted library ids. Installation paths, host
// platform and diagnostic details belong to the core settings screen.
func (m *Manager) RuntimeStatus(token string, runtimes *spreadsheets.RuntimeManager) (RuntimeStatus, error) {
	s, err := m.sessions.RequireRuntime(token)
	if err != nil {
		return RuntimeStatus{}, err
	}
	var result RuntimeStatus
	for _, rt := range runtimes.Status(s.Ctx).Runtimes {
		info := RuntimeInfo{Ready: rt.Ready, Installed: rt.Installed, Builtin: rt.Builtin, Libraries: []string{}}
		for _, lib := range rt.Libraries {
			if lib.Installed {
				info.Libraries = append(info.Libraries, lib.ID)
			}
		}
		switch rt.ID {
		case spreadsheets.RuntimeGo:
			result.Go = info
		case spreadsheets.RuntimePython:
			result.Python = info
		case spreadsheets.RuntimeR:
			result.R = info
		}
	}
	return result, s.Ctx.Err()
}

type scriptRuns struct {
	mu     sync.Mutex
	active map[string]int
}

func (r *scriptRuns) acquire(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		r.active = make(map[string]int)
	}
	if r.active[id] >= maxPluginRuns {
		return false
	}
	r.active[id]++
	return true
}

func (r *scriptRuns) release(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active[id]--
	if r.active[id] == 0 {
		delete(r.active, id)
	}
}

func (m *Manager) scriptSource(s *PluginSession, req ScriptRequest, ext string) (string, error) {
	if (req.Code == "") == (req.File == "") {
		return "", invalid("provide exactly one of code or file")
	}
	code := req.Code
	if req.File != "" {
		if !validAssetPath(req.File) || !hasExtension(req.File, ext) {
			return "", invalid("a relative %s file inside the plugin is required", ext)
		}
		p, ok := m.enabled(s.PluginID)
		if !ok || p.Revision != s.Revision {
			return "", sessionRefused("plugin session was revoked")
		}
		var f io.ReadCloser
		var err error
		unavailable := invalid("the packaged script must be a regular file inside the plugin")
		if p.Source == SourceBundled {
			f, err = m.bundled.open(p.ID, req.File)
			if err != nil {
				return "", unavailable
			}
		} else {
			info, err := os.Lstat(p.Path)
			if err != nil || !info.IsDir() {
				return "", unavailable
			}
			root, err := os.OpenRoot(p.Path)
			if err != nil {
				return "", unavailable
			}
			defer root.Close()
			if exists, err := plainPath(root, req.File); err != nil || !exists {
				return "", unavailable
			}
			file, err := openRegular(root, req.File)
			if err != nil {
				return "", unavailable
			}
			info, err = file.Stat()
			if err != nil || !singleLink(file, info) {
				file.Close()
				return "", unavailable
			}
			f = file
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, maxScriptCode+1))
		if err != nil {
			return "", unavailable
		}
		code = string(raw)
	}
	if len(code) > maxScriptCode || strings.TrimSpace(code) == "" || !utf8.ValidString(code) || strings.IndexByte(code, 0) >= 0 {
		return "", invalid("script must be nonempty UTF-8 text up to 512 KiB")
	}
	return code, nil
}

// RunScript authorizes the exact language before opening any file. The desktop
// supplies its workspace's runtime manager. Standalone MCP needs only Go.
func (m *Manager) RunScript(ctx context.Context, token, lang string, req ScriptRequest, runtimes *spreadsheets.RuntimeManager) (ScriptResult, error) {
	ext := map[string]string{spreadsheets.RuntimeGo: ".go", spreadsheets.RuntimePython: ".py", spreadsheets.RuntimeR: ".r"}[lang]
	if ext == "" {
		return ScriptResult{}, invalid("unknown script language")
	}
	s, err := m.sessions.RequirePermission(token, "runtime:"+lang)
	if err != nil {
		return ScriptResult{}, err
	}
	if !m.scripts.acquire(s.PluginID) {
		return ScriptResult{}, invalid("a plugin can run at most three scripts at once")
	}
	defer m.scripts.release(s.PluginID)
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, pluginTimeout(req.TimeoutMs))
	defer cancel()
	defer context.AfterFunc(s.Ctx, cancel)()
	code, err := m.scriptSource(s, req, ext)
	if err != nil {
		return ScriptResult{}, err
	}
	bindings := &spreadsheets.ScriptBindings{Input: req.Input, Args: req.Args}
	if raw, err := json.Marshal(bindings); err != nil || len(raw) > maxScriptPayload {
		return ScriptResult{}, invalid("script input and args must fit in 4 MiB of JSON")
	}
	if err := s.Ctx.Err(); err != nil {
		return ScriptResult{}, err
	}
	request := spreadsheets.ScriptRequest{Lang: lang, Code: code, JSON: bindings}
	var response spreadsheets.ScriptResult
	switch {
	case ctx.Err() != nil:
	case lang == spreadsheets.RuntimeGo:
		response = spreadsheets.RunGoScript(ctx, request)
	case runtimes != nil:
		response = runtimes.ScriptRunner(ctx)(request)
	default:
		return ScriptResult{}, invalid("managed script runtimes are unavailable")
	}
	result := ScriptResult{OK: response.Error == "", Lang: lang, Value: response.JSONValue, Stdout: response.Stdout, Error: response.Error, RuntimeMs: time.Since(start).Milliseconds()}
	if ctx.Err() != nil || s.Ctx.Err() != nil {
		result.OK = false
		result.Error = "script cancelled"
		if ctx.Err() == context.DeadlineExceeded {
			result.Error = "script timed out"
		}
		return ScriptResult{Lang: lang, Error: result.Error, RuntimeMs: result.RuntimeMs}, nil
	}
	if response.Value != nil {
		result.Value = response.Value.ToNative()
	}
	for _, row := range response.Matrix {
		values := make([]any, len(row))
		for i, cell := range row {
			values[i] = cell.ToNative()
		}
		result.Matrix = append(result.Matrix, values)
	}
	if raw, err := json.Marshal(result); err != nil || len(raw) > maxScriptPayload {
		return ScriptResult{Lang: lang, Error: "script output must fit in 4 MiB of JSON", RuntimeMs: result.RuntimeMs}, nil
	}
	return result, nil
}
