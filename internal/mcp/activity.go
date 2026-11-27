package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"fusedocs/internal/ai"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func observeTools(server *sdk.Server, emit func(ai.Event), redact func(string) string) {
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			call, ok := request.(*sdk.CallToolRequest)
			if !ok || method != "tools/call" || !strings.HasPrefix(call.Params.Name, "fusedocs_") {
				return next(ctx, method, request)
			}
			event := ai.Event{Kind: "mcp", CallID: uuid.NewString(), ToolName: redact(call.Params.Name), Status: "Running",
				Arguments: ai.RedactArguments(json.RawMessage(call.Params.Arguments), redact)}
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
