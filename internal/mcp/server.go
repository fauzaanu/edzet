package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/dhivehi"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
	"edzet/internal/skills"
	"edzet/internal/spreadsheets"
	"edzet/internal/version"
	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// CatalogMode controls whether tools/list exposes progressive Search Mode
// (default) or the flat full catalog (?mode=full / --full).
type CatalogMode string

const (
	ModeSearch CatalogMode = "search"
	ModeFull   CatalogMode = "full"
)

type categoryInfo struct {
	Name        string
	Description string
}

var categoryOrder = []categoryInfo{
	{Name: "workspace", Description: "workspace status and project settings"},
	{Name: "folders", Description: "one-level vault folders"},
	{Name: "documents", Description: "notes, search, import, editing, page layout, block formatting, merge fields and fonts"},
	{Name: "academic", Description: "citations, bibliographies (APA/MLA/Chicago/Harvard/IEEE/Vancouver), integrity audits, and exact-phrase overlap checks"},
	{Name: "spreadsheets", Description: "workbooks, sheets, A1 range reads and writes, CSV/TSV/XLSX"},
	{Name: "design", Description: "editable single-artboard social posts, layers, safe zones, previews, image exports and HTML Design publication CSS"},
	{Name: "canvas", Description: "infinite canvas boards: notes, text, shapes, frames, connectors, linked cards and strokes"},
	{Name: "templates", Description: "reusable document templates"},
	{Name: "revisions", Description: "snapshots and version restore"},
	{Name: "media", Description: "vault assets/ media files"},
	{Name: "exports", Description: "Markdown, HTML, DOCX, PDF export, and sheet-to-document mail merge"},
	{Name: "presentations", Description: "slide decks: slides, layouts, notes, themes and PPTX export"},
	{Name: "settings", Description: "non-secret workspace settings"},
	{Name: "batch", Description: "atomic multi-command transactions"},
	{Name: "plugins", Description: "Plugins 2.0 and live plugin tools"},
	{Name: "skills", Description: "Agent Skills (SKILL.md / skills.md) discovery and management"},
	{Name: "updates", Description: "Edzet version and available releases (read-only)"},
	{Name: "attachments", Description: "run-scoped chat attachments"},
	{Name: "scheduling", Description: "schedule, inspect or cancel a follow-up in this chat"},
	{Name: "delegation", Description: "sub-agents on any AI provider, and stored chat threads"},
	{Name: "dhivehi language", Description: "Dhivehi dictionary lookup, Radheef search, and Thaana orthography/spellcheck"},
	{Name: "browser", Description: "Edzet Browser for research and source verification. Start with edzet_browser_status. Each Browser file has multiple tabs and a separate saved Trail"},
	{Name: "recorder", Description: "Internal screen recorder for capturing Edzet takes, inspecting event markers, trimming cuts, and exporting MP4 videos"},
}

type toolEntry struct {
	name          string
	nameLower     string
	category      string
	catLower      string
	description   string
	descLower     string
	summary       string
	readOnly      bool
	inputSchema   map[string]any
	resolvedInput *jsonschema.Resolved
	addToServer   func(*sdk.Server)
	// addDirect lists a core tool in Search Mode. It reuses the cached input
	// schema and the invoke path, so a grant derives no schemas.
	addDirect func(*sdk.Server)
	invoke    func(context.Context, *sdk.CallToolRequest, json.RawMessage) (*sdk.CallToolResult, error)
	// plugin names the plugin that owns the tool. The tool exists only while
	// that plugin is enabled.
	plugin string
}

type toolCatalog struct {
	readOnly    bool
	runtimeMode string
	workspace   *app.Workspace
	plugins     *plugins.Manager
	dhivehi     *dhivehi.Manager
	browser     *browser.Manager
	recorder    *recorder.Manager
	marketplace skillMarketplace
	entries     []*toolEntry
	byName      map[string]*toolEntry
	writeNames  map[string]bool
	// run limits one AI run's view of the catalog. Nil leaves it unrestricted.
	run           *ai.GrantOptions
	browserTarget *browserRunTarget
}

