package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/browser"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var embeddedBrowserURLRe = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"'` + "`" + `<>]+`)

func redactBrowserArgumentString(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return s
	}
	if !strings.ContainsAny(trimmed, " \t\r\n") && strings.Contains(trimmed, "://") {
		return browser.RedactSecrets(browser.RedactURL(trimmed))
	}
	out := embeddedBrowserURLRe.ReplaceAllStringFunc(s, browser.RedactURL)
	return browser.RedactSecrets(out)
}

func resolveActivityCall(name string, rawArgs json.RawMessage) (string, json.RawMessage) {
	if name != callToolName {
		return name, rawArgs
	}
	var inner callToolInput
	if err := json.Unmarshal(rawArgs, &inner); err != nil {
		return name, rawArgs
	}
	innerName := strings.TrimSpace(inner.Name)
	if !strings.HasPrefix(innerName, "edzet_") {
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
			if !ok || method != "tools/call" || !strings.HasPrefix(call.Params.Name, "edzet_") {
				return next(ctx, method, request)
			}
			toolName, rawArgs := resolveActivityCall(call.Params.Name, json.RawMessage(call.Params.Arguments))
			argRedact := redact
			if strings.HasPrefix(toolName, "edzet_browser_") {
				argRedact = func(s string) string {
					return redact(redactBrowserArgumentString(s))
				}
			}
			event := ai.Event{Kind: "mcp", CallID: uuid.NewString(), ToolName: redact(toolName), Status: "Running",
				Arguments: ai.RedactArguments(rawArgs, argRedact)}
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
