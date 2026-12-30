package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func TestPluginGoScripts(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	const code = `fmt.Println("items", len(input["values"])); return map[string]any{"total": sum(input.values) + args[0]["add"], "extra":arg2}`
	s := pluginSession(t, m, "calc", `"runtime:go"`, map[string]string{"tools/sum.go": code, "huge.go": strings.Repeat("x", maxScriptCode+1)})
	ctx := t.Context()
	for _, req := range []ScriptRequest{{Code: code}, {File: "tools/sum.go"}} {
		req.Input = map[string]any{"values": []any{1.0, 2.0, 3.0}}
		req.Args = []any{map[string]any{"add": 4.0}, []any{"އ", true, nil}}
		r, err := m.RunScript(ctx, s.Token, "go", req, nil)
		raw, _ := json.Marshal(r.Value)
		if err != nil || !r.OK || r.Lang != "go" || r.Stdout != "items 3\n" || string(raw) != `{"extra":["އ",true,null],"total":10}` {
			t.Fatal(r, err)
		}
	}
	for _, value := range []any{nil, false, 3.0, "hello", []any{nil, 2.0}, map[string]any{"x": false}} {
		r, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{Code: "input", Input: value}, nil)
		if err != nil || !r.OK || !reflect.DeepEqual(r.Value, value) {
			t.Fatal(value, r, err)
		}
	}
	for _, q := range []string{
		`m := map[string]any{}; m["cycle"] = m; return m`,
		`m := map[string]any{}; m["cycle"] = m; println(m)`,
		`m := map[string]any{}; m["cycle"] = m; return m[m]`,
		`s := strings.Repeat("a", 10000); return regexp.ReplaceAllString("a", s, s)`,
		"for {}", `var f func(int) int; f = func(n int) int { return f(n+1) }; return f(1)`, "os.Getpid()", "bad(", "n:=\"abc\"; for i:=0; i<30; i++ { n+=n }; return n"} {
		r, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{Code: q}, nil)
		if err != nil || r.OK || r.Error == "" || q == "for {}" && !strings.Contains(r.Error, "step limit") {
			t.Fatal(q, r, err)
		}
	}
	p, _ := m.Get(s.PluginID)
	if err := os.Symlink(filepath.Join(p.Path, "tools"), filepath.Join(p.Path, "link")); err == nil {
		if _, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{File: "link/sum.go"}, nil); err == nil {
			t.Fatal("followed link")
		}
	}
	if err := os.Symlink(filepath.Join(p.Path, "tools", "sum.go"), filepath.Join(p.Path, "link.go")); err == nil {
		if _, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{File: "link.go"}, nil); err == nil {
			t.Fatal("followed file link")
		}
	}
	for _, req := range []ScriptRequest{{}, {Code: "1", File: "tools/sum.go"}, {File: "../x.go"}, {File: "/x.go"}, {File: ".hidden/x.go"}, {File: "index.js"}, {File: "huge.go"}, {Code: strings.Repeat("1", maxScriptCode+1)}, {Code: "input", Input: strings.Repeat("x", maxScriptPayload)}} {
		if _, err := m.RunScript(ctx, s.Token, "go", req, nil); err == nil {
			t.Fatal("bad script was accepted")
		}
	}
	for _, lang := range []string{"python", "r"} {
		_, err := m.RunScript(ctx, s.Token, lang, ScriptRequest{Code: "1"}, nil)
		wantCode(t, err, model.ErrUnauthorized)
	}
	m.Sessions().RevokeToken(s.Token)
	if _, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{Code: "1"}, nil); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
}