func newToolCatalog(readOnly bool, workspace *app.Workspace, p *plugins.Manager) *toolCatalog {
	return &toolCatalog{
		readOnly:    readOnly,
		runtimeMode: RuntimeHeadless,
		workspace:   workspace,
		plugins:     p,
		byName:      map[string]*toolEntry{},
		writeNames:  map[string]bool{},
	}
}

// gate hands the named tools to a plugin. Names the catalog left out, such as
// write tools in read-only mode, are skipped.
func (cat *toolCatalog) gate(pluginID string, names ...string) {
	for _, name := range names {
		if entry := cat.byName[name]; entry != nil {
			entry.plugin = pluginID
		}
	}
}

// available reports whether the run may see a tool and the tool's plugin, if
// any, is enabled.
func (cat *toolCatalog) available(entry *toolEntry) bool {
	return !cat.hidden(entry.name) && cat.enabled(entry)
}

// enabled reports whether a tool's plugin, if any, is enabled.
func (cat *toolCatalog) enabled(entry *toolEntry) bool {
	return entry.plugin == "" || cat.plugins.IsEnabled(entry.plugin)
}

func unavailableTool(name string) *sdk.CallToolResult {
	return toolErrorResult(domainError(&model.Error{Code: model.ErrNotFound,
		Message: "tool " + name + " is unavailable because the plugin that provides it is turned off"}).Error())
}

func buildCatalog(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, files []ai.AttachedFile, readOnly bool) *toolCatalog {
	return buildCatalogFor(workspace, exports, manager, skillsManager, files, readOnly, nil)
}

// buildCatalogFor also registers the sub-agent tools when the process has a
// sub-agent runtime. Each run still sees them only through its own grant.
func buildCatalogFor(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, files []ai.AttachedFile, readOnly bool, subagents *app.Subagents) *toolCatalog {
	return buildCatalogWithDhivehi(workspace, exports, manager, skillsManager, files, readOnly, subagents, nil)
}

func buildCatalogWithDhivehi(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, files []ai.AttachedFile, readOnly bool, subagents *app.Subagents, dhivehiMgr *dhivehi.Manager) *toolCatalog {
	return buildCatalogWithAll(workspace, exports, manager, skillsManager, files, readOnly, subagents, dhivehiMgr, nil, nil)
}

func buildCatalogWithAll(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, files []ai.AttachedFile, readOnly bool, subagents *app.Subagents, dhivehiMgr *dhivehi.Manager, browserMgr *browser.Manager, rec *recorder.Manager) *toolCatalog {
	return buildCatalogWithMarketplace(workspace, exports, manager, skillsManager, nil, files, readOnly, subagents, dhivehiMgr, browserMgr, rec)
}

func buildCatalogWithMarketplace(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, market skillMarketplace, files []ai.AttachedFile, readOnly bool, subagents *app.Subagents, dhivehiMgr *dhivehi.Manager, browserMgr *browser.Manager, rec *recorder.Manager) *toolCatalog {
	cat := newToolCatalog(readOnly, workspace, manager)
	cat.dhivehi = dhivehiMgr
	cat.browser = browserMgr
	cat.recorder = rec
	if market != nil {
		cat.marketplace = market
	} else if skillsManager != nil {
		cat.marketplace = skills.NewMarketplace(skillsManager)
	}
	registerTools(cat, workspace, exports, manager, skillsManager)
	registerAcademicTools(cat, workspace)
	registerDhivehiTools(cat)
	registerBrowserTools(cat)
	registerRecorderTools(cat, rec)
	registerAttachments(cat, files)
	registerDelegationTools(cat, subagents)
	return cat
}

