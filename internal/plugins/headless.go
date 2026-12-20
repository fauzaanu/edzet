package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"edzet/internal/model"
)

const (
	workspaceReadPermission = "workspace:read"
	// maxHeadlessFileBytes caps a file data_read returns, so its JSON result
	// stays under maxResultBytes.
	maxHeadlessFileBytes = 256 << 10
	defaultIndexLimit    = 50
	maxIndexLimit        = 200
	defaultTaskLimit     = 200
	maxTaskLimit         = 1000
)

// VaultIndex is the read-only index of the open vault that headless tools may
// query. *app.Workspace implements it from memory; no plugin reaches SQLite
// or a vault file through it.
type VaultIndex interface {
	QueryIndex(query model.IndexQuery) ([]model.IndexedDocument, error)
	OutgoingLinks(id string) ([]model.WikiLink, error)
	Backlinks(id string) ([]model.Backlink, error)
	UnresolvedLinks() []model.UnresolvedLink
	LinkGraph() model.LinkGraph
	Tasks(query model.TaskQuery) []model.VaultTask
}

// HeadlessEnv is what a headless tool may reach besides its arguments. Index
// is nil where no vault index exists; Data defaults to the manager's store.
type HeadlessEnv struct {
	Index VaultIndex
	Data  *DataStore
}

// headlessRun is one headless call of one plugin.
type headlessRun struct {
	plugin Plugin
	env    HeadlessEnv
	// session is never registered: it only names the plugin and its declared
	// permissions for the data store, which confines by plugin id.
	session *PluginSession
}

func (m *Manager) newHeadlessRun(ctx context.Context, plugin Plugin, env HeadlessEnv) *headlessRun {
	if env.Data == nil {
		env.Data = m.data
	}
	permissions := make(map[string]bool, len(plugin.Permissions))
	for _, permission := range plugin.Permissions {
		permissions[permission] = true
	}
	return &headlessRun{plugin: plugin, env: env, session: &PluginSession{PluginID: plugin.ID, Revision: plugin.Revision,
		Permissions: permissions, VaultPath: m.activeVault(), Ctx: ctx, Cancel: func() {}}}
}

func (r *headlessRun) index() (VaultIndex, error) {
	if !r.session.HasPermission(workspaceReadPermission) {
		return nil, sessionRefused("plugin " + r.plugin.ID + ` needs the "workspace:read" permission`)
	}
	if r.env.Index == nil {
		return nil, failure(model.ErrUnavailable, "the vault index is not available here")
	}
	return r.env.Index, nil
}

// decodeArgs reads tool arguments into a typed value.
func decodeArgs(args map[string]any, into any) error {
	raw, err := json.Marshal(args)
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil {
		return invalid("the tool arguments have the wrong shape: %v", err)
	}
	return nil
}

func boundedLimit(limit, fallback, most int) (int, error) {
	if limit < 0 || limit > most {
		return 0, invalid("limit must be 1 to %d", most)
	}
	if limit == 0 {
		return fallback, nil
	}
	return limit, nil
}