func TestManagedPluginScripts(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	s := pluginSession(t, m, "calc", `"runtime:python","runtime:r"`, map[string]string{"run.py": "input['x']", "run.R": "input$x"})
	ctx := t.Context()
	root := t.TempDir()
	manager := spreadsheets.NewRuntimeManager(spreadsheets.RuntimeManagerOptions{RootDir: root})
	st, err := m.RuntimeStatus(s.Token, manager)
	if err != nil || !st.Go.Installed || !st.Go.Ready || !st.Go.Builtin || len(st.Go.Libraries) == 0 || st.Python.Ready || st.R.Installed {
		t.Fatal(st, err)
	}
	none := pluginSession(t, m, "none", "", nil)
	if _, err := m.RuntimeStatus(none.Token, manager); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{Code: "1"}, manager); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	for lang, name := range map[string]string{"python": "Python", "r": "R"} {
		r, err := m.RunScript(ctx, s.Token, lang, ScriptRequest{Code: "1"}, manager)
		if err != nil || r.OK || r.Lang != lang || r.Error != name+" runtime is not installed. Install it in Settings -> Runtimes." {
			t.Fatal(r, err)
		}
	}
	input := map[string]any{"x": []any{1.0, nil, "abc", true}}
	args := []any{"a", false, map[string]any{"n": 2.0}}
	calls := 0
	manager = spreadsheets.NewRuntimeManager(spreadsheets.RuntimeManagerOptions{RootDir: root, SubprocessRunner: func(ctx context.Context, req spreadsheets.ScriptRequest, dir string) spreadsheets.ScriptResult {
		calls++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second || time.Until(deadline) < 28*time.Second {
			t.Fatal(deadline)
		}
		if req.JSON == nil || !reflect.DeepEqual(req.JSON.Input, input) || !reflect.DeepEqual(req.JSON.Args, args) || dir != filepath.Join(root, req.Lang) {
			t.Fatal(req, dir)
		}
		if req.Code == "huge" {
			return spreadsheets.ScriptResult{Stdout: strings.Repeat("x", maxScriptPayload+1)}
		}
		if req.Lang == "python" && req.Code != "input['x']" || req.Lang == "r" && req.Code != "input$x" {
			t.Fatal(req.Code)
		}
		return spreadsheets.ScriptResult{Stdout: "ok", Matrix: [][]spreadsheets.ScriptValue{{{Kind: "bool", Bool: true}, {Kind: "number", Num: 2}}}}
	}})
	for lang, file := range map[string]string{"python": "run.py", "r": "run.R"} {
		r, err := m.RunScript(ctx, s.Token, lang, ScriptRequest{File: file, Input: input, Args: args, TimeoutMs: 40000}, manager)
		if err != nil || !r.OK || r.Lang != lang || r.Stdout != "ok" || !reflect.DeepEqual(r.Matrix, [][]any{{true, 2.0}}) {
			t.Fatal(r, err)
		}
	}
	r, err := m.RunScript(ctx, s.Token, "r", ScriptRequest{Code: "huge", Input: input, Args: args, TimeoutMs: 40000}, manager)
	if err != nil || calls != 3 || r.OK || !strings.Contains(r.Error, "4 MiB") || len(r.Stdout) != 0 {
		t.Fatal(calls, r.Error, err)
	}
}

func TestScriptCancellationAndConcurrency(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	s := pluginSession(t, m, "calc", `"runtime:python","runtime:go"`, nil)
	started := make(chan struct{}, 4)
	done := make(chan ScriptResult, 3)
	manager := spreadsheets.NewRuntimeManager(spreadsheets.RuntimeManagerOptions{RootDir: t.TempDir(), SubprocessRunner: func(ctx context.Context, _ spreadsheets.ScriptRequest, _ string) spreadsheets.ScriptResult {
		started <- struct{}{}
		<-ctx.Done()
		return spreadsheets.ScriptResult{}
	}})
	ctx := t.Context()
	r, err := m.RunScript(ctx, s.Token, "python", ScriptRequest{Code: "1", TimeoutMs: 10}, manager)
	if err != nil || r.OK || r.Error != "script timed out" {
		t.Fatal(r, err)
	}
	<-started
	for range 3 {
		go func() {
			r, err := m.RunScript(ctx, s.Token, "python", ScriptRequest{Code: "1"}, manager)
			if err != nil {
				t.Error(err)
			}
			done <- r
		}()
	}
	for range 3 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("never started")
		}
	}
	if _, err := m.RunScript(ctx, s.Token, "go", ScriptRequest{Code: "1"}, nil); err == nil {
		t.Fatal("exceeded per-plugin concurrency")
	}
	if _, err := m.SetEnabled(s.PluginID, false); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		select {
		case r := <-done:
			if r.OK || r.Error != "script cancelled" {
				t.Fatal(r)
			}
		case <-time.After(time.Second):
			t.Fatal("revocation did not interrupt script")
		}
	}
}