// NewServer constructs a read-write MCP server in default Search Mode.
func NewServer(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager) *sdk.Server {
	return newServer(workspace, exports, manager, skillsManager, nil, false, ModeSearch)
}

// NewServerWithMode constructs a read-write MCP server in the requested mode.
func NewServerWithMode(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, mode CatalogMode) *sdk.Server {
	return newServer(workspace, exports, manager, skillsManager, nil, false, mode)
}

func newServerWithDhivehi(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, dhivehiMgr *dhivehi.Manager, mode CatalogMode) *sdk.Server {
	cat := buildCatalogWithDhivehi(workspace, exports, manager, skillsManager, nil, false, nil, dhivehiMgr)
	return serverFromCatalog(cat, mode)
}

func newServer(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, skillsManager *skills.Manager, files []ai.AttachedFile, readOnly bool, mode CatalogMode) *sdk.Server {
	cat := buildCatalog(workspace, exports, manager, skillsManager, files, readOnly)
	return serverFromCatalog(cat, mode)
}

func withToolActor(ctx context.Context, run *ai.GrantOptions, name string, rawArgs json.RawMessage) context.Context {
	toolName, _, ctx := getOrResolveActivityCall(ctx, name, rawArgs)
	if run != nil {
		ctx = browser.WithAgentProject(ctx, run.ProjectID)
		kind := "chat"
		if run.Depth > 0 {
			kind = "subagent"
		}
		return model.WithMutationActor(ctx, model.MutationActor{
			Source:         model.RevisionAI,
			Kind:           kind,
			RunID:          run.RunID,
			ThreadID:       run.ThreadID,
			ParentThreadID: run.ParentThreadID,
			ParentRunID:    run.ParentRunID,
			Harness:        run.Harness,
			Model:          run.Model,
			Prompt:         run.PromptSummary,
			ToolName:       toolName,
		})
	}
	return model.WithMutationActor(ctx, model.MutationActor{
		Source:   model.RevisionMCP,
		Kind:     "external_mcp",
		ToolName: toolName,
	})
}

func serverFromCatalog(cat *toolCatalog, mode CatalogMode) *sdk.Server {
	if mode == "" {
		mode = ModeSearch
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "edzet", Title: "Edzet", Version: version.Version}, nil)
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			ctx = withCatalogMode(ctx, mode)
			if cat.browserTarget != nil {
				ctx = context.WithValue(ctx, browserTargetKey{}, cat.browserTarget)
			}
			if call, ok := request.(*sdk.CallToolRequest); ok && method == "tools/call" {
				ctx = withToolActor(ctx, cat.run, call.Params.Name, json.RawMessage(call.Params.Arguments))
			}
			return next(ctx, method, request)
		}
	})
	if cat.run != nil {
		applyRunOptions(server, cat)
	} else {
		applyGlobalGates(server, cat)
	}
	if mode == ModeFull {
		// A full catalog lists what is enabled now. A tool whose plugin is
		// turned off later still refuses to run.
		for _, entry := range cat.entries {
			if cat.available(entry) {
				entry.addToServer(server)
			}
		}
		if !cat.readOnly && cat.plugins != nil {
			for _, pt := range cat.plugins.AllTools() {
				tool := pt
				schema := tool.InputSchema
				if len(schema) == 0 {
					schema = map[string]any{"type": "object"}
				}
				desc := strings.TrimSpace(tool.Description)
				if desc == "" {
					desc = "Plugin tool exposed by " + tool.PluginID
				}
				server.AddTool(&sdk.Tool{
					Name:        dynamicPluginToolName(tool.PluginID, tool.Name),
					Description: "[plugin:" + tool.PluginID + "] " + desc,
					InputSchema: schema,
				}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
					return invokeDynamicPluginToolFor(ctx, req, cat.plugins, cat.workspace, tool, req.Params.Arguments), nil
				})
			}
		}
		return server
	}
	registerSearchMode(server, cat)
	return server
}