// indexQuery answers the index_query handler: the indexed documents of the
// open vault by kind, folder, tag, metadata and tasks.
func (r *headlessRun) indexQuery(args map[string]any) (any, error) {
	index, err := r.index()
	if err != nil {
		return nil, err
	}
	var in struct {
		model.IndexQuery
		Kind any `json:"kind"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	query := in.IndexQuery
	query.Kinds = append(query.Kinds, toStringSlice(in.Kind)...)
	if kind, ok := in.Kind.(string); ok && kind != "" {
		query.Kinds = append(query.Kinds, kind)
	}
	if query.Limit, err = boundedLimit(query.Limit, defaultIndexLimit, maxIndexLimit); err != nil {
		return nil, err
	}
	documents, err := index.QueryIndex(query)
	if err != nil {
		return nil, err
	}
	if documents == nil {
		documents = []model.IndexedDocument{}
	}
	return map[string]any{"documents": documents}, nil
}

// linkGraph answers the link_graph handler: the links of one document, or the
// unresolved links or the whole graph of the vault.
func (r *headlessRun) linkGraph(args map[string]any) (any, error) {
	index, err := r.index()
	if err != nil {
		return nil, err
	}
	var in struct {
		DocumentID string `json:"documentId"`
		What       string `json:"what"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if in.What == "" {
		in.What = "graph"
		if in.DocumentID != "" {
			in.What = "document"
		}
	}
	needsDocument := in.What == "document" || in.What == "outgoing" || in.What == "backlinks"
	if needsDocument && in.DocumentID == "" {
		return nil, invalid("documentId is required for %s links", in.What)
	}
	result := map[string]any{}
	if in.What == "document" || in.What == "outgoing" {
		links, err := index.OutgoingLinks(in.DocumentID)
		if err != nil {
			return nil, err
		}
		result["outgoing"] = append([]model.WikiLink{}, links...)
	}
	if in.What == "document" || in.What == "backlinks" {
		links, err := index.Backlinks(in.DocumentID)
		if err != nil {
			return nil, err
		}
		result["backlinks"] = append([]model.Backlink{}, links...)
	}
	switch in.What {
	case "document", "outgoing", "backlinks":
	case "unresolved":
		result["unresolved"] = append([]model.UnresolvedLink{}, index.UnresolvedLinks()...)
	case "graph":
		graph := index.LinkGraph()
		result["nodes"] = append([]model.GraphNode{}, graph.Nodes...)
		result["edges"] = append([]model.GraphEdge{}, graph.Edges...)
	default:
		return nil, invalid("what must be outgoing, backlinks, unresolved or graph")
	}
	return result, nil
}

// taskList answers the task_list handler: the Markdown tasks of the vault.
func (r *headlessRun) taskList(args map[string]any) (any, error) {
	index, err := r.index()
	if err != nil {
		return nil, err
	}
	var in struct {
		model.TaskQuery
		Limit int `json:"limit"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	limit, err := boundedLimit(in.Limit, defaultTaskLimit, maxTaskLimit)
	if err != nil {
		return nil, err
	}
	tasks := index.Tasks(in.TaskQuery)
	total := len(tasks)
	tasks = append([]model.VaultTask{}, tasks[:min(limit, total)]...)
	return map[string]any{"tasks": tasks, "total": total}, nil
}

func dataScope(value any) (string, error) {
	switch scope, _ := value.(string); {
	case value == nil, scope == ScopeVault:
		return ScopeVault, nil
	case scope == ScopeGlobal:
		return ScopeGlobal, nil
	}
	return "", invalid(`scope must be "vault" or "global"`)
}

// readData returns one file of the plugin's own data folder, up to limit
// bytes. The data store confines the path with os.Root, by plugin id.
func (r *headlessRun) readData(scope, path string, limit int64) ([]byte, error) {
	file, info, err := r.env.Data.OpenFile(r.session, scope, path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info.Size() > limit {
		return nil, invalid("the file is larger than %d KiB", limit>>10)
	}
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(content)) > limit {
		return nil, failure(model.ErrUnavailable, "the file could not be read")
	}
	return content, nil
}

// dataRead answers the data_read handler: one text or JSON file of the
// plugin's own data.
func (r *headlessRun) dataRead(args map[string]any) (any, error) {
	scope, err := dataScope(args["scope"])
	if err != nil {
		return nil, err
	}
	path, _ := args["path"].(string)
	if path == "" {
		return nil, invalid("path is required")
	}
	content, err := r.readData(scope, path, maxHeadlessFileBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(content) {
		return nil, invalid("the file is not UTF-8 text")
	}
	result := map[string]any{"path": path, "scope": scope, "size": len(content), "text": string(content)}
	if hasExtension(path, ".json") {
		var parsed any
		if json.Unmarshal(content, &parsed) == nil {
			delete(result, "text")
			result["json"] = parsed
		}
	}
	return result, nil
}

// encodeHeadless turns a handler's answer into the bounded JSON of a tool result.
func encodeHeadless(value any, err error) (string, bool, error) {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			err = failure(model.ErrUnavailable, "the headless tool was cancelled")
		}
		return "", true, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", true, failure(model.ErrUnavailable, "the headless tool result could not be encoded")
	}
	if len(raw) > maxResultBytes {
		return "", true, invalid("the result exceeds 512 KiB; ask for less, for example with a lower limit")
	}
	return string(raw), true, nil
}

// AllTools returns the combined catalog of webview-synced tools and headless
// tools declared by currently enabled plugins.
func (m *Manager) AllTools() []Tool {
	if m == nil {
		return []Tool{}
	}
	rev := m.ToolsRevision()
	m.allToolsMu.Lock()
	if m.allToolsValid && m.allToolsRev == rev {
		out := slices.Clone(m.allTools)
		m.allToolsMu.Unlock()
		return out
	}
	m.allToolsMu.Unlock()

	result := m.Tools()
	seen := make(map[string]bool, len(result))
	for _, t := range result {
		seen[t.PluginID+"\x00"+t.Name] = true
	}
	list, err := m.List()
	if err != nil {
		return result
	}
	hasLocal := false
	for _, p := range list {
		if !p.Enabled || p.Error != "" {
			continue
		}
		if p.Source == SourceLocal {
			hasLocal = true
		}
		if len(p.HeadlessTools) == 0 {
			continue
		}
		for _, ht := range p.HeadlessTools {
			key := p.ID + "\x00" + ht.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			schema := ht.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			result = append(result, Tool{
				PluginID:    p.ID,
				Name:        ht.Name,
				Description: ht.Description,
				InputSchema: schema,
			})
		}
	}
	slices.SortStableFunc(result, func(a, b Tool) int {
		return strings.Compare(a.PluginID+"\x00"+a.Name, b.PluginID+"\x00"+b.Name)
	})
	if !hasLocal && m.ToolsRevision() == rev {
		m.allToolsMu.Lock()
		m.allTools = slices.Clone(result)
		m.allToolsRev = rev
		m.allToolsValid = true
		m.allToolsMu.Unlock()
	}
	return result
}

// ExecuteHeadlessTool executes a manifest-declared headless tool on an enabled
// plugin without requiring a desktop webview. It returns (resultJSON, handled, err).
// env carries the open vault's read-only index; the plugin's data and its
// WebAssembly module are confined to the plugin's own folders.
func (m *Manager) ExecuteHeadlessTool(ctx context.Context, pluginID, toolName string, args map[string]any, env HeadlessEnv) (string, bool, error) {
	if m == nil {
		return "", false, nil
	}
	if _, ok := m.enabled(pluginID); !ok {
		return "", false, nil
	}
	plugin, err := m.Get(pluginID)
	if err != nil || !plugin.Enabled || plugin.Error != "" {
		return "", false, nil
	}
	var spec *HeadlessToolSpec
	for i := range plugin.HeadlessTools {
		if plugin.HeadlessTools[i].Name == toolName {
			spec = &plugin.HeadlessTools[i]
			break
		}
	}
	if spec == nil {
		return "", false, nil
	}
	if args == nil {
		args = map[string]any{}
	}
	if err := ValidateToolInput(spec.InputSchema, args); err != nil {
		return "", true, err
	}
	if err := ctx.Err(); err != nil {
		return "", true, err
	}

	switch spec.Handler {
	case "template":
		out := spec.Template
		for k, v := range args {
			out = strings.ReplaceAll(out, "{{"+k+"}}", fmt.Sprint(v))
		}
		raw, _ := json.Marshal(map[string]any{"output": out})
		return string(raw), true, nil

	case "word_count":
		text, _ := args["text"].(string)
		words := len(strings.Fields(text))
		chars := utf8.RuneCountInString(text)
		lines := 0
		if text != "" {
			lines = strings.Count(text, "\n") + 1
		}
		raw, _ := json.Marshal(map[string]any{
			"words":      words,
			"characters": chars,
			"lines":      lines,
		})
		return string(raw), true, nil

	case "reading_stats":
		text, _ := args["text"].(string)
		wpm := 200.0
		if v, ok := asFloat(args["wordsPerMinute"]); ok && v > 0 {
			wpm = v
		}
		words := len(strings.Fields(text))
		chars := utf8.RuneCountInString(text)
		minutes := 0.0
		if words > 0 {
			minutes = math.Round((float64(words)/wpm)*10) / 10
		}
		paragraphs := 0
		for _, block := range strings.Split(strings.TrimSpace(text), "\n\n") {
			if strings.TrimSpace(block) != "" {
				paragraphs++
			}
		}
		raw, _ := json.Marshal(map[string]any{
			"words":          words,
			"characters":     chars,
			"paragraphs":     paragraphs,
			"wordsPerMinute": wpm,
			"readingMinutes": minutes,
		})
		return string(raw), true, nil

	case "json_transform":
		if keysRaw, ok := args["keys"]; ok {
			keys := toStringSlice(keysRaw)
			data, _ := args["data"].(map[string]any)
			picked := map[string]any{}
			for _, k := range keys {
				if val, exists := data[k]; exists {
					picked[k] = val
				}
			}
			raw, _ := json.Marshal(picked)
			return string(raw), true, nil
		}
		raw, _ := json.Marshal(args)
		return string(raw), true, nil

	case "frontmatter_read":
		text, _ := args["text"].(string)
		meta := parseSimpleFrontmatter(text)
		raw, _ := json.Marshal(meta)
		return string(raw), true, nil

	case "index_query":
		return encodeHeadless(m.newHeadlessRun(ctx, plugin, env).indexQuery(args))

	case "link_graph":
		return encodeHeadless(m.newHeadlessRun(ctx, plugin, env).linkGraph(args))

	case "task_list":
		return encodeHeadless(m.newHeadlessRun(ctx, plugin, env).taskList(args))

	case "data_read":
		return encodeHeadless(m.newHeadlessRun(ctx, plugin, env).dataRead(args))

	case "go":
		// A short-lived real session lets disable/reload cancel the call and
		// shares the desktop's permission, file and concurrency checks.
		session, err := m.sessions.Issue(plugin, m.activeVault())
		if err != nil {
			return "", true, err
		}
		defer m.sessions.finishTool(session)
		res, err := m.RunScript(ctx, session.Token, "go", ScriptRequest{File: spec.File, Input: args}, nil)
		if err != nil {
			return encodeHeadless(nil, err)
		}
		if !res.OK {
			return "", true, invalid("Go tool failed: %s", res.Error)
		}
		return encodeHeadless(res.Value, nil)

	case "wasm":
		return encodeHeadless(m.newHeadlessRun(ctx, plugin, env).runWasm(ctx, spec.WasmModule, args))

	default:
		return "", true, invalid("unsupported headless tool handler %q", spec.Handler)
	}
}

func parseSimpleFrontmatter(text string) map[string]string {
	result := map[string]string{}
	trimmed := strings.TrimPrefix(text, "\uFEFF")
	if !strings.HasPrefix(trimmed, "---\n") && !strings.HasPrefix(trimmed, "---\r\n") {
		return result
	}
	rest := trimmed[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return result
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" {
			result[k] = v
		}
	}
	return result
}
