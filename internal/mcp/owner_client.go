package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/version"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct {
	token     string
	transport *http.Transport
}

func (t bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.transport.RoundTrip(req)
}

func connectOwner(ctx context.Context, d app.OwnerDescriptor, mode CatalogMode) (*sdk.ClientSession, *http.Transport, error) {
	endpoint, err := url.Parse(d.URL)
	if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" ||
		endpoint.User != nil || endpoint.Path != "/mcp" || endpoint.Fragment != "" || endpoint.RawQuery != "" || !validToken(d.Token) {
		return nil, nil, errors.New("invalid Edzet MCP endpoint")
	}
	port, err := strconv.ParseUint(endpoint.Port(), 10, 16)
	if err != nil || port == 0 {
		return nil, nil, errors.New("invalid Edzet MCP port")
	}
	if mode == ModeFull {
		endpoint.RawQuery = "mode=full"
	}
	transport := &http.Transport{ResponseHeaderTimeout: ai.MCPToolTimeout + 10*time.Second}
	client := &http.Client{
		Transport:     bearerTransport{d.Token, transport},
		Timeout:       ai.MCPToolTimeout + 15*time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "edzet-stdio-proxy", Title: "Edzet stdio proxy", Version: version.Version}, nil).Connect(ctx,
		&sdk.StreamableClientTransport{Endpoint: endpoint.String(), HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		transport.CloseIdleConnections()
		return nil, nil, errors.New("could not connect to Edzet desktop MCP")
	}
	return session, transport, nil
}

type ownerConn struct {
	mu        sync.Mutex
	dir       string
	mode      CatalogMode
	owner     app.OwnerDescriptor
	session   *sdk.ClientSession
	transport *http.Transport
}

func (c *ownerConn) closeLocked() {
	if c.session != nil {
		_ = c.session.Close()
		c.session = nil
	}
	if c.transport != nil {
		c.transport.CloseIdleConnections()
		c.transport = nil
	}
}

func (c *ownerConn) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}

func (c *ownerConn) currentSession() *sdk.ClientSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

func (c *ownerConn) reconnect(ctx context.Context) (*sdk.ClientSession, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
	if c.dir == "" {
		return nil, false
	}
	nextOwner, err := app.ReadOwner(c.dir)
	if err != nil || nextOwner.URL == "" {
		return nil, false
	}
	session, transport, err := connectOwner(ctx, nextOwner, c.mode)
	if err != nil {
		return nil, false
	}
	c.owner = nextOwner
	c.session = session
	c.transport = transport
	return session, true
}

func isProxyReadOnly(name string) bool {
	if name == searchToolName {
		return true
	}
	return readTool(strings.TrimPrefix(name, "edzet_"))
}

func ownerUnavailableResult(message string) *sdk.CallToolResult {
	return toolErrorResult(domainError(&model.Error{
		Code:    model.ErrUnavailable,
		Message: message,
	}).Error())
}

func ownerProxy(ctx context.Context, dir string, d app.OwnerDescriptor, mode CatalogMode) (*sdk.Server, func(), error) {
	session, transport, err := connectOwner(ctx, d, mode)
	if err != nil {
		return nil, nil, err
	}
	conn := &ownerConn{
		dir:       dir,
		mode:      mode,
		owner:     d,
		session:   session,
		transport: transport,
	}
	proxy := sdk.NewServer(&sdk.Implementation{Name: "edzet", Title: "Edzet", Version: version.Version}, nil)
	cursor := ""
	for {
		catalog, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			conn.close()
			return nil, nil, errors.New("could not load Edzet desktop MCP tools")
		}
		for _, t := range catalog.Tools {
			toolName := t.Name
			proxy.AddTool(t, func(ctx context.Context, r *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				params := &sdk.CallToolParams{Name: r.Params.Name, Arguments: r.Params.Arguments}
				if s := conn.currentSession(); s != nil {
					result, err := s.CallTool(ctx, params)
					if err == nil {
						return result, nil
					}
					if ctx.Err() != nil {
						return nil, err
					}
				}
				reconnected, ok := conn.reconnect(ctx)
				if !ok {
					return ownerUnavailableResult("Edzet desktop exited and closed this MCP connection. Restart the Edzet MCP server in your client to continue headlessly, or reopen Edzet desktop and retry."), nil
				}
				if isProxyReadOnly(toolName) {
					result, err := reconnected.CallTool(ctx, params)
					if err != nil {
						return ownerUnavailableResult("Edzet desktop MCP request failed after reconnecting; retry the call."), nil
					}
					return result, nil
				}
				return ownerUnavailableResult("Edzet desktop restarted and MCP reconnected to the new desktop owner; confirm the active folder with edzet_get_mcp_context and retry the call"), nil
			})
		}
		cursor = catalog.NextCursor
		if cursor == "" {
			break
		}
	}
	return proxy, conn.close, nil
}
