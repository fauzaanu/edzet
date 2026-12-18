package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/model"
)

// Plugins run in the desktop webview, so a tool that a plugin registers with
// api.ai.registerTool is executed there. The webview syncs its catalog to the
// Manager, MCP lists and calls tools through the Manager, and each call is
// sent to the webview as an event and answered through ResolveToolCall.

const (
	// ToolCall is the desktop event that asks the webview to run a plugin tool.
	ToolCall = "plugins:tool_call"
	// toolCallTimeout is how long a call may stay silent. Each progress
	// heartbeat of the tool starts the wait again.
	toolCallTimeout    = 15 * time.Second
	maxTools           = 1024
	maxSchemaBytes     = 16 << 10
	maxResultBytes     = 512 << 10
	maxProgressMessage = 500
	// A caller that reads heartbeats slower than the tool sends them loses
	// the extra ones; the call still counts as alive.
	progressBacklog = 16
)

// toolCallMaxDuration ends a call that keeps sending heartbeats forever.
var toolCallMaxDuration = 5 * time.Minute

// ToolProgress is one heartbeat of a running plugin tool. Fraction is 0 to 1,
// or -1 when the tool did not say how far it is.
type ToolProgress struct {
	PluginID string  `json:"pluginId"`
	Name     string  `json:"name"`
	Message  string  `json:"message"`
	Fraction float64 `json:"fraction"`
}

type toolProgressKey struct{}

// WithToolProgress makes CallTool hand every heartbeat of the call to sink,
// for example to forward it as an MCP progress notification. sink runs on the
// calling goroutine of CallTool.
func WithToolProgress(ctx context.Context, sink func(ToolProgress)) context.Context {
	if sink == nil {
		return ctx
	}
	return context.WithValue(ctx, toolProgressKey{}, sink)
}

// heartbeats holds the progress channel of each webview call in flight, by its
// random call id.
var heartbeats sync.Map

var toolNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