func readTool(name string) bool {
	// check_updates only reads the official release list. The two sub-agent
	// reads change no document. Dhivehi lookup/check, browser status/snapshot/
	// diagnostics, and inspect_* are pure reads.
	return name == "detect_mask_targets" || name == "design_catalog" || name == "preview_design" || name == "lint_design" || name == "screenshot_ui" || name == "check_updates" || name == "orchestrator_capabilities" || name == "task_status" ||
		name == "lookup_dhivehi" || name == "check_dhivehi" ||
		name == "run_analysis" || name == "profile_range" || name == "preview_chart" ||
		name == "evaluate_dashboard" || name == "preview_dashboard" ||
		name == "browser_status" || name == "browser_snapshot" || name == "browser_screenshot" ||
		name == "browser_inspect_elements" || name == "browser_list_annotations" ||
		name == "browser_diagnostics" || name == "browser_extensions_list" ||
		name == "recorder_status" || name == "recorder_list_takes" || name == "recorder_get_markers" ||
		name == "discover_skills" || name == "preview_discoverable_skill" ||
		name == "audit_citations" || name == "check_phrase_overlap" || name == "extract_exact_phrases" ||
		strings.HasPrefix(name, "get_") || strings.HasPrefix(name, "list_") || strings.HasPrefix(name, "read_") || strings.HasPrefix(name, "search_") || strings.HasPrefix(name, "inspect_")
}

func domainError(err error) error {
	var domain *model.Error
	if errors.As(err, &domain) {
		data, _ := json.Marshal(domain)
		return errors.New(string(data))
	}
	return errors.New("workspace operation failed")
}

func oneLineSummary(description string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(description), "\n")
	if len(line) > 160 {
		return line[:157] + "..."
	}
	return line
}

func tool[In, Out any](cat *toolCatalog, category, name, description string, fn func(context.Context, *sdk.CallToolRequest, In) (Out, error)) {
	toolRaw(cat, category, name, description, func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		out, err := fn(ctx, req, in)
		return nil, out, err
	})
}

func toolRaw[In, Out any](cat *toolCatalog, category, name, description string, fn func(context.Context, *sdk.CallToolRequest, In) (*sdk.CallToolResult, Out, error)) {
	fullName := "edzet_" + name
	isRead := readTool(name)
	if !isRead {
		cat.writeNames[fullName] = true
	}
	if cat.readOnly && !isRead && !researchBrowserTool(fullName) {
		return
	}
	schemaMap, resolved := inputSchemaFor[In](fullName)
	var entry *toolEntry
	entry = &toolEntry{
		name:          fullName,
		nameLower:     strings.ToLower(fullName),
		category:      category,
		catLower:      strings.ToLower(category),
		description:   description,
		descLower:     strings.ToLower(description),
		summary:       oneLineSummary(description),
		readOnly:      isRead,
		inputSchema:   schemaMap,
		resolvedInput: resolved,
		addToServer: func(s *sdk.Server) {
			var schema any
			switch reflect.TypeFor[In]() {
			case reflect.TypeFor[app.ChartPreviewRequest](), reflect.TypeFor[app.ChartApplyRequest]():
				schema = schemaMap
			}
			if name == "create_design" || name == "edit_design" {
				schema = schemaMap
			}
			sdk.AddTool(s, &sdk.Tool{
				InputSchema: schema,
				Name:        fullName,
				Description: description,
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: isRead},
			}, func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
				if !cat.enabled(entry) {
					var zero Out
					return unavailableTool(fullName), zero, nil
				}
				res, out, err := fn(ctx, req, in)
				if err != nil {
					return nil, out, domainError(err)
				}
				return res, out, nil
			})
		},
		invoke: func(ctx context.Context, outer *sdk.CallToolRequest, rawArgs json.RawMessage) (*sdk.CallToolResult, error) {
			if !cat.enabled(entry) {
				return unavailableTool(fullName), nil
			}
			if len(rawArgs) == 0 || string(rawArgs) == "null" {
				rawArgs = json.RawMessage(`{}`)
			}
			var generic any
			if err := json.Unmarshal(rawArgs, &generic); err != nil {
				return toolErrorResult("invalid arguments JSON: " + err.Error()), nil
			}
			if err := resolved.Validate(generic); err != nil {
				return toolErrorResult("invalid arguments for " + fullName + ": " + err.Error()), nil
			}
			var in In
			if err := json.Unmarshal(rawArgs, &in); err != nil {
				return toolErrorResult("invalid arguments for " + fullName + ": " + err.Error()), nil
			}
			innerReq := &sdk.CallToolRequest{
				Params: &sdk.CallToolParamsRaw{
					Name:      fullName,
					Arguments: rawArgs,
				},
			}
			if outer != nil {
				innerReq.Session = outer.Session
				innerReq.Extra = outer.Extra
			}
			res, out, err := fn(ctx, innerReq, in)
			if err != nil {
				return toolErrorResult(domainError(err).Error()), nil
			}
			if res != nil {
				return res, nil
			}
			encoded, err := json.Marshal(out)
			if err != nil {
				return toolErrorResult("failed to encode tool result"), nil
			}
			return &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: string(encoded)}},
				StructuredContent: out,
			}, nil
		},
	}
	entry.addDirect = func(s *sdk.Server) {
		s.AddTool(&sdk.Tool{
			Name:        fullName,
			Description: description,
			InputSchema: schemaMap,
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: isRead},
		}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return entry.invoke(ctx, req, req.Params.Arguments)
		})
	}
	cat.entries = append(cat.entries, entry)
	cat.byName[fullName] = entry
}

