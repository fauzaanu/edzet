package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/browser"
	"edzet/internal/model"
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

type resolvedActivityKey struct{}

type resolvedActivity struct {
	name string
	args json.RawMessage
}

func getOrResolveActivityCall(ctx context.Context, name string, rawArgs json.RawMessage) (string, json.RawMessage, context.Context) {
	if cached, ok := ctx.Value(resolvedActivityKey{}).(resolvedActivity); ok {
		return cached.name, cached.args, ctx
	}
	toolName, args := resolveActivityCall(name, rawArgs)
	return toolName, args, context.WithValue(ctx, resolvedActivityKey{}, resolvedActivity{name: toolName, args: args})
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

type delegationIDKey struct{}

func observeTools(server *sdk.Server, emit func(ai.Event), redact func(string) string, cat *toolCatalog, follow func(ai.Event)) {
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			call, ok := request.(*sdk.CallToolRequest)
			if !ok || method != "tools/call" || !strings.HasPrefix(call.Params.Name, "edzet_") {
				return next(ctx, method, request)
			}
			toolName, rawArgs, ctx := getOrResolveActivityCall(ctx, call.Params.Name, json.RawMessage(call.Params.Arguments))
			argRedact := redact
			if strings.HasPrefix(toolName, "edzet_browser_") {
				argRedact = func(s string) string {
					return redact(redactBrowserArgumentString(s))
				}
			}
			event := ai.Event{Kind: "mcp", CallID: uuid.NewString(), ToolName: redact(toolName), Status: "Running"}
			// Reserve the task UUID before publishing Running. Only a newly
			// created child consumes it. Retries and refusals keep distinct
			// call IDs without moving the original card, even in wait mode.
			if toolName == delegateToolName {
				ctx = context.WithValue(ctx, delegationIDKey{}, event.CallID)
				event.CallID = "delegate-" + event.CallID
			}
			coordinates, coordinatesOnly := chartActivity(ctx, cat, toolName, rawArgs, redact)
			if designCall(toolName) {
				coordinatesOnly = true
				coordinates = followCoordinates(toolName, rawArgs, redact)
				var target struct {
					DocumentID, ProjectID string
					Background            bool
				}
				if err := json.Unmarshal(rawArgs, &target); err != nil || target.Background || cat.workspace == nil || cat.byName[toolName] == nil || !cat.available(cat.byName[toolName]) {
					coordinates = "{}"
				} else {
					if target.DocumentID != "" {
						d, err := cat.workspace.GetDocument(ctx, target.DocumentID)
						if err != nil || d.Kind != model.DocumentDesign {
							coordinates = "{}"
						}
						target.ProjectID = d.ProjectID
					}
					if target.ProjectID == "" && cat.run != nil && target.DocumentID == "" {
						target.ProjectID = cat.run.ProjectID
					}
					project, err := targetProject(ctx, cat.workspace, target.ProjectID)
					if err != nil || cat.run != nil && cat.run.ProjectID != "" && project != cat.run.ProjectID {
						coordinates = "{}"
					} else if toolName == "edzet_create_design" && coordinates == "{}" {
						coordinates = `{"creating":true}`
					}
				}
			}
			if emit != nil {
				if coordinatesOnly {
					event.Arguments = coordinates
				} else {
					event.Arguments = ai.RedactArguments(rawArgs, argRedact)
				}
				emit(event)
			}
			suppressFollow := strings.HasPrefix(toolName, "edzet_recorder_") && cat.recorder != nil && cat.recorder.IsRecording()
			live := ai.Event{Kind: "mcp", ToolName: event.ToolName, CallID: event.CallID, Status: event.Status}
			if follow != nil && !suppressFollow && (!coordinatesOnly || coordinates != "{}") {
				if cat.run != nil {
					live.RunID = cat.run.RunID
					live.Scope.ProjectID = cat.run.ProjectID
				} else if strings.HasPrefix(toolName, "edzet_browser_") && cat.workspace != nil {
					// The desktop owner transport has no chat grant. Use the
					// current vault for its native foreground-page signal.
					if folder, err := cat.workspace.GetOpenFolder(ctx); err == nil {
						live.Scope.ProjectID = folder.Workspace.ID
						ctx = browser.WithAgentProject(ctx, live.Scope.ProjectID)
					}
				}
				if coordinatesOnly {
					live.Arguments = coordinates
				} else if entry := cat.byName[toolName]; entry != nil && cat.available(entry) {
					live.Arguments = followCoordinates(toolName, rawArgs, redact)
				} else if entry == nil && toolName != searchToolName {
					live.ToolName = "edzet_call_plugin_tool"
				}
				follow(live)
			}
			result, err := next(ctx, method, request)
			event.Status = "Done"
			typed, _ := result.(*sdk.CallToolResult)
			if err != nil || typed == nil || typed.IsError {
				event.Status = "Failed"
			}
			if emit != nil {
				emit(event)
			}
			if follow != nil && !suppressFollow && (!coordinatesOnly || coordinates != "{}") {
				live.Status = event.Status
				live.Arguments = ""
				if event.Status == "Done" {
					live.Scope.DocumentID = redact(followResult(toolName, typed))
					if resultCoords := followResultCoordinates(toolName, typed, redact); resultCoords != "" {
						live.Arguments = resultCoords
					}
				}
				follow(live)
			}
			return result, err
		}
	})
}
