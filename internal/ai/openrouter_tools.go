package ai

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// openRouterMaxRounds bounds the model requests of one run. It is a step
// limit against a model that never stops calling tools, not a deadline.
const openRouterMaxRounds = 128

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

// openRouterCatalogTools describes Edzet's tools in OpenRouter's format.
func openRouterCatalogTools(tools []edzetTool) []openRouterTool {
	result := make([]openRouterTool, len(tools))
	for i, tool := range tools {
		result[i] = openRouterTool{Type: "function", Function: openRouterFunction{
			Name: tool.Name, Description: tool.Description, Parameters: tool.InputSchema,
		}}
	}
	return result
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
	return b.size <= edzetToolArgsLimit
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
