package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"edzet/internal/version"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// openRouterMaxRounds bounds the model requests of one run. It is a step
	// limit against a model that never stops calling tools, not a deadline.
	openRouterMaxRounds = 128
	// openRouterToolResultLimit bounds one tool result sent back to the model.
	openRouterToolResultLimit = 256 << 10
	// openRouterToolArgsLimit matches the loopback MCP request body limit.
	openRouterToolArgsLimit = 4 << 20
)

// errOpenRouterNoTools explains a model that cannot call tools.
const errOpenRouterNoTools = "The selected OpenRouter model does not support tool calling, so it cannot read or edit your workspace. Choose a model that supports tools."

type openRouterTool struct {
	Type     string             `json:"type"`
	Function openRouterFunction `json:"function"`
}

type openRouterFunction struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters"`
}

type openRouterToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openRouterToolDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openRouterBearer struct {
	token     string
	transport *http.Transport
}

func (t openRouterBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.transport.RoundTrip(req)
}

// edzetTools is one OpenRouter run's client of Edzet's run-scoped loopback
// MCP server. The server applies the run's grant, read-only rule, validation
// and activity events, exactly as it does for the coding CLIs.
type edzetTools struct {
	session   *sdk.ClientSession
	transport *http.Transport
	tools     []openRouterTool
	names     map[string]bool
}

func connectEdzetTools(ctx context.Context, access Access) (*edzetTools, error) {
	endpoint, err := url.Parse(access.URL)
	if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.User != nil ||
		endpoint.Path != "/mcp" || endpoint.RawQuery != "" || endpoint.Fragment != "" || access.Token == "" {
		return nil, errors.New("invalid Edzet MCP endpoint")
	}
	if port, err := strconv.ParseUint(endpoint.Port(), 10, 16); err != nil || port == 0 {
		return nil, errors.New("invalid Edzet MCP endpoint")
	}
	transport := &http.Transport{ResponseHeaderTimeout: 30 * time.Second}
	client := &http.Client{Transport: openRouterBearer{access.Token, transport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "edzet-openrouter", Title: "Edzet OpenRouter", Version: version.Version}, nil).Connect(ctx,
		&sdk.StreamableClientTransport{Endpoint: endpoint.String(), HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		transport.CloseIdleConnections()
		return nil, errors.New("could not connect to Edzet's local tools")
	}
	t := &edzetTools{session: session, transport: transport, names: make(map[string]bool)}
	cursor := ""
	for {
		list, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			t.close()
			return nil, errors.New("could not load Edzet's local tools")
		}
		for _, tool := range list.Tools {
			if !strings.HasPrefix(tool.Name, "edzet_") || t.names[tool.Name] {
				continue
			}
			schema := tool.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			t.names[tool.Name] = true
			t.tools = append(t.tools, openRouterTool{Type: "function", Function: openRouterFunction{
				Name: tool.Name, Description: bounded(tool.Description, 4096), Parameters: schema,
			}})
		}
		if cursor = list.NextCursor; cursor == "" {
			break
		}
	}
	return t, nil
}

func (t *edzetTools) close() {
	_ = t.session.Close()
	t.transport.CloseIdleConnections()
}

