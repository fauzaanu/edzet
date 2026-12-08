package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
)

// ---- A tiny WebAssembly encoder, so the tests need no compiler ----

const (
	i32 = 0x7f
	i64 = 0x7e
	// The path a test module reads or writes sits at this address.
	wasmPathAt = 16
)

func uleb(value uint32) []byte {
	var out []byte
	for {
		b := byte(value & 0x7f)
		value >>= 7
		if value == 0 {
			return append(out, b)
		}
		out = append(out, b|0x80)
	}
}

func sleb(value int64) []byte {
	var out []byte
	for {
		b := byte(value & 0x7f)
		value >>= 7
		if (value == 0 && b&0x40 == 0) || (value == -1 && b&0x40 != 0) {
			return append(out, b)
		}
		out = append(out, b|0x80)
	}
}

func join(parts ...[]byte) []byte {
	var out []byte
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func vec(items ...[]byte) []byte { return append(uleb(uint32(len(items))), join(items...)...) }

func wasmName(text string) []byte { return append(uleb(uint32(len(text))), text...) }

func section(id byte, body []byte) []byte { return join([]byte{id}, uleb(uint32(len(body))), body) }

func funcType(params []byte, result byte) []byte {
	return join([]byte{0x60}, uleb(uint32(len(params))), params, []byte{1, result})
}

func constI32(value int) []byte { return append([]byte{0x41}, sleb(int64(value))...) }

// The function types every test module declares, by index.
const (
	typeAlloc = iota // (i32) -> i32
	typeRun          // (i32, i32) -> i64, also the index import
	typeRead         // (i32, i32, i32) -> i64
	typeWrite        // (i32 x 5) -> i32
)

type wasmImport struct {
	module, name string
	typ          int
}

var (
	importRead  = wasmImport{"edzet", "data_read", typeRead}
	importWrite = wasmImport{"edzet", "data_write", typeWrite}
	importIndex = wasmImport{"edzet", "index", typeRun}
)

// buildWasm encodes a module with a bump allocator as edzet_alloc and run as
// the body of edzet_run. Imports take the first function indices, in order.
func buildWasm(pages uint32, imports []wasmImport, path string, run []byte) []byte {
	var importEntries [][]byte
	for _, imported := range imports {
		importEntries = append(importEntries, join(wasmName(imported.module), wasmName(imported.name), []byte{0x00}, uleb(uint32(imported.typ))))
	}
	first := uint32(len(imports))
	// global.get 0, global.get 0, local.get 0, i32.add, global.set 0: returns the old top.
	alloc := []byte{0x00, 0x23, 0x00, 0x23, 0x00, 0x20, 0x00, 0x6a, 0x24, 0x00, 0x0b}
	body := join([]byte{0x00}, run, []byte{0x0b})
	code := func(body []byte) []byte { return append(uleb(uint32(len(body))), body...) }
	module := join([]byte("\x00asm\x01\x00\x00\x00"),
		section(1, vec(funcType([]byte{i32}, i32), funcType([]byte{i32, i32}, i64),
			funcType([]byte{i32, i32, i32}, i64), funcType([]byte{i32, i32, i32, i32, i32}, i32))))
	if len(imports) > 0 {
		module = append(module, section(2, vec(importEntries...))...)
	}
	module = join(module,
		section(3, vec(uleb(typeAlloc), uleb(typeRun))),
		section(5, vec(append([]byte{0x00}, uleb(pages)...))),
		section(6, vec(join([]byte{i32, 0x01}, constI32(4096), []byte{0x0b}))),
		section(7, vec(join(wasmName("memory"), []byte{0x02, 0x00}),
			join(wasmName(wasmAlloc), []byte{0x00}, uleb(first)),
			join(wasmName(wasmRun), []byte{0x00}, uleb(first+1)))),
		section(10, vec(code(alloc), code(body))))
	if path != "" {
		module = append(module, section(11, vec(join([]byte{0x00}, constI32(wasmPathAt), []byte{0x0b}, wasmName(path))))...)
	}
	return module
}

// echoRun returns its arguments: (ptr << 32) | len.
var echoRun = []byte{0x20, 0x00, 0xad, 0x42, 0x20, 0x86, 0x20, 0x01, 0xad, 0x84}

// readRun returns data_read(path, scope), import 0.
func readRun(path string, scope int) []byte {
	return join(constI32(wasmPathAt), constI32(len(path)), constI32(scope), []byte{0x10, 0x00})
}

// saveRun writes its arguments to path with data_write (import 1), then
// returns data_read(path) (import 0).
func saveRun(path string, scope int) []byte {
	return join(constI32(wasmPathAt), constI32(len(path)), []byte{0x20, 0x00, 0x20, 0x01}, constI32(scope),
		[]byte{0x10, 0x01, 0x1a}, readRun(path, scope))
}

// ---- The sandbox itself ----

func TestWasmRunnerSandbox(t *testing.T) {
	ctx := context.Background()
	out, err := runWasmModule(ctx, buildWasm(1, nil, "", echoRun), []byte(`{"text":"ހެލޯ"}`), wasmHost{})
	if err != nil || string(out) != `{"text":"ހެލޯ"}` {
		t.Fatalf("echo: %s, %v", out, err)
	}

	// No answer and a host function the host does not offer both read as null.
	out, err = runWasmModule(ctx, buildWasm(1, []wasmImport{importRead}, "a.txt", readRun("a.txt", 0)), []byte(`{}`), wasmHost{})
	if err != nil || string(out) != "null" {
		t.Fatalf("no host: %s, %v", out, err)
	}
	// An unknown scope never reaches the host.
	asked := 0
	host := wasmHost{dataRead: func(string, string) ([]byte, error) { asked++; return []byte(`"x"`), nil }}
	out, err = runWasmModule(ctx, buildWasm(1, []wasmImport{importRead}, "a.txt", readRun("a.txt", 7)), []byte(`{}`), host)
	if err != nil || string(out) != "null" || asked != 0 {
		t.Fatalf("unknown scope: %s, %v, asked %d", out, err, asked)
	}

	refused := map[string][]byte{
		"not wasm": []byte("not a module"),
		// There is no WASI: no files, sockets, clocks, environment or exit.
		"wasi": buildWasm(1, []wasmImport{{"wasi_snapshot_preview1", "fd_write", typeRun}}, "", echoRun),
		"env":  buildWasm(1, []wasmImport{{"env", "system", typeAlloc}}, "", echoRun),
		// An edzet import that does not exist.
		"unknown host function": buildWasm(1, []wasmImport{{"edzet", "exec", typeAlloc}}, "", echoRun),
		// 64 MiB is 1024 pages.
		"too much memory": buildWasm(wasmMemoryPages+1, nil, "", echoRun),
		// Not JSON: the pointer and length name zeroed memory.
		"not json": buildWasm(1, nil, "", join([]byte{0x42}, sleb(8<<32|4))),
		"huge":     buildWasm(64, nil, "", join([]byte{0x42}, sleb(8<<32|(maxResultBytes+1)))),
	}
	for name, binary := range refused {
		if out, err := runWasmModule(ctx, binary, []byte(`{}`), wasmHost{}); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %s, %v", name, out, err)
		}
	}
	if _, err := runWasmModule(ctx, refused["wasi"], nil, wasmHost{}); err == nil || !strings.Contains(err.Error(), "no WASI") {
		t.Fatalf("wasi message: %v", err)
	}

	// memory.grow past the cap answers -1 instead of growing: the module
	// returns that as its length, which the result cap then refuses.
	grow := join(constI32(wasmMemoryPages), []byte{0x40, 0x00, 0xad})
	if out, err := runWasmModule(ctx, buildWasm(1, nil, "", grow), []byte(`{}`), wasmHost{}); err == nil || !strings.Contains(err.Error(), "512 KiB") {
		t.Fatalf("memory.grow past 64 MiB: %s, %v", out, err)
	}

	// A module that never returns is stopped, and a trap is an error.
	previous := wasmTimeout
	wasmTimeout = 150 * time.Millisecond
	t.Cleanup(func() { wasmTimeout = previous })
	started := time.Now()
	spin := buildWasm(1, nil, "", []byte{0x03, 0x40, 0x0c, 0x00, 0x0b, 0x42, 0x00})
	if _, err := runWasmModule(ctx, spin, []byte(`{}`), wasmHost{}); !errors.Is(err, model.ErrUnavailable) || !strings.Contains(err.Error(), "out of time") {
		t.Fatalf("endless loop: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("endless loop ran for %s", elapsed)
	}
	wasmTimeout = previous
	trap := buildWasm(1, nil, "", []byte{0x00})
	if _, err := runWasmModule(ctx, trap, []byte(`{}`), wasmHost{}); !errors.Is(err, model.ErrUnavailable) || !strings.Contains(err.Error(), "stopped") {
		t.Fatalf("trap: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := runWasmModule(cancelled, buildWasm(1, nil, "", echoRun), []byte(`{}`), wasmHost{}); err == nil {
		t.Fatal("a cancelled call ran")
	}
}

// ---- Headless tools of a plugin, with the desktop app closed ----

// fakeIndex is a vault index with one document, one link and two tasks.
type fakeIndex struct{ queries []model.IndexQuery }

func (f *fakeIndex) QueryIndex(query model.IndexQuery) ([]model.IndexedDocument, error) {
	f.queries = append(f.queries, query)
	return []model.IndexedDocument{{ID: "doc-1", Kind: "note", Title: "ފުރަތަމަ", Tags: []string{"todo"}}}, nil
}
func (f *fakeIndex) OutgoingLinks(id string) ([]model.WikiLink, error) {
	if id != "doc-1" {
		return nil, &model.Error{Code: model.ErrNotFound, Message: "document not found"}
	}
	return []model.WikiLink{{Target: "Second", ResolvedID: "doc-2"}}, nil
}
func (f *fakeIndex) Backlinks(string) ([]model.Backlink, error) {
	return []model.Backlink{{SourceID: "doc-2", SourceTitle: "Second"}}, nil
}
func (f *fakeIndex) UnresolvedLinks() []model.UnresolvedLink {
	return []model.UnresolvedLink{{Target: "Missing", SourceIDs: []string{"doc-1"}, Count: 1}}
}
func (f *fakeIndex) LinkGraph() model.LinkGraph {
	return model.LinkGraph{Nodes: []model.GraphNode{{ID: "doc-1"}, {ID: "doc-2"}}, Edges: []model.GraphEdge{{}}}
}
func (f *fakeIndex) Tasks(query model.TaskQuery) []model.VaultTask {
	tasks := []model.VaultTask{{DocumentID: "doc-1", Text: "open one"}, {DocumentID: "doc-1", Text: "done one", Checked: true}}
	if query.Completed == nil {
		return tasks
	}
	if *query.Completed {
		return tasks[1:]
	}
	return tasks[:1]
}

const headlessManifest = `{"id":"%ID%","name":"Headless","version":"1.0.0","description":"Headless tools",
	"permissions":[%PERMISSIONS%],"headlessTools":[
	{"name":"find","description":"Query the index","handler":"index_query"},
	{"name":"links","description":"Read links","handler":"link_graph"},
	{"name":"tasks","description":"List tasks","handler":"task_list"},
	{"name":"read","description":"Read plugin data","handler":"data_read"},
	{"name":"echo","description":"Echo","handler":"wasm","wasmModule":"tools/echo.wasm"},
	{"name":"save","description":"Save and read back","handler":"wasm","wasmModule":"tools/save.wasm"},
	{"name":"steal","description":"Read outside","handler":"wasm","wasmModule":"tools/steal.wasm"},
	{"name":"ask","description":"Ask the index","handler":"wasm","wasmModule":"tools/ask.wasm"}]}`

func headlessFiles() map[string]string {
	both := []wasmImport{importRead, importWrite}
	return map[string]string{
		"index.js":         "export function activate() {}\n",
		"tools/echo.wasm":  string(buildWasm(1, nil, "", echoRun)),
		"tools/save.wasm":  string(buildWasm(1, both, "state/note.json", saveRun("state/note.json", 1))),
		"tools/steal.wasm": string(buildWasm(1, both, "../victim/secret.json", readRun("../victim/secret.json", 1))),
		// Hands its arguments to the index import as the request.
		"tools/ask.wasm": string(buildWasm(1, []wasmImport{importIndex}, "", []byte{0x20, 0x00, 0x20, 0x01, 0x10, 0x00})),
	}
}

func addHeadless(t *testing.T, manager *Manager, id, permissions string) {
	t.Helper()
	manifest := strings.NewReplacer("%ID%", id, "%PERMISSIONS%", permissions).Replace(headlessManifest)
	dir := writePlugin(t, manifest, nil)
	for name, content := range headlessFiles() {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := manager.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
}

func headless(t *testing.T, manager *Manager, env HeadlessEnv, id, tool, args string) (map[string]any, string, error) {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(args), &decoded); err != nil {
		t.Fatal(err)
	}
	raw, handled, err := manager.ExecuteHeadlessTool(context.Background(), id, tool, decoded, env)
	if !handled {
		t.Fatalf("%s is not a headless tool", tool)
	}
	var result map[string]any
	_ = json.Unmarshal([]byte(raw), &result)
	return result, raw, err
}

func TestHeadlessIndexDataAndWasmTools(t *testing.T) {
	manager, _ := newManager(t)
	addHeadless(t, manager, "headless", `"workspace:read","storage"`)
	addHeadless(t, manager, "bare", `"ai:tools"`)
	index := &fakeIndex{}
	env := HeadlessEnv{Index: index}
	if tools := manager.AllTools(); len(tools) != 16 {
		t.Fatalf("catalog: %+v", tools)
	}
	// No webview is connected: every call below runs in Go.

	// index_query
	found, _, err := headless(t, manager, env, "headless", "find", `{"kind":"note","tag":"todo","meta":{"kanban.status":"doing"}}`)
	documents, _ := found["documents"].([]any)
	if err != nil || len(documents) != 1 || documents[0].(map[string]any)["title"] != "ފުރަތަމަ" {
		t.Fatalf("index_query: %+v, %v", found, err)
	}
	if query := index.queries[0]; len(query.Kinds) != 1 || query.Kinds[0] != "note" || query.Tag != "todo" ||
		query.Meta["kanban.status"] != "doing" || query.Limit != defaultIndexLimit {
		t.Fatalf("query passed on: %+v", query)
	}
	wantCode(t, third(headless(t, manager, env, "headless", "find", `{"limit":100000}`)), model.ErrValidation)

	// link_graph
	links, _, err := headless(t, manager, env, "headless", "links", `{"documentId":"doc-1"}`)
	if err != nil || len(links["outgoing"].([]any)) != 1 || len(links["backlinks"].([]any)) != 1 {
		t.Fatalf("document links: %+v, %v", links, err)
	}
	graph, _, err := headless(t, manager, env, "headless", "links", `{}`)
	if err != nil || len(graph["nodes"].([]any)) != 2 || len(graph["edges"].([]any)) != 1 {
		t.Fatalf("graph: %+v, %v", graph, err)
	}
	unresolved, _, err := headless(t, manager, env, "headless", "links", `{"what":"unresolved"}`)
	if err != nil || len(unresolved["unresolved"].([]any)) != 1 {
		t.Fatalf("unresolved: %+v, %v", unresolved, err)
	}
	wantCode(t, third(headless(t, manager, env, "headless", "links", `{"what":"backlinks"}`)), model.ErrValidation)
	wantCode(t, third(headless(t, manager, env, "headless", "links", `{"documentId":"nope"}`)), model.ErrNotFound)

	// task_list
	tasks, _, err := headless(t, manager, env, "headless", "tasks", `{"completed":false}`)
	if err != nil || tasks["total"] != float64(1) || tasks["tasks"].([]any)[0].(map[string]any)["text"] != "open one" {
		t.Fatalf("task_list: %+v, %v", tasks, err)
	}
	tasks, _, err = headless(t, manager, env, "headless", "tasks", `{"limit":1}`)
	if err != nil || tasks["total"] != float64(2) || len(tasks["tasks"].([]any)) != 1 {
		t.Fatalf("task_list limit: %+v, %v", tasks, err)
	}

	// The index needs "workspace:read" and somewhere to come from.
	wantCode(t, third(headless(t, manager, env, "bare", "find", `{}`)), model.ErrUnauthorized)
	wantCode(t, third(headless(t, manager, env, "bare", "tasks", `{}`)), model.ErrUnauthorized)
	wantCode(t, third(headless(t, manager, HeadlessEnv{}, "headless", "find", `{}`)), model.ErrUnavailable)

	// wasm: echo, then a module that writes its arguments into the plugin's
	// own global data and reads them back.
	_, raw, err := headless(t, manager, env, "headless", "echo", `{"n":1}`)
	if err != nil || raw != `{"n":1}` {
		t.Fatalf("wasm echo: %s, %v", raw, err)
	}
	_, raw, err = headless(t, manager, env, "headless", "save", `{"saved":"ރަނގަޅު"}`)
	if err != nil || raw != `{"saved":"ރަނގަޅު"}` {
		t.Fatalf("wasm save: %s, %v", raw, err)
	}
	stored := filepath.Join(manager.dir, globalDataDirectory, "headless", "state", "note.json")
	if content, err := os.ReadFile(stored); err != nil || string(content) != `{"saved":"ރަނގަޅު"}` {
		t.Fatalf("stored file: %s, %v", content, err)
	}
	// The module's index import answers like the declarative handlers.
	asked, _, err := headless(t, manager, env, "headless", "ask", `{"op":"task_list","args":{"completed":true}}`)
	if err != nil || asked["total"] != float64(1) {
		t.Fatalf("wasm index: %+v, %v", asked, err)
	}
	if _, raw, err = headless(t, manager, env, "headless", "ask", `{"op":"drop_tables"}`); err != nil || raw != "null" {
		t.Fatalf("wasm unknown index op: %s, %v", raw, err)
	}
	// Without "storage" or "workspace:read" the same modules get nothing.
	if _, raw, err = headless(t, manager, env, "bare", "save", `{"saved":true}`); err != nil || raw != "null" {
		t.Fatalf("wasm save without storage: %s, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(manager.dir, globalDataDirectory, "bare")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a plugin without storage wrote data: %v", err)
	}
	if _, raw, err = headless(t, manager, env, "bare", "ask", `{"op":"task_list"}`); err != nil || raw != "null" {
		t.Fatalf("wasm index without workspace:read: %s, %v", raw, err)
	}

	// data_read returns the plugin's own file, parsed when it is JSON.
	read, _, err := headless(t, manager, env, "headless", "read", `{"path":"state/note.json","scope":"global"}`)
	if err != nil || read["json"].(map[string]any)["saved"] != "ރަނގަޅު" || read["size"] != float64(len(`{"saved":"ރަނގަޅު"}`)) {
		t.Fatalf("data_read: %+v, %v", read, err)
	}
	global := filepath.Join(manager.dir, globalDataDirectory)
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(global, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("headless/notes.txt", "plain ތާނަ text")
	read, _, err = headless(t, manager, env, "headless", "read", `{"path":"notes.txt","scope":"global"}`)
	if err != nil || read["text"] != "plain ތާނަ text" {
		t.Fatalf("data_read text: %+v, %v", read, err)
	}

	// Confinement: another plugin's data, the app data folder and the host
	// file system stay out of reach of both data_read and a module.
	write("victim/secret.json", `{"token":"another plugin's"}`)
	write("headless/binary.bin", "\xff\xfe")
	write("headless/big.txt", strings.Repeat("x", maxHeadlessFileBytes+1))
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("host file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(global, "headless", "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(global, "victim"), filepath.Join(global, "headless", "door")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../victim/secret.json", "/etc/hosts", outside, "..", "state/../../victim/secret.json",
		"victim/secret.json", "link.txt", "door/secret.json", "a\x00b", `..\victim\secret.json`, ""} {
		args, _ := json.Marshal(map[string]any{"path": path, "scope": "global"})
		result, raw, err := headless(t, manager, env, "headless", "read", string(args))
		if err == nil || strings.Contains(raw, "another plugin") || strings.Contains(raw, "host file") {
			t.Errorf("data_read %q escaped: %+v, %v", path, result, err)
		}
	}
	wantCode(t, third(headless(t, manager, env, "headless", "read", `{"path":"missing.txt","scope":"global"}`)), model.ErrNotFound)
	wantCode(t, third(headless(t, manager, env, "headless", "read", `{"path":"binary.bin","scope":"global"}`)), model.ErrValidation)
	wantCode(t, third(headless(t, manager, env, "headless", "read", `{"path":"big.txt","scope":"global"}`)), model.ErrValidation)
	wantCode(t, third(headless(t, manager, env, "headless", "read", `{"path":"notes.txt","scope":"host"}`)), model.ErrValidation)
	wantCode(t, third(headless(t, manager, env, "bare", "read", `{"path":"notes.txt","scope":"global"}`)), model.ErrUnauthorized)
	// No vault is open, so there is no vault data.
	wantCode(t, third(headless(t, manager, env, "headless", "read", `{"path":"notes.txt"}`)), model.ErrValidation)
	if _, raw, err = headless(t, manager, env, "headless", "steal", `{}`); err != nil || raw != "null" {
		t.Fatalf("a module read another plugin's data: %s, %v", raw, err)
	}

	// A disabled plugin has no headless tools.
	if _, err := manager.SetEnabled("headless", false); err != nil {
		t.Fatal(err)
	}
	if _, handled, _ := manager.ExecuteHeadlessTool(context.Background(), "headless", "echo", nil, env); handled {
		t.Fatal("a disabled plugin ran a headless tool")
	}
}

func third(_ map[string]any, _ string, err error) error { return err }

func TestWasmModuleStaysInsideThePluginFolder(t *testing.T) {
	for name, manifest := range map[string]string{
		"traversal":     `{"id":"w","name":"W","headlessTools":[{"name":"a","description":"x","handler":"wasm","wasmModule":"../a.wasm"}]}`,
		"absolute":      `{"id":"w","name":"W","headlessTools":[{"name":"a","description":"x","handler":"wasm","wasmModule":"/tmp/a.wasm"}]}`,
		"not wasm":      `{"id":"w","name":"W","headlessTools":[{"name":"a","description":"x","handler":"wasm","wasmModule":"index.js"}]}`,
		"missing":       `{"id":"w","name":"W","headlessTools":[{"name":"a","description":"x","handler":"wasm"}]}`,
		"other handler": `{"id":"w","name":"W","headlessTools":[{"name":"a","description":"x","handler":"word_count","wasmModule":"a.wasm"}]}`,
	} {
		manager, _ := newManager(t)
		if _, err := manager.AddLocal(writePlugin(t, manifest, nil)); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A link that leaves the plugin folder is not followed, and a missing
	// module is an error, not a crash.
	manager, _ := newManager(t)
	dir := writePlugin(t, `{"id":"w","name":"W","headlessTools":[
		{"name":"linked","description":"x","handler":"wasm","wasmModule":"linked.wasm"},
		{"name":"gone","description":"x","handler":"wasm","wasmModule":"gone.wasm"}]}`, nil)
	outside := filepath.Join(t.TempDir(), "real.wasm")
	if err := os.WriteFile(outside, buildWasm(1, nil, "", echoRun), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked.wasm")); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	if _, raw, err := headless(t, manager, HeadlessEnv{}, "w", "linked", `{"n":1}`); err == nil {
		t.Fatalf("a module outside the plugin folder ran: %s", raw)
	}
	wantCode(t, third(headless(t, manager, HeadlessEnv{}, "w", "gone", `{}`)), model.ErrNotFound)
}
