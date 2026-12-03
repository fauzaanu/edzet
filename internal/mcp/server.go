package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"fusedocs/internal/app"
	"fusedocs/internal/model"
	"fusedocs/internal/plugins"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func NewServer(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager) *sdk.Server {
	return newServer(workspace, exports, manager, false)
}

func newServer(workspace *app.Workspace, exports *app.Exports, manager *plugins.Manager, readOnly bool) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "fusedocs", Title: "FuseDocs", Version: "1.0.0"}, nil)
	registerTools(server, workspace, exports, manager, readOnly)
	return server
}

func readTool(name string) bool {
	return strings.HasPrefix(name, "get_") || strings.HasPrefix(name, "list_") || strings.HasPrefix(name, "read_") || strings.HasPrefix(name, "search_")
}

func domainError(err error) error {
	var domain *model.Error
	if errors.As(err, &domain) {
		data, _ := json.Marshal(domain)
		return errors.New(string(data))
	}
	return errors.New("workspace operation failed")
}

func tool[In, Out any](s *sdk.Server, readOnly bool, name, description string, fn func(context.Context, *sdk.CallToolRequest, In) (Out, error)) {
	if readOnly && !readTool(name) {
		return
	}
	sdk.AddTool(s, &sdk.Tool{Name: "fusedocs_" + name, Description: description, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: readTool(name)}},
		func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
			out, err := fn(ctx, req, in)
			if err != nil {
				return nil, out, domainError(err)
			}
			return nil, out, nil
		})
}