// call runs one tool call and returns the text sent back to the model. Tool
// failures go back to the model so it can correct itself; the server reports
// each call's activity. Calls that never reach the server are reported here.
func (t *edzetTools) call(ctx context.Context, call openRouterToolCall, redact func(string) string, emit func(Event)) string {
	name := call.Function.Name
	rejected := func(text string) string {
		// A name outside Edzet's catalog is a native tool the model tried to
		// use, so it shows as tool activity rather than an Edzet MCP call.
		kind := "mcp"
		if !strings.HasPrefix(name, "edzet_") {
			kind = toolEventKind
		}
		emit(Event{Kind: kind, CallID: uuid.NewString(), ToolName: bounded(redact(name), 128), Status: "Failed", Arguments: "{}"})
		return text
	}
	if !t.names[name] {
		return rejected("Error: unknown tool " + strconv.Quote(bounded(name, 128)) + ". Use edzet_search_tools to find tools and edzet_call_tool to run them.")
	}
	args := strings.TrimSpace(call.Function.Arguments)
	if args == "" {
		args = "{}"
	}
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &object) != nil {
		return rejected("Error: tool arguments must be one JSON object.")
	}
	result, err := t.session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		if ctx.Err() != nil {
			return "Error: the run was stopped."
		}
		return "Error: the Edzet tool call failed: " + bounded(strings.Join(strings.Fields(redact(err.Error())), " "), providerErrorLimit)
	}
	var b strings.Builder
	if result.IsError {
		b.WriteString("Error: ")
	}
	for _, content := range result.Content {
		switch c := content.(type) {
		case *sdk.TextContent:
			if b.Len() > 0 && !result.IsError {
				b.WriteString("\n")
			}
			b.WriteString(c.Text)
		case *sdk.ImageContent:
			b.WriteString("\n[Image content omitted: " + c.MIMEType + "]")
		default:
			b.WriteString("\n[Non-text content omitted]")
		}
	}
	if strings.TrimSpace(b.String()) == "" && result.StructuredContent != nil {
		if data, err := json.Marshal(result.StructuredContent); err == nil {
			b.Write(data)
		}
	}
	text := b.String()
	if len(text) > openRouterToolResultLimit {
		text = bounded(text, openRouterToolResultLimit) + "\n[Tool result truncated.]"
	}
	if strings.TrimSpace(text) == "" {
		text = "Done."
	}
	return text
}

// toolCallBuffer joins streamed tool call deltas by index.
type toolCallBuffer struct {
	calls []openRouterToolCall
	index map[int]int
	size  int
}

func (b *toolCallBuffer) add(delta openRouterToolDelta) bool {
	if b.index == nil {
		b.index = make(map[int]int)
	}
	i, ok := b.index[delta.Index]
	if !ok {
		i = len(b.calls)
		b.index[delta.Index] = i
		b.calls = append(b.calls, openRouterToolCall{Type: "function"})
	}
	call := &b.calls[i]
	if delta.ID != "" {
		call.ID = delta.ID
	}
	if delta.Type != "" {
		call.Type = delta.Type
	}
	call.Function.Name += delta.Function.Name
	call.Function.Arguments += delta.Function.Arguments
	b.size += len(delta.Function.Name) + len(delta.Function.Arguments)
	return b.size <= openRouterToolArgsLimit
}

func (b *toolCallBuffer) result() []openRouterToolCall {
	for i := range b.calls {
		if b.calls[i].ID == "" {
			b.calls[i].ID = "call_" + strconv.Itoa(i) + "_" + uuid.NewString()[:8]
		}
	}
	return b.calls
}

// reasoningBuffer keeps the reasoning_details of one assistant turn so they
// can be sent back with its tool calls, as reasoning models require.
// Streamed text fragments of one detail are joined.
type reasoningBuffer struct {
	details []map[string]any
}

func (b *reasoningBuffer) add(raw []json.RawMessage) {
	for _, item := range raw {
		var detail map[string]any
		if json.Unmarshal(item, &detail) != nil {
			continue
		}
		if n := len(b.details); n > 0 {
			last := b.details[n-1]
			if last["type"] == detail["type"] && last["index"] == detail["index"] && last["id"] == detail["id"] {
				merged := false
				for _, field := range []string{"text", "summary"} {
					if more, ok := detail[field].(string); ok {
						prev, _ := last[field].(string)
						last[field] = prev + more
						merged = true
					}
				}
				if merged {
					for key, value := range detail {
						if key != "text" && key != "summary" && value != nil {
							last[key] = value
						}
					}
					continue
				}
			}
		}
		b.details = append(b.details, detail)
	}
}

// openRouterToolRejection reports whether a failed request was refused
// because the model or its providers cannot take tools.
func openRouterToolRejection(status int, message string) bool {
	if status != http.StatusNotFound && status != http.StatusBadRequest {
		return false
	}
	lower := strings.ToLower(message)
	return strings.Contains(lower, "tool")
}
