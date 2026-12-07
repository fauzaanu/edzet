package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"edzet/internal/app"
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

func ownerProxy(ctx context.Context, d app.OwnerDescriptor, mode CatalogMode) (*sdk.Server, func(), error) {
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
	transport := &http.Transport{ResponseHeaderTimeout: 30 * time.Second}
	client := &http.Client{Transport: bearerTransport{d.Token, transport}, Timeout: 35 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "edzet-stdio-proxy", Title: "Edzet stdio proxy", Version: version.Version}, nil).Connect(ctx,
		&sdk.StreamableClientTransport{Endpoint: endpoint.String(), HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		transport.CloseIdleConnections()
		return nil, nil, errors.New("could not connect to Edzet desktop MCP")
	}
	closeProxy := func() { _ = session.Close(); transport.CloseIdleConnections() }
	proxy := sdk.NewServer(&sdk.Implementation{Name: "edzet", Title: "Edzet", Version: version.Version}, nil)
	cursor := ""
	for {
		catalog, err := session.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			closeProxy()
			return nil, nil, errors.New("could not load Edzet desktop MCP tools")
		}
		for _, t := range catalog.Tools {
			proxy.AddTool(t, func(ctx context.Context, r *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: r.Params.Name, Arguments: r.Params.Arguments})
				if err != nil {
					return nil, errors.New("Edzet desktop MCP request failed")
				}
				return result, nil
			})
		}
		cursor = catalog.NextCursor
		if cursor == "" {
			break
		}
	}
	return proxy, closeProxy, nil
}