// Tool is one tool an enabled plugin exposes to AI chat.
type Tool struct {
	PluginID    string `json:"pluginId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// InputSchema is the JSON Schema of the tool's arguments object.
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolCallEvent asks the webview to run a tool and answer with CallID.
type ToolCallEvent struct {
	CallID    string         `json:"callId"`
	PluginID  string         `json:"pluginId"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type toolOutcome struct {
	result any
	err    string
}

// SetToolDispatcher connects the Manager to the webview. Without a
// dispatcher, as in the stdio server, plugin tools are unavailable.
func (m *Manager) SetToolDispatcher(dispatch func(ToolCallEvent)) {
	m.toolMu.Lock()
	defer m.toolMu.Unlock()
	m.dispatchTool = dispatch
}

// SyncTools replaces the catalog with the tools the webview has registered.
// A tool that breaks the rules, and any tool past maxTools, is rejected and
// named in the error; every other tool still registers, so one bad tool never
// empties the MCP catalog.
func (m *Manager) SyncTools(tools []Tool) error {
	var rejected []string
	reject := func(name, why string) { rejected = append(rejected, name+": "+why) }
	catalog := make([]Tool, 0, min(len(tools), maxTools))
	seen := make(map[string]struct{}, min(len(tools), maxTools))
	for _, tool := range tools {
		label := tool.PluginID + "/" + tool.Name
		tool.Description = strings.TrimSpace(tool.Description)
		switch {
		case !ValidID(tool.PluginID) || !toolNamePattern.MatchString(tool.Name):
			reject(label, "needs a plugin id and a snake_case name")
			continue
		case tool.Description == "" || !plainText(tool.Description, 500):
			reject(label, "needs a description of up to 500 characters")
			continue
		}
		if tool.InputSchema == nil {
			tool.InputSchema = map[string]any{"type": "object"}
		}
		if schema, err := json.Marshal(tool.InputSchema); err != nil || len(schema) > maxSchemaBytes {
			reject(label, "input schema exceeds 16 KiB")
			continue
		}
		key := tool.PluginID + "\x00" + tool.Name
		if _, dup := seen[key]; dup {
			reject(label, "registered twice")
			continue
		}
		if len(catalog) >= maxTools {
			reject(label, fmt.Sprintf("over the limit of %d tools", maxTools))
			continue
		}
		seen[key] = struct{}{}
		catalog = append(catalog, tool)
	}
	slices.SortStableFunc(catalog, func(a, b Tool) int {
		return strings.Compare(a.PluginID+"\x00"+a.Name, b.PluginID+"\x00"+b.Name)
	})
	m.toolMu.Lock()
	m.tools = catalog
	m.toolMu.Unlock()
	m.toolsRev.Add(1)
	if len(rejected) == 0 {
		return nil
	}
	shown := rejected
	if len(shown) > 10 {
		shown = shown[:10]
	}
	more := ""
	if len(rejected) > len(shown) {
		more = fmt.Sprintf(" (and %d more)", len(rejected)-len(shown))
	}
	return invalid("plugin tools rejected, the other %d registered: %s%s", len(catalog), strings.Join(shown, "; "), more)
}

// Tools returns the tools of plugins that are enabled right now.
func (m *Manager) Tools() []Tool {
	m.toolMu.Lock()
	catalog := slices.Clone(m.tools)
	m.toolMu.Unlock()
	result := []Tool{}
	if len(catalog) == 0 {
		return result
	}
	enabled := m.enabledIDs()
	for _, tool := range catalog {
		if enabled[tool.PluginID] {
			result = append(result, tool)
		}
	}
	return result
}

// hasTool reports whether an enabled plugin exposes the tool right now.
func (m *Manager) hasTool(pluginID, name string) bool {
	_, ok := m.findTool(pluginID, name)
	return ok
}

// findTool returns the registered webview tool if its plugin is enabled right now.
func (m *Manager) findTool(pluginID, name string) (Tool, bool) {
	m.toolMu.Lock()
	idx := slices.IndexFunc(m.tools, func(tool Tool) bool { return tool.PluginID == pluginID && tool.Name == name })
	var found Tool
	if idx >= 0 {
		found = m.tools[idx]
	}
	m.toolMu.Unlock()
	if idx < 0 {
		return Tool{}, false
	}
	if _, enabled := m.enabled(pluginID); !enabled {
		return Tool{}, false
	}
	return found, true
}

// CallTool runs a plugin tool in the webview (or via its declared headless
// handler) after validating arguments against the tool's inputSchema.
func (m *Manager) CallTool(ctx context.Context, pluginID, name string, arguments map[string]any) (any, error) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	tool, ok := m.findTool(pluginID, name)
	if !ok {
		// Fall back to headless tools declared in an enabled plugin's manifest.
		if res, handled, err := m.ExecuteHeadlessTool(ctx, pluginID, name, arguments, HeadlessEnv{}); handled {
			if err != nil {
				return nil, err
			}
			var parsed any
			if json.Unmarshal([]byte(res), &parsed) == nil {
				return parsed, nil
			}
			return res, nil
		}
		return nil, failure(model.ErrNotFound, "no enabled plugin exposes this tool; call edzet_list_plugin_tools for the current tools")
	}
	if err := ValidateToolInput(tool.InputSchema, arguments); err != nil {
		return nil, err
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return nil, failure(model.ErrUnavailable, "plugin tool could not be started")
	}
	call := ToolCallEvent{CallID: hex.EncodeToString(token), PluginID: pluginID, Name: name, Arguments: arguments}
	answer := make(chan toolOutcome, 1)

	m.toolMu.Lock()
	dispatch, timeout := m.dispatchTool, m.toolTimeout
	if dispatch != nil {
		m.pendingCalls[call.CallID] = answer
	}
	m.toolMu.Unlock()
	if dispatch == nil {
		// If the desktop app is not open, check if a headless handler exists for this tool.
		if res, handled, err := m.ExecuteHeadlessTool(ctx, pluginID, name, arguments, HeadlessEnv{}); handled {
			if err != nil {
				return nil, err
			}
			var parsed any
			if json.Unmarshal([]byte(res), &parsed) == nil {
				return parsed, nil
			}
			return res, nil
		}
		return nil, failure(model.ErrUnavailable, "plugin tool requires the Edzet desktop app to be running; open Edzet desktop or use a headless-capable tool")
	}
	defer func() {
		m.toolMu.Lock()
		delete(m.pendingCalls, call.CallID)
		m.toolMu.Unlock()
	}()
	beats := make(chan ToolProgress, progressBacklog)
	heartbeats.Store(call.CallID, beats)
	defer heartbeats.Delete(call.CallID)
	dispatch(call)

	sink, _ := ctx.Value(toolProgressKey{}).(func(ToolProgress))
	// A tool must not leak the plugin's stored secrets to an AI or an MCP client.
	redactor := m.Secrets().Redactor(pluginID)
	idle := time.NewTimer(timeout)
	defer idle.Stop()
	deadline := time.NewTimer(toolCallMaxDuration)
	defer deadline.Stop()
	for {
		select {
		case outcome := <-answer:
			if outcome.err != "" {
				return nil, failure(model.ErrUnavailable, "plugin tool "+name+" failed: "+redactor.Redact(outcome.err))
			}
			return redactor.RedactValue(outcome.result), nil
		case beat := <-beats:
			idle.Reset(timeout)
			if sink != nil {
				beat.PluginID, beat.Name, beat.Message = pluginID, name, redactor.Redact(beat.Message)
				sink(beat)
			}
		case <-idle.C:
			return nil, failure(model.ErrUnavailable, "plugin tool "+name+" did not answer in time")
		case <-deadline.C:
			return nil, failure(model.ErrUnavailable, "plugin tool "+name+" ran longer than "+toolCallMaxDuration.String())
		case <-ctx.Done():
			return nil, failure(model.ErrUnavailable, "plugin tool "+name+" was cancelled")
		}
	}
}

