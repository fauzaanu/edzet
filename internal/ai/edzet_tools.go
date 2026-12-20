package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"edzet/internal/vault"
	"edzet/internal/version"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// MCPToolTimeout allows a Design image edit to finish several sequential
	// generations. The loopback server applies shorter limits to other tools.
	MCPToolTimeout = 10 * time.Minute
	// edzetToolResultLimit bounds the text of one tool result sent back to the model.
	edzetToolResultLimit = 256 << 10
	// edzetToolArgsLimit matches the loopback MCP request body limit.
	edzetToolArgsLimit = 4 << 20
)

// edzetTool describes one tool of the run's grant.
type edzetTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema any    `json:"inputSchema"`
}

type edzetBearer struct {
	token     string
	transport *http.Transport
}

func (t edzetBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.transport.RoundTrip(req)
}

// edzetTools is one run's client of Edzet's run-scoped loopback MCP server,
// for providers whose tool loop Edzet serves itself. The server applies the
// run's grant, read-only rule, validation and activity events, exactly as it
// does for the coding CLIs.
type edzetTools struct {
	session   *sdk.ClientSession
	transport *http.Transport
	tools     []edzetTool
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
	transport := &http.Transport{ResponseHeaderTimeout: MCPToolTimeout + 10*time.Second}
	client := &http.Client{Transport: edzetBearer{access.Token, transport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "edzet-provider", Title: "Edzet AI provider", Version: version.Version}, nil).Connect(ctx,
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
			t.tools = append(t.tools, edzetTool{Name: tool.Name, Description: bounded(tool.Description, 4096), InputSchema: schema})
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

// call runs one tool call and returns whether it succeeded and the text and images sent
// back to the model. Tool failures go back to the model so it can correct
// itself; the server reports each call's activity. Calls that never reach the
// server are reported here.
func (t *edzetTools) call(ctx context.Context, name, arguments string, redact func(string) string, emit func(Event)) (bool, string, []string) {
	rejected := func(text string) (bool, string, []string) {
		// A name outside Edzet's catalog is a native tool the model tried to
		// use, so it shows as tool activity rather than an Edzet MCP call.
		kind := "mcp"
		if !strings.HasPrefix(name, "edzet_") {
			kind = toolEventKind
		}
		emit(Event{Kind: kind, CallID: uuid.NewString(), ToolName: bounded(redact(name), 128), Status: "Failed", Arguments: "{}"})
		return false, text, nil
	}
	if !t.names[name] {
		return rejected("Error: unknown tool " + strconv.Quote(bounded(name, 128)) + ". Use edzet_search_tools to find tools and edzet_call_tool to run them.")
	}
	args := strings.TrimSpace(arguments)
	if args == "" {
		args = "{}"
	}
	if len(args) > edzetToolArgsLimit {
		return rejected("Error: tool arguments exceed 4 MiB.")
	}
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &object) != nil {
		return rejected("Error: tool arguments must be one JSON object.")
	}
	result, err := t.session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		if ctx.Err() != nil {
			return false, "Error: the run was stopped.", nil
		}
		return false, "Error: the Edzet tool call failed: " + bounded(strings.Join(strings.Fields(redact(err.Error())), " "), providerErrorLimit), nil
	}
	return providerToolContent(result)
}

// Keep images separate from tool text. Some tools also include a base64 copy
// in StructuredContent for other clients, so never fall back to it for images.
func providerToolContent(result *sdk.CallToolResult) (bool, string, []string) {
	var b strings.Builder
	var images []string
	budget := vault.MaxMediaBytes // same decoded size limit as provider image attachments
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
			if result.IsError || (c.MIMEType != "image/png" && c.MIMEType != "image/jpeg") || len(c.Data) > budget || http.DetectContentType(c.Data) != c.MIMEType {
				b.WriteString("\n[Image content omitted: " + c.MIMEType + "]")
				continue
			}
			budget -= len(c.Data)
			images = append(images, "data:"+c.MIMEType+";base64,"+base64.StdEncoding.EncodeToString(c.Data))
		default:
			b.WriteString("\n[Non-text content omitted]")
		}
	}
	if len(images) == 0 && strings.TrimSpace(b.String()) == "" && result.StructuredContent != nil {
		if data, err := json.Marshal(result.StructuredContent); err == nil {
			b.Write(data)
		}
	}
	text := b.String()
	if len(text) > edzetToolResultLimit {
		text = bounded(text, edzetToolResultLimit) + "\n[Tool result truncated.]"
	}
	if strings.TrimSpace(text) == "" {
		text = "Done."
	}
	return !result.IsError, text, images
}
