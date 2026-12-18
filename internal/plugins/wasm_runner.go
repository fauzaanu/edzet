package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"edzet/internal/model"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// A "wasm" headless tool is a WebAssembly module inside the plugin folder,
// run by wazero, a pure Go runtime: nothing here needs cgo or starts a
// process. The module gets no WASI, so it has no files, no network, no clock,
// no environment and no way to run a program. Its only imports are the three
// functions of the "edzet" host module below, and each of those reaches no
// further than the plugin's own data folder and the read-only vault index.
//
// The module exports:
//
//	memory                               its linear memory
//	edzet_alloc(size i32) -> ptr i32     room for size bytes
//	edzet_run(ptr i32, len i32) -> i64   runs the tool on the JSON arguments
//
// It may import, from the module "edzet":
//
//	data_read(path, pathLen, scope i32) -> i64
//	data_write(path, pathLen, data, dataLen, scope i32) -> i32   1 when saved
//	index(request, requestLen i32) -> i64
//
// scope is 0 for the vault's data and 1 for global data. A returned i64 packs
// a pointer in its high half and a length in its low half, in memory that
// the host asked edzet_alloc for; 0 means there is no answer. The index
// request is JSON such as {"op":"index_query","args":{"tag":"todo"}}, with
// the op and arguments of the index_query, link_graph and task_list handlers,
// and its answer is theirs. edzet_run returns the tool's JSON result.

const (
	wasmHostModule = "edzet"
	wasmAlloc      = "edzet_alloc"
	wasmRun        = "edzet_run"
	// 1024 pages of 64 KiB are the 64 MiB a module's memory may grow to.
	wasmMemoryPages    = 1024
	maxWasmModuleBytes = 32 << 20
	// A module may read a larger data file than data_read returns to an AI.
	maxWasmFileBytes = 16 << 20
	// wasmConcurrency caps the modules running at once, over all plugins.
	wasmConcurrency = 4
	// maxWasmBinaryCacheBytes bounds cached .wasm files in memory.
	maxWasmBinaryCacheBytes = 64 << 20
)

// wasmTimeout ends a module that does not return.
var wasmTimeout = 15 * time.Second

var wasmSlots = make(chan struct{}, wasmConcurrency)

// wasmCompilationCache shares compiled machine code across per-call sandboxes.
// Each call still instantiates a fresh Runtime with fresh linear memory and
// strict memory/timeout limits, while skipping repeated JIT compilation.
var wasmCompilationCache = wazero.NewCompilationCache()

type cachedWasmBinary struct {
	size    int64
	modTime time.Time
	data    []byte
}

var (
	wasmBinaryMu    sync.Mutex
	wasmBinaryCache = map[string]cachedWasmBinary{}
	wasmBinaryBytes int64
)

// wasmHost is what a running module may reach. A nil function, or one that
// fails, answers the module with 0.
type wasmHost struct {
	dataRead  func(scope, path string) ([]byte, error)
	dataWrite func(ctx context.Context, scope, path string, data []byte) error
	index     func(request []byte) ([]byte, error)
}

func wasmFailure(message string) error {
	return failure(model.ErrUnavailable, "the WebAssembly tool "+message)
}

func wasmScope(scope uint32) (string, bool) {
	switch scope {
	case 0:
		return ScopeVault, true
	case 1:
		return ScopeGlobal, true
	}
	return "", false
}

// wasmGive copies data into memory the module allocates and returns the
// packed pointer and length, or 0.
func wasmGive(ctx context.Context, module api.Module, data []byte) uint64 {
	alloc := module.ExportedFunction(wasmAlloc)
	if alloc == nil || len(data) == 0 || len(data) > maxWasmFileBytes {
		return 0
	}
	at, err := alloc.Call(ctx, uint64(len(data)))
	if err != nil || len(at) != 1 || uint32(at[0]) == 0 || !module.Memory().Write(uint32(at[0]), data) {
		return 0
	}
	return uint64(uint32(at[0]))<<32 | uint64(len(data))
}

func wasmText(module api.Module, at, length uint32) (string, bool) {
	raw, ok := module.Memory().Read(at, length)
	return string(raw), ok && length <= maxDataPathBytes
}