// cachedSchema is the input schema of one Go input type. Input types are
// fixed at compile time, so the schema is derived once and shared read-only
// by every catalog.
type cachedSchema struct {
	schemaMap map[string]any
	resolved  *jsonschema.Resolved
}

var schemaCache sync.Map // reflect.Type -> cachedSchema

func inputSchemaFor[In any](fullName string) (map[string]any, *jsonschema.Resolved) {
	key := reflect.TypeFor[In]()
	if cached, ok := schemaCache.Load(key); ok {
		entry := cached.(cachedSchema)
		return entry.schemaMap, entry.resolved
	}
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic("edzet mcp schema for " + fullName + ": " + err.Error())
	}
	// The picker, native validation and both MCP catalogs accept the same marks.
	switch key {
	case reflect.TypeFor[app.ChartPreviewRequest](), reflect.TypeFor[app.ChartApplyRequest]():
		kind := schema.Properties["changes"].Items.Properties["type"]
		for _, capability := range spreadsheets.ChartCapabilities() {
			kind.Enum = append(kind.Enum, capability.Value)
		}
	}
	if fullName == "edzet_create_design" || fullName == "edzet_edit_design" {
		describeDesignInput(schema, fullName == "edzet_edit_design")
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic("edzet mcp resolve schema for " + fullName + ": " + err.Error())
	}
	schemaBytes, err := json.Marshal(schema)
	if err != nil {
		panic("edzet mcp marshal schema for " + fullName + ": " + err.Error())
	}
	var schemaMap map[string]any
	if err := json.Unmarshal(schemaBytes, &schemaMap); err != nil {
		panic("edzet mcp decode schema for " + fullName + ": " + err.Error())
	}
	cached, _ := schemaCache.LoadOrStore(key, cachedSchema{schemaMap: schemaMap, resolved: resolved})
	entry := cached.(cachedSchema)
	return entry.schemaMap, entry.resolved
}

func toolErrorResult(msg string) *sdk.CallToolResult {
	return &sdk.CallToolResult{
		IsError: true,
		Content: []sdk.Content{&sdk.TextContent{Text: msg}},
	}
}
