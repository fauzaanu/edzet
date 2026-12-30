package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	searchToolName = "edzet_search_tools"
	callToolName   = "edzet_call_tool"
)

type searchToolsInput struct {
	Category string   `json:"category,omitempty" jsonschema:"Filter by one category name (e.g. documents, academic, folders, skills, plugins)"`
	Query    string   `json:"query,omitempty" jsonschema:"Keyword search across tool name, description, and category"`
	Names    []string `json:"names,omitempty" jsonschema:"Exact edzet_* tool names to fetch full JSON schemas for"`
}

type toolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ReadOnly    bool   `json:"readOnly"`
}

type categoryDirectory struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Count       int           `json:"count"`
	Tools       []toolSummary `json:"tools"`
}

type discoveredTool struct {
	Name        string         `json:"name"`
	Category    string         `json:"category"`
	Description string         `json:"description"`
	ReadOnly    bool           `json:"readOnly"`
	InputSchema map[string]any `json:"inputSchema"`
	PluginID    string         `json:"pluginId,omitempty"`
	PluginTool  string         `json:"pluginTool,omitempty"`
	nameLower   string
	catLower    string
	descLower   string
}

type searchToolsResult struct {
	Mode       string              `json:"mode"`
	Categories []categoryDirectory `json:"categories,omitempty"`
	Tools      []discoveredTool    `json:"tools,omitempty"`
	TotalTools int                 `json:"totalTools"`
	// Omitted names matching tools left out to keep the result small; fetch
	// them with names.
	Omitted []string `json:"omitted,omitempty"`
}

// searchResultBudget keeps one edzet_search_tools result under about 10 KB,
// which agents such as Antigravity read without spilling it to a file.
const searchResultBudget = 10 << 10

// fitSchemas keeps the best-ranked tools whose schemas fit the budget and
// names the rest. The first match is always returned whole.
func fitSchemas(tools []discoveredTool) searchToolsResult {
	result := searchToolsResult{Mode: "schemas", TotalTools: len(tools)}
	used := 256
	const minToolJSON = 80
	for _, tool := range tools {
		// Short-circuit before marshalling when even the tool's fixed metadata
		// cannot fit in the remaining budget.
		if len(result.Tools) > 0 && used+minToolJSON+len(tool.Name)+len(tool.Category)+len(tool.Description) > searchResultBudget {
			result.Omitted = append(result.Omitted, tool.Name)
			used += len(tool.Name) + 3
			continue
		}
		data, _ := json.Marshal(tool)
		if len(result.Tools) > 0 && used+len(data) > searchResultBudget {
			result.Omitted = append(result.Omitted, tool.Name)
			used += len(tool.Name) + 3
			continue
		}
		used += len(data) + 1
		result.Tools = append(result.Tools, tool)
	}
	for len(result.Tools) > 1 {
		if data, _ := json.Marshal(result); len(data) <= searchResultBudget {
			break
		}
		last := result.Tools[len(result.Tools)-1]
		result.Tools = result.Tools[:len(result.Tools)-1]
		result.Omitted = append([]string{last.Name}, result.Omitted...)
	}
	return result
}

// fitDirectory drops per-tool descriptions when the directory is over the
// budget, keeping every tool name.
func fitDirectory(dirs []categoryDirectory) []categoryDirectory {
	if data, _ := json.Marshal(dirs); len(data) <= searchResultBudget {
		return dirs
	}
	for i := range dirs {
		for j := range dirs[i].Tools {
			dirs[i].Tools[j].Description = ""
		}
	}
	return dirs
}

type callToolInput struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

var callToolInputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "name": {
      "type": "string",
      "description": "Exact edzet_* tool name discovered via edzet_search_tools"
    },
    "arguments": {
      "type": "object",
      "description": "JSON arguments object matching the target tool inputSchema"
    }
  },
  "required": ["name"],
  "additionalProperties": false
}`)

func dynamicPluginToolName(pluginID, toolName string) string {
	return "edzet_plugin_" + pluginID + "__" + toolName
}

func (cat *toolCatalog) dynamicPluginEntries() []discoveredTool {
	if cat.readOnly || cat.plugins == nil {
		return nil
	}
	live := cat.plugins.AllTools()
	if len(live) == 0 {
		return nil
	}
	out := make([]discoveredTool, 0, len(live))
	for _, pt := range live {
		schema := map[string]any{"type": "object"}
		if len(pt.InputSchema) > 0 {
			schema = pt.InputSchema
		}
		desc := strings.TrimSpace(pt.Description)
		if desc == "" {
			desc = "Plugin tool exposed by " + pt.PluginID
		}
		fullName := dynamicPluginToolName(pt.PluginID, pt.Name)
		fullDesc := "[plugin:" + pt.PluginID + "] " + desc
		out = append(out, discoveredTool{
			Name:        fullName,
			Category:    "plugins",
			Description: fullDesc,
			ReadOnly:    false,
			InputSchema: schema,
			PluginID:    pt.PluginID,
			PluginTool:  pt.Name,
			nameLower:   strings.ToLower(fullName),
			catLower:    "plugins",
			descLower:   strings.ToLower(fullDesc),
		})
	}
	return out
}

func (cat *toolCatalog) allDiscoverable() []discoveredTool {
	dyn := cat.dynamicPluginEntries()
	out := make([]discoveredTool, 0, len(cat.entries)+len(dyn))
	for _, e := range cat.entries {
		if !cat.available(e) {
			continue
		}
		out = append(out, discoveredTool{
			Name:        e.name,
			Category:    e.category,
			Description: e.description,
			ReadOnly:    e.readOnly,
			InputSchema: e.inputSchema,
			nameLower:   e.nameLower,
			catLower:    e.catLower,
			descLower:   e.descLower,
		})
	}
	out = append(out, dyn...)
	return out
}

func (cat *toolCatalog) searchDescription() string {
	counts := map[string]int{}
	for _, e := range cat.entries {
		if cat.available(e) {
			counts[e.category]++
		}
	}
	var parts []string
	for _, info := range categoryOrder {
		count := counts[info.Name]
		if count == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s (%d: %s)", info.Name, count, info.Description))
	}
	return "Search additional Edzet tools and load their full JSON input schemas on demand. " +
		"The core everyday tools are already listed directly: call those without searching, and use this for any other Edzet tool. " +
		"Call with no arguments for the category directory, or filter with category, query, or names. " +
		"Categories: " + strings.Join(parts, "; ") + "."
}

// directory lists every tool name by category.
func directory(all []discoveredTool) searchToolsResult {
	byCat := map[string][]toolSummary{}
	for _, t := range all {
		byCat[t.Category] = append(byCat[t.Category], toolSummary{
			Name:        t.Name,
			Description: oneLineSummary(t.Description),
			ReadOnly:    t.ReadOnly,
		})
	}
	dirs := make([]categoryDirectory, 0, len(categoryOrder))
	for _, info := range categoryOrder {
		list := byCat[info.Name]
		if len(list) == 0 {
			continue
		}
		dirs = append(dirs, categoryDirectory{
			Name:        info.Name,
			Description: info.Description,
			Count:       len(list),
			Tools:       list,
		})
	}
	return searchToolsResult{
		Mode:       "directory",
		Categories: fitDirectory(dirs),
		TotalTools: len(all),
	}
}

// coreTools are the everyday tools Search Mode lists directly, next to the two
// meta-tools. A name the catalog lacks (read-only runs, no attachments, a run
// in Manual skills mode, a run that may not start sub-agents) is not listed.
var coreTools = slices.Concat([]string{
	"edzet_list_designs", "edzet_get_design", "edzet_lint_design", "edzet_preview_design", "edzet_design_catalog", "edzet_detect_mask_targets",
	"edzet_list_media", "edzet_inspect_media", "edzet_list_fonts", "edzet_get_canvas",
	"edzet_create_design", "edzet_edit_design", "edzet_resize_design", "edzet_export_design", "edzet_mask_layer", "edzet_refine_mask_edge", "edzet_design_edit_image_layer",
	"edzet_create_canvas", "edzet_edit_canvas",
	"edzet_get_mcp_context",
	"edzet_get_document", "edzet_list_documents", "edzet_search_documents", "edzet_create_document", "edzet_update_document",
	"edzet_update_document_layout", "edzet_edit_document_blocks",
	"edzet_list_folders", "edzet_list_open_folders",
	"edzet_get_document_design", "edzet_update_document_design",
	"edzet_create_presentation", "edzet_get_presentation", "edzet_set_slide", "edzet_add_slide",
	"edzet_update_presentation_theme", "edzet_list_deck_designs", "edzet_check_presentation",
	"edzet_create_spreadsheet", "edzet_list_sheets", "edzet_read_range", "edzet_write_range",
	"edzet_read_attachment",
	"edzet_read_skill", "edzet_read_skill_file",
	"edzet_schedule_task",
	"edzet_list_chat_threads", "edzet_read_chat_thread",
	capabilitiesToolName, delegateToolName, taskStatusToolName,
}, browserToolNames)

// registerCoreTools adds the core tools. A core tool of a plugin is listed only
// while that plugin is on, checked on every tools/list because a stdio server
// outlives plugin changes.
func registerCoreTools(server *sdk.Server, cat *toolCatalog) {
	gated := map[string]*toolEntry{}
	for _, name := range coreTools {
		entry := cat.byName[name]
		if entry == nil || cat.hidden(name) {
			continue
		}
		entry.addDirect(server)
		if entry.plugin != "" {
			gated[name] = entry
		}
	}
	if len(gated) == 0 {
		return
	}
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			result, err := next(ctx, method, request)
			if list, ok := result.(*sdk.ListToolsResult); ok && list != nil {
				list.Tools = slices.DeleteFunc(list.Tools, func(t *sdk.Tool) bool {
					entry := gated[t.Name]
					return entry != nil && !cat.enabled(entry)
				})
			}
			return result, err
		}
	})
}

func (cat *toolCatalog) searchTools(in searchToolsInput) searchToolsResult {
	all := cat.allDiscoverable()
	category := strings.ToLower(strings.TrimSpace(in.Category))
	query := strings.TrimSpace(in.Query)
	hasFilter := category != "" || query != "" || len(in.Names) > 0

	if !hasFilter {
		return directory(all)
	}

	nameSet := map[string]bool{}
	for _, rawName := range in.Names {
		trimmed := strings.TrimSpace(rawName)
		if trimmed == "" {
			continue
		}
		nameSet[trimmed] = true
		if !strings.HasPrefix(trimmed, "edzet_") {
			nameSet["edzet_"+trimmed] = true
		}
	}
	queryTokens := strings.Fields(strings.ToLower(query))

	type scored struct {
		tool  discoveredTool
		score int
	}
	// partial holds tools matching only some words, used when no tool
	// matches them all.
	var hits, partial []scored
	for _, item := range all {
		if category != "" && item.Category != category {
			continue
		}
		if len(nameSet) > 0 && !nameSet[item.Name] {
			continue
		}
		score := 0
		matched := true
		if len(queryTokens) > 0 {
			nameLower := item.nameLower
			if nameLower == "" {
				nameLower = strings.ToLower(item.Name)
			}
			catLower := item.catLower
			if catLower == "" {
				catLower = strings.ToLower(item.Category)
			}
			descLower := item.descLower
			if descLower == "" {
				descLower = strings.ToLower(item.Description)
			}
			for _, tok := range queryTokens {
				switch {
				case strings.Contains(nameLower, tok):
					score += 3
				case strings.Contains(catLower, tok):
					score += 2
				case strings.Contains(descLower, tok):
					score++
				default:
					matched = false
				}
			}
		}
		if matched {
			hits = append(hits, scored{tool: item, score: score})
		} else if score > 0 {
			partial = append(partial, scored{tool: item, score: score})
		}
	}
	if len(hits) == 0 {
		hits = partial
	}
	// An empty answer reads as "Edzet has no such tools", so a free-text
	// query that matches nothing gets the directory instead.
	if len(hits) == 0 && category == "" && len(nameSet) == 0 {
		return directory(all)
	}
	if len(queryTokens) > 0 {
		slices.SortStableFunc(hits, func(a, b scored) int {
			if a.score != b.score {
				return b.score - a.score
			}
			return strings.Compare(a.tool.Name, b.tool.Name)
		})
	}
	tools := make([]discoveredTool, 0, len(hits))
	for _, h := range hits {
		tools = append(tools, h.tool)
	}
	return fitSchemas(tools)
}

func registerSearchMode(server *sdk.Server, cat *toolCatalog) {
	registerCoreTools(server, cat)
	searchSchemaMap, searchResolved := inputSchemaFor[searchToolsInput](searchToolName)
	server.AddTool(&sdk.Tool{
		Name:        searchToolName,
		Description: cat.searchDescription(),
		InputSchema: searchSchemaMap,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		rawArgs := req.Params.Arguments
		if len(rawArgs) == 0 || string(rawArgs) == "null" {
			rawArgs = json.RawMessage(`{}`)
		}
		var generic any
		if err := json.Unmarshal(rawArgs, &generic); err != nil {
			return toolErrorResult("invalid arguments JSON: " + err.Error()), nil
		}
		if err := searchResolved.Validate(generic); err != nil {
			return toolErrorResult("invalid arguments for " + searchToolName + ": " + err.Error()), nil
		}
		var in searchToolsInput
		if err := json.Unmarshal(rawArgs, &in); err != nil {
			return toolErrorResult("invalid arguments for " + searchToolName + ": " + err.Error()), nil
		}
		result := cat.searchTools(in)
		encoded, err := json.Marshal(result)
		if err != nil {
			return toolErrorResult("failed to encode tool result"), nil
		}
		return &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: string(encoded)}},
			StructuredContent: result,
		}, nil
	})

	server.AddTool(&sdk.Tool{
		Name:        callToolName,
		Description: "Execute an Edzet tool that is not listed directly, discovered via edzet_search_tools. Pass the exact edzet_* tool name and its JSON arguments object.",
		InputSchema: callToolInputSchema,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: cat.readOnly && cat.browserDenied("edzet_browser_open")},
	}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		var in callToolInput
		dec := json.NewDecoder(strings.NewReader(string(req.Params.Arguments)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return toolErrorResult("invalid edzet_call_tool arguments: " + err.Error()), nil
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return toolErrorResult(domainError(&model.Error{Code: model.ErrValidation, Message: "tool name is required"}).Error()), nil
		}
		if name == searchToolName || name == callToolName {
			return toolErrorResult(domainError(&model.Error{Code: model.ErrValidation, Message: "cannot invoke search or dispatch meta-tools recursively"}).Error()), nil
		}
		if cat.run == nil && (name != "edzet_read_attachment" || cat.byName[name] == nil) {
			if res := runScopedExternalError(name); res != nil {
				return res, nil
			}
		}
		if cat.hidden(name) {
			return cat.hiddenTool(name), nil
		}
		// A dispatched tool gets a new request without the caller's
		// progressToken, so the progress of a plugin tool is tied to this one.
		ctx = forwardToolProgress(ctx, req)
		if entry, ok := cat.byName[name]; ok {
			return entry.invoke(ctx, req, in.Arguments)
		}
		// Check live dynamic & headless plugin tools in read-write mode.
		if !cat.readOnly && cat.plugins != nil && strings.HasPrefix(name, "edzet_plugin_") {
			for _, pt := range cat.plugins.AllTools() {
				if dynamicPluginToolName(pt.PluginID, pt.Name) == name {
					return invokeDynamicPluginToolFor(ctx, req, cat.plugins, cat.workspace, pt, in.Arguments), nil
				}
			}
		}
		if cat.readOnly && (cat.writeNames[name] || strings.HasPrefix(name, "edzet_plugin_")) {
			return toolErrorResult(domainError(&model.Error{Code: model.ErrValidation, Message: "tool " + name + " is not allowed in read-only mode"}).Error()), nil
		}
		return toolErrorResult(domainError(&model.Error{Code: model.ErrNotFound, Message: "unknown tool " + name}).Error()), nil
	})
}

// headlessEnv is what a headless plugin tool may reach over MCP: the open
// vault's read-only index and the plugin's own confined data.
func headlessEnv(manager *plugins.Manager, workspace *app.Workspace) plugins.HeadlessEnv {
	env := plugins.HeadlessEnv{Data: manager.Data()}
	if workspace != nil {
		env.Index = workspace
	}
	return env
}

// forwardToolProgress sends the heartbeats of a long plugin tool call to the
// MCP client as notifications/progress, when the client asked with a
// progressToken. Without one the heartbeats only keep the call alive.
func forwardToolProgress(ctx context.Context, req *sdk.CallToolRequest) context.Context {
	if req == nil || req.Session == nil || req.Params == nil {
		return ctx
	}
	token := req.Params.GetProgressToken()
	if token == nil {
		return ctx
	}
	var done, total float64
	return plugins.WithToolProgress(ctx, func(beat plugins.ToolProgress) {
		// MCP progress never goes back, and its total is unknown until the
		// tool names a fraction.
		if beat.Fraction >= 0 {
			done, total = max(done, beat.Fraction), 1
		}
		_ = req.Session.NotifyProgress(ctx, &sdk.ProgressNotificationParams{
			ProgressToken: token, Message: beat.Message, Progress: done, Total: total})
	})
}

// invokeDynamicPluginTool runs a plugin tool without progress notifications.
// The full catalog in server.go calls it; heartbeats still keep its calls alive.
func invokeDynamicPluginTool(ctx context.Context, manager *plugins.Manager, workspace *app.Workspace, pt plugins.Tool, rawArgs json.RawMessage) *sdk.CallToolResult {
	return invokeDynamicPluginToolFor(ctx, nil, manager, workspace, pt, rawArgs)
}

// invokeDynamicPluginToolFor also forwards the tool's progress to req's client.
func invokeDynamicPluginToolFor(ctx context.Context, req *sdk.CallToolRequest, manager *plugins.Manager, workspace *app.Workspace, pt plugins.Tool, rawArgs json.RawMessage) *sdk.CallToolResult {
	ctx = forwardToolProgress(ctx, req)
	argMap := map[string]any{}
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &argMap); err != nil {
			return toolErrorResult(domainError(&model.Error{Code: model.ErrValidation, Message: "plugin tool arguments must be a JSON object"}).Error())
		}
	}
	if err := plugins.ValidateToolInput(pt.InputSchema, argMap); err != nil {
		return toolErrorResult(domainError(&model.Error{Code: model.ErrValidation, Message: err.Error()}).Error())
	}
	var res any
	if rawJSON, handled, err := manager.ExecuteHeadlessTool(ctx, pt.PluginID, pt.Name, argMap, headlessEnv(manager, workspace)); handled {
		if err != nil {
			return toolErrorResult(domainError(err).Error())
		}
		if err := json.Unmarshal([]byte(rawJSON), &res); err != nil {
			res = rawJSON
		}
	} else {
		var err error
		res, err = manager.CallTool(ctx, pt.PluginID, pt.Name, argMap)
		if err != nil {
			return toolErrorResult(domainError(err).Error())
		}
	}
	out := pluginToolResult{PluginID: pt.PluginID, Name: pt.Name, Result: res}
	encoded, err := json.Marshal(out)
	if err != nil {
		return toolErrorResult("failed to encode plugin tool result")
	}
	return &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: string(encoded)}},
		StructuredContent: out,
	}
}
