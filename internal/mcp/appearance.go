package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sync"
	"time"

	"edzet/internal/model"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const AppearanceEvent = "appearance:request"

// The desktop event is only a wake-up. Request data and screenshot bytes
// travel through the core-gated service, never the broadcast channel.
type AppearanceNotice struct {
	CallID string `json:"callId"`
}

type appearanceCall struct {
	id      string
	request string
	reply   chan appearanceReply
}

type appearanceReply struct {
	result, failure string
}

// AppearanceBridge serializes requests. An expired response cannot resolve a later capture.
type AppearanceBridge struct {
	notify func(AppearanceNotice)
	mu     sync.Mutex
	active *appearanceCall
}

func NewAppearanceBridge(notify func(AppearanceNotice)) *AppearanceBridge {
	return &AppearanceBridge{notify: notify}
}

func (b *AppearanceBridge) Take(id string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active == nil || b.active.id != id || b.active.request == "" {
		return "", &model.Error{Code: model.ErrNotFound, Message: "Appearance request expired"}
	}
	request := b.active.request
	b.active.request = ""
	return request, nil
}

func (b *AppearanceBridge) Resolve(id, result, failure string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active == nil || b.active.id != id || b.active.request != "" {
		return &model.Error{Code: model.ErrNotFound, Message: "Appearance request expired"}
	}
	b.active.reply <- appearanceReply{result, failure}
	b.active = nil
	return nil
}

func (b *AppearanceBridge) request(ctx context.Context, request any) (string, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return "", invalidAppearance("Invalid appearance request")
	}
	// Leave room for transport overhead under the stdio proxy's 30s deadline.
	ctx, cancel := context.WithTimeout(ctx, 28*time.Second)
	defer cancel()
	call := &appearanceCall{id: uuid.NewString(), request: string(body), reply: make(chan appearanceReply, 1)}
	b.mu.Lock()
	if b.active != nil {
		b.mu.Unlock()
		return "", &model.Error{Code: model.ErrUnavailable, Message: "Another appearance request is running. Retry after it finishes."}
	}
	b.active = call
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.active == call {
			b.active = nil
		}
		b.mu.Unlock()
	}()
	if ctx.Err() == nil {
		b.notify(AppearanceNotice{call.id})
	}
	select {
	case <-ctx.Done():
		return "", &model.Error{Code: model.ErrUnavailable, Message: "Appearance request cancelled or timed out"}
	case reply := <-call.reply:
		if reply.failure != "" {
			return "", invalidAppearance(reply.failure)
		}
		return reply.result, nil
	}
}

func invalidAppearance(message string) error {
	return &model.Error{Code: model.ErrValidation, Message: message}
}

type appearanceGet struct {
	Query      string `json:"query,omitempty" jsonschema:"Filter controls by name, key or group"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Skip this many matching controls"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Page size (1 to 100, default 40)"`
	Background bool   `json:"background,omitempty" jsonschema:"Keep the current view in place"`
}

type appearanceUpdate struct {
	Values     map[string]any `json:"values" jsonschema:"Control keys from edzet_get_appearance mapped to their new numbers, strings or booleans"`
	Background bool           `json:"background,omitempty" jsonschema:"Keep the current view in place"`
}

type appearanceReset struct {
	Keys       []string `json:"keys,omitempty" jsonschema:"Control keys to restore to their defaults"`
	All        bool     `json:"all,omitempty" jsonschema:"Reset all controls instead of specifying keys"`
	Background bool     `json:"background,omitempty" jsonschema:"Keep the current view in place"`
}

type appearanceCapture struct {
	Workspace bool `json:"workspace,omitempty" jsonschema:"Dismiss Appearance to capture the underlying workspace instead"`
}

var appearanceKey = regexp.MustCompile(`^[a-zA-Z0-9-]{1,160}$`)