// ReportToolProgress is the heartbeat of a running webview tool call: it
// starts the call's inactivity wait again and reaches the caller's progress
// sink. fraction is 0 to 1; anything else means the tool did not say.
func (m *Manager) ReportToolProgress(callID, message string, fraction float64) error {
	m.toolMu.Lock()
	_, waiting := m.pendingCalls[callID]
	m.toolMu.Unlock()
	beats, found := heartbeats.Load(callID)
	if !waiting || !found {
		return failure(model.ErrNotFound, "plugin tool call is no longer waiting for an answer")
	}
	message = strings.ToValidUTF8(strings.TrimSpace(message), "")
	if runes := []rune(message); len(runes) > maxProgressMessage {
		message = string(runes[:maxProgressMessage])
	}
	if math.IsNaN(fraction) || fraction < 0 || fraction > 1 {
		fraction = -1
	}
	select {
	case beats.(chan ToolProgress) <- ToolProgress{Message: message, Fraction: fraction}:
	default:
	}
	return nil
}

// ResolveToolCall delivers the webview's answer to a waiting CallTool.
// resultJSON is the tool's JSON result and failure its error message, if any.
func (m *Manager) ResolveToolCall(callID, resultJSON, failed string) error {
	outcome := toolOutcome{err: strings.TrimSpace(failed)}
	if len(outcome.err) > 2000 {
		outcome.err = outcome.err[:2000]
	}
	switch {
	case outcome.err != "":
	case len(resultJSON) > maxResultBytes:
		outcome.err = "the result exceeds 512 KiB"
	case strings.TrimSpace(resultJSON) == "":
	default:
		if err := json.Unmarshal([]byte(resultJSON), &outcome.result); err != nil {
			outcome.err = "the result is not valid JSON"
		}
	}
	m.toolMu.Lock()
	answer, waiting := m.pendingCalls[callID]
	delete(m.pendingCalls, callID)
	m.toolMu.Unlock()
	if !waiting {
		return failure(model.ErrNotFound, "plugin tool call is no longer waiting for an answer")
	}
	answer <- outcome
	return nil
}