// runWasmModule runs one call of a module and returns its JSON result. It is
// the whole sandbox: callers pass only the bytes and the host functions.
func runWasmModule(ctx context.Context, binary, input []byte, host wasmHost) ([]byte, error) {
	select {
	case wasmSlots <- struct{}{}:
		defer func() { <-wasmSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, wasmTimeout)
	defer cancel()

	// WithCloseOnContextDone stops a module that loops; the memory limit
	// refuses one that declares or grows past 64 MiB.
	runtime := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCompilationCache(wasmCompilationCache).
		WithMemoryLimitPages(wasmMemoryPages).WithCloseOnContextDone(true))
	defer runtime.Close(context.WithoutCancel(ctx))

	_, err := runtime.NewHostModuleBuilder(wasmHostModule).
		NewFunctionBuilder().WithFunc(func(ctx context.Context, module api.Module, path, pathLen, scope uint32) uint64 {
		name, ok := wasmText(module, path, pathLen)
		where, known := wasmScope(scope)
		if !ok || !known || host.dataRead == nil {
			return 0
		}
		content, err := host.dataRead(where, name)
		if err != nil {
			return 0
		}
		return wasmGive(ctx, module, content)
	}).Export("data_read").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, module api.Module, path, pathLen, data, dataLen, scope uint32) uint32 {
		name, ok := wasmText(module, path, pathLen)
		where, known := wasmScope(scope)
		content, readable := module.Memory().Read(data, dataLen)
		if !ok || !known || !readable || host.dataWrite == nil {
			return 0
		}
		// The memory may move while the host writes, so write a copy.
		if host.dataWrite(ctx, where, name, bytes.Clone(content)) != nil {
			return 0
		}
		return 1
	}).Export("data_write").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, module api.Module, request, requestLen uint32) uint64 {
		raw, ok := module.Memory().Read(request, requestLen)
		if !ok || requestLen > maxSchemaBytes || host.index == nil {
			return 0
		}
		answer, err := host.index(bytes.Clone(raw))
		if err != nil {
			return 0
		}
		return wasmGive(ctx, module, answer)
	}).Export("index").
		Instantiate(ctx)
	if err != nil {
		return nil, wasmFailure("could not be prepared")
	}

	compiled, err := runtime.CompileModule(ctx, binary)
	if err != nil {
		return nil, invalid("the WebAssembly module is not valid")
	}
	for _, imported := range compiled.ImportedFunctions() {
		if from, name, _ := imported.Import(); from != wasmHostModule {
			return nil, invalid("the WebAssembly module imports %s.%s; only the edzet host functions exist, with no WASI, files, network or processes", from, name)
		}
	}
	// A reactor module initializes itself; a command's _start is never run.
	module, err := runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	if err != nil {
		if ctx.Err() != nil {
			return nil, wasmFailure("ran out of time")
		}
		return nil, invalid("the WebAssembly module could not start; it may import a function Edzet does not offer or need more than 64 MiB of memory")
	}
	alloc, run := module.ExportedFunction(wasmAlloc), module.ExportedFunction(wasmRun)
	if alloc == nil || run == nil || module.Memory() == nil ||
		!wasmSignature(alloc, 1, api.ValueTypeI32) || !wasmSignature(run, 2, api.ValueTypeI64) {
		return nil, invalid("the WebAssembly module must export memory, edzet_alloc(i32) i32 and edzet_run(i32, i32) i64")
	}

	fail := func(err error) error {
		if ctx.Err() != nil {
			return wasmFailure("ran out of time")
		}
		_ = err
		return wasmFailure("stopped with an error")
	}
	at, err := alloc.Call(ctx, uint64(len(input)))
	if err != nil {
		return nil, fail(err)
	}
	if !module.Memory().Write(uint32(at[0]), input) {
		return nil, wasmFailure("gave no room for its arguments")
	}
	packed, err := run.Call(ctx, uint64(uint32(at[0])), uint64(len(input)))
	if err != nil {
		return nil, fail(err)
	}
	length := uint32(packed[0])
	if length == 0 {
		return []byte("null"), nil
	}
	if length > maxResultBytes {
		return nil, invalid("the result exceeds 512 KiB")
	}
	result, ok := module.Memory().Read(uint32(packed[0]>>32), length)
	if !ok || !json.Valid(result) {
		return nil, invalid("the WebAssembly tool did not return JSON")
	}
	return bytes.Clone(result), nil
}

func wasmSignature(function api.Function, params int, result api.ValueType) bool {
	definition := function.Definition()
	for _, param := range definition.ParamTypes() {
		if param != api.ValueTypeI32 {
			return false
		}
	}
	results := definition.ResultTypes()
	return len(definition.ParamTypes()) == params && len(results) == 1 && results[0] == result
}