func TestHeadlessGoTool(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	const manifest = `{"id":"calc","name":"Calc","permissions":["runtime:go"],"headlessTools":[{"name":"double","description":"Double a number","handler":"go","file":"tools/double.go"}]}`
	for _, bad := range []string{strings.ReplaceAll(manifest, `"runtime:go"`, `"runtime:r"`), strings.ReplaceAll(manifest, "tools/", "../"), strings.ReplaceAll(manifest, "double.go", "double.py")} {
		if _, err := parseManifest([]byte(bad)); err == nil {
			t.Fatal("bad tool accepted", bad)
		}
	}
	dir := writePlugin(t, manifest, map[string]string{"index.js": "", "tools/double.go": `return map[string]any{"result":input["x"]*2}`})
	if _, err := m.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled("calc", true); err != nil {
		t.Fatal(err)
	}
	out, handled, err := m.ExecuteHeadlessTool(t.Context(), "calc", "double", map[string]any{"x": 4.0}, HeadlessEnv{})
	if err != nil || !handled || out != `{"result":8}` || len(m.sessions.byToken) != 0 {
		t.Fatal(out, handled, err)
	}
	if err := os.Remove(filepath.Join(dir, "tools", "double.go")); err != nil {
		t.Fatal(err)
	}
	if _, handled, err := m.ExecuteHeadlessTool(t.Context(), "calc", "double", nil, HeadlessEnv{}); err == nil || !handled {
		t.Fatal("missing file not reported")
	}
}

func TestAuthorScriptFiles(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	if _, err := m.Create(CreateInput{ID: "scripts", Name: "Scripts", EntryCode: "export function activate() {}"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"scripts/test.go", "scripts/test.py", "scripts/test.R"} {
		if _, err := m.WriteFile("scripts", name, "input"); err != nil {
			t.Fatal(err)
		}
		if got, err := m.ReadFile("scripts", name); err != nil || got != "input" {
			t.Fatal(got, err)
		}
	}
}

func TestDatabaseRuntimeConsent(t *testing.T) {
	t.Parallel()
	m, _ := newManager(t)
	const manifest = `{"id":"calc","name":"Calc","permissions":["database"]}`
	dir := writePlugin(t, manifest, nil)
	if p, err := m.AddLocal(dir); err != nil || p.Enabled || !p.PendingReview {
		t.Fatal(p, err)
	}
	if _, err := m.EnableFromMCP("calc"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled("calc", true); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, strings.Replace(manifest, "database", "runtime:python", 1), nil)
	if _, err := m.IssueSession("calc"); err == nil {
		t.Fatal("new permission auto-granted")
	}
	if _, err := m.SetEnabled("calc", true); err != nil {
		t.Fatal(err)
	}
	if p, err := m.Get("calc"); err != nil || !p.Enabled || p.PendingReview {
		t.Fatal(p, err)
	}
	root := t.TempDir()
	writeFiles(t, filepath.Join(root, ".edzet", "plugins", "local"), strings.Replace(manifest, "calc", "local", 1), nil)
	if err := os.WriteFile(filepath.Join(root, ".edzet", "plugins-state.json"), []byte(`{"version":1,"overrides":{"local":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	m.SetActiveVault(root)
	if _, err := m.IssueSession("local"); err == nil {
		t.Fatal("vault granted its own permissions")
	}
	if _, err := m.SetEnabled("local", true); err != nil {
		t.Fatal(err)
	}
	m = NewManager(m.dir, nil)
	m.SetActiveVault(root)
	if p, err := m.Get("local"); err != nil || !p.Enabled || p.PendingReview {
		t.Fatal(p, err)
	}
}
