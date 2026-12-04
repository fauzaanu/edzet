package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"fusedocs/internal/ai"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func resolveActivityCall(name string, rawArgs json.RawMessage) (string, json.RawMessage) {
	if name != callToolName {
		return name, rawArgs
	}
	var inner callToolInput
	if err := json.Unmarshal(rawArgs, &inner); err != nil {
		return name, rawArgs
	}
	innerName := strings.TrimSpace(inner.Name)
	if !strings.HasPrefix(innerName, "fusedocs_") {
		return name, rawArgs
	}
	args := inner.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	return innerName, args
}

func observeTools(server *sdk.Server, emit func(ai.Event), redact func(string) string) {
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			call, ok := request.(*sdk.CallToolRequest)
			if !ok || method != "tools/call" || !strings.HasPrefix(call.Params.Name, "fusedocs_") {
				return next(ctx, method, request)
			}
			toolName, rawArgs := resolveActivityCall(call.Params.Name, json.RawMessage(call.Params.Arguments))
			event := ai.Event{Kind: "mcp", CallID: uuid.NewString(), ToolName: redact(toolName), Status: "Running",
				Arguments: ai.RedactArguments(rawArgs, redact)}
			emit(event)
			result, err := next(ctx, method, request)
			event.Status = "Done"
			typed, _ := result.(*sdk.CallToolResult)
			if err != nil || typed == nil || typed.IsError {
				event.Status = "Failed"
			}
			emit(event)
			return result, err
		}
	})
}