// readWasmModule reads a plugin's module through os.Root, so a path or a
// link that leaves the plugin folder is refused.
func readWasmModule(plugin Plugin, name string) ([]byte, error) {
	if plugin.Path == "" {
		return nil, failure(model.ErrUnavailable, "built-in plugins have no WebAssembly tools")
	}
	if !validAssetPath(name) || !hasExtension(name, ".wasm") {
		return nil, invalid("wasmModule must be a .wasm file inside the plugin")
	}
	root, err := os.OpenRoot(plugin.Path)
	if err != nil {
		return nil, failure(model.ErrUnavailable, "the plugin folder is unavailable")
	}
	defer root.Close()
	rel := filepath.FromSlash(name)
	info, err := root.Stat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, failure(model.ErrNotFound, "the plugin has no file "+name)
	}
	if err != nil {
		return nil, failure(model.ErrUnavailable, "the WebAssembly module could not be opened")
	}
	if !info.Mode().IsRegular() {
		return nil, invalid("wasmModule is not a file")
	}
	if info.Size() > maxWasmModuleBytes {
		return nil, invalid("the WebAssembly module is larger than 32 MiB")
	}

	cacheKey := plugin.Path + "\x00" + name
	wasmBinaryMu.Lock()
	if cached, ok := wasmBinaryCache[cacheKey]; ok && cached.size == info.Size() && cached.modTime.Equal(info.ModTime()) {
		data := cached.data
		wasmBinaryMu.Unlock()
		return data, nil
	}
	wasmBinaryMu.Unlock()

	file, err := root.Open(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, failure(model.ErrNotFound, "the plugin has no file "+name)
	}
	if err != nil {
		return nil, failure(model.ErrUnavailable, "the WebAssembly module could not be opened")
	}
	defer file.Close()
	binary, err := io.ReadAll(io.LimitReader(file, maxWasmModuleBytes+1))
	if err != nil || len(binary) > maxWasmModuleBytes {
		return nil, failure(model.ErrUnavailable, "the WebAssembly module could not be read")
	}

	wasmBinaryMu.Lock()
	if prev, ok := wasmBinaryCache[cacheKey]; ok {
		wasmBinaryBytes -= int64(len(prev.data))
		delete(wasmBinaryCache, cacheKey)
	}
	if int64(len(binary)) <= maxWasmBinaryCacheBytes {
		if wasmBinaryBytes+int64(len(binary)) > maxWasmBinaryCacheBytes {
			wasmBinaryCache = map[string]cachedWasmBinary{}
			wasmBinaryBytes = 0
		}
		wasmBinaryCache[cacheKey] = cachedWasmBinary{size: info.Size(), modTime: info.ModTime(), data: binary}
		wasmBinaryBytes += int64(len(binary))
	}
	wasmBinaryMu.Unlock()
	return binary, nil
}

// indexRequest answers a module's index import with the result of the
// matching declarative handler.
func (r *headlessRun) indexRequest(request []byte) ([]byte, error) {
	var in struct {
		Op   string         `json:"op"`
		Args map[string]any `json:"args"`
	}
	if err := json.Unmarshal(request, &in); err != nil {
		return nil, invalid("the index request is not JSON")
	}
	if in.Args == nil {
		in.Args = map[string]any{}
	}
	var answer any
	var err error
	switch in.Op {
	case "index_query":
		answer, err = r.indexQuery(in.Args)
	case "link_graph":
		answer, err = r.linkGraph(in.Args)
	case "task_list":
		answer, err = r.taskList(in.Args)
	default:
		err = invalid("the index op must be index_query, link_graph or task_list")
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(answer)
}

// runWasm answers the wasm handler with the module's own JSON result.
func (r *headlessRun) runWasm(ctx context.Context, name string, args map[string]any) (any, error) {
	binary, err := readWasmModule(r.plugin, name)
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(args)
	if err != nil {
		return nil, invalid("the tool arguments could not be encoded")
	}
	result, err := runWasmModule(ctx, binary, input, wasmHost{
		dataRead: func(scope, path string) ([]byte, error) { return r.readData(scope, path, maxWasmFileBytes) },
		dataWrite: func(ctx context.Context, scope, path string, data []byte) error {
			_, err := r.env.Data.Write(ctx, r.session, scope, path, bytes.NewReader(data), "", nil)
			return err
		},
		index: r.indexRequest,
	})
	if err != nil {
		return nil, err
	}
	return json.RawMessage(result), nil
}