func appearanceControls(ctx context.Context, b *AppearanceBridge, request any) (map[string]any, error) {
	response, err := b.request(ctx, request)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if len(response) > 1<<20 || json.Unmarshal([]byte(response), &out) != nil || out == nil {
		return nil, invalidAppearance("Invalid appearance response")
	}
	return out, nil
}

func registerAppearanceTools(cat *toolCatalog, b *AppearanceBridge) {
	tool(cat, "settings", "get_appearance", "Inspect Edzet UI appearance controls, current values, defaults and limits. Search for fonts, icon sizes, document width, spacing or sidebars.", func(ctx context.Context, _ *sdk.CallToolRequest, in appearanceGet) (map[string]any, error) {
		if len(in.Query) > 256 || in.Offset < 0 || in.Limit < 0 || in.Limit > 100 {
			return nil, invalidAppearance("Use a query up to 256 bytes, a non-negative offset and a limit of 1 to 100")
		}
		if in.Limit == 0 {
			in.Limit = 40
		}
		return appearanceControls(ctx, b, struct {
			Action string `json:"action"`
			appearanceGet
		}{"get", in})
	})
	tool(cat, "settings", "update_appearance", "Adjust Edzet UI appearance using up to 100 controls from edzet_get_appearance. Changes persist on this device.", func(ctx context.Context, _ *sdk.CallToolRequest, in appearanceUpdate) (map[string]any, error) {
		if len(in.Values) < 1 || len(in.Values) > 100 {
			return nil, invalidAppearance("Provide 1 to 100 controls")
		}
		for key, value := range in.Values {
			if !appearanceKey.MatchString(key) {
				return nil, invalidAppearance("Invalid appearance control key")
			}
			switch v := value.(type) {
			case float64, bool:
			case string:
				if len(v) > 256 {
					return nil, invalidAppearance("Appearance text must be at most 256 bytes")
				}
			default:
				return nil, invalidAppearance("Control values must be numbers, strings or booleans")
			}
		}
		return appearanceControls(ctx, b, struct {
			Action string `json:"action"`
			appearanceUpdate
		}{"update", in})
	})
	tool(cat, "settings", "reset_appearance", "Restore selected Edzet UI appearance controls or all controls to their defaults.", func(ctx context.Context, _ *sdk.CallToolRequest, in appearanceReset) (map[string]any, error) {
		if in.All == (len(in.Keys) > 0) || len(in.Keys) > 100 {
			return nil, invalidAppearance("Specify 1 to 100 keys or all=true")
		}
		for _, key := range in.Keys {
			if !appearanceKey.MatchString(key) {
				return nil, invalidAppearance("Invalid appearance control key")
			}
		}
		return appearanceControls(ctx, b, struct {
			Action string `json:"action"`
			appearanceReset
		}{"reset", in})
	})
	toolRaw(cat, "settings", "screenshot_ui", "Capture the current Edzet app UI to review its appearance. Use workspace=true to close Appearance first.", func(ctx context.Context, _ *sdk.CallToolRequest, in appearanceCapture) (*sdk.CallToolResult, struct{}, error) {
		result, err := appearanceScreenshot(ctx, b, in)
		return result, struct{}{}, err
	})
}

func appearanceScreenshot(ctx context.Context, b *AppearanceBridge, in appearanceCapture) (*sdk.CallToolResult, error) {
	response, err := b.request(ctx, map[string]any{"action": "screenshot", "workspace": in.Workspace})
	if err != nil {
		return nil, err
	}
	var shot struct {
		Data     []byte `json:"data"`
		MIMEType string `json:"mimeType"`
	}
	if len(response) > 12<<20 || json.Unmarshal([]byte(response), &shot) != nil || len(shot.Data) > 8<<20 ||
		(shot.MIMEType != "image/png" && shot.MIMEType != "image/jpeg") || http.DetectContentType(shot.Data) != shot.MIMEType {
		return nil, invalidAppearance("Expected a PNG or JPEG screenshot up to 8 MiB")
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.ImageContent{Data: shot.Data, MIMEType: shot.MIMEType}}}, nil
}
