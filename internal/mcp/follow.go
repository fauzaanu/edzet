package mcp

import (
	"encoding/json"
	"strings"

	"edzet/internal/ai"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// FollowEvent is a live desktop signal, never replayed from a chat transcript.
// It also covers the external owner transport when the desktop is open.
const FollowEvent = "workspace:tool"

// SetFollow installs the desktop sink at startup, before any grants are issued.
func (l *Loopback) SetFollow(emit func(ai.Event)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.follow = emit
	l.root = l.ownerHandlers()
}

func (l *Loopback) ownerHandlers() *modeHandlers {
	return newModeHandlers(l.rootCatalog, l.observer(l.rootCatalog, nil, ai.TextRedactor(l.Token)))
}

func (l *Loopback) observer(cat *toolCatalog, emit func(ai.Event), redact func(string) string) func(*sdk.Server) {
	if emit == nil && l.follow == nil {
		return nil
	}
	follow := l.follow
	return func(server *sdk.Server) {
		observeTools(server, emit, redact, cat, follow)
	}
}

// Retain navigation coordinates even when a body, image or grid exceeds the
// chat argument limit. Never send content, browser data, queries or plugin
// arguments through the desktop channel.
func followCoordinates(tool string, raw json.RawMessage, redact func(string) string) string {
	if (strings.HasPrefix(tool, "edzet_browser_") && !strings.Contains(tool, "annotation")) || strings.HasPrefix(tool, "edzet_plugin_") {
		return "{}"
	}
	var args struct {
		ID         string `json:"id,omitempty"`
		DocumentID string `json:"documentId,omitempty"`
		ObjectID   string `json:"objectId,omitempty"`
		FrameID    string `json:"frameId,omitempty"`
		SlideID    string `json:"slideId,omitempty"`
		Number     int    `json:"number,omitempty"`
		Position   *int   `json:"position,omitempty"`
		Sheet      string `json:"sheet,omitempty"`
		Range      string `json:"range,omitempty"`
		ChartID    string `json:"chartId,omitempty"`
		From       *int   `json:"from,omitempty"`
		Operations []struct {
			Ref  string `json:"ref,omitempty"`
			From string `json:"from,omitempty"`
			To   string `json:"to,omitempty"`
		} `json:"operations,omitempty"`
	}
	if json.Unmarshal(raw, &args) != nil {
		return "{}"
	}
	if tool == "edzet_get_document_blocks" && args.From == nil {
		args.From = new(int)
	}
	if tool == "edzet_add_sheet" || tool == "edzet_rename_sheet" {
		var rename struct{ Name string }
		if json.Unmarshal(raw, &rename) == nil && rename.Name != "" {
			args.Sheet = rename.Name
		}
	}
	if tool == "edzet_create_canvas" && args.ObjectID == "" && args.FrameID == "" {
		var createArgs struct {
			Objects []struct {
				ID      string `json:"id"`
				FrameID string `json:"frameId"`
			} `json:"objects"`
		}
		if json.Unmarshal(raw, &createArgs) == nil {
			for _, obj := range createArgs.Objects {
				if args.ObjectID == "" && obj.ID != "" {
					args.ObjectID = obj.ID
				}
				if args.FrameID == "" && obj.FrameID != "" {
					args.FrameID = obj.FrameID
				}
			}
		}
	}
	if tool == "edzet_edit_canvas" && args.ObjectID == "" && args.FrameID == "" {
		var canvasArgs struct {
			Operations []struct {
				ID      string   `json:"id"`
				IDs     []string `json:"ids"`
				FrameID string   `json:"frameId"`
				Object  *struct {
					ID      string `json:"id"`
					FrameID string `json:"frameId"`
				} `json:"object"`
			} `json:"operations"`
		}
		if json.Unmarshal(raw, &canvasArgs) == nil {
			for _, op := range canvasArgs.Operations {
				if args.ObjectID == "" {
					switch {
					case op.ID != "":
						args.ObjectID = op.ID
					case op.Object != nil && op.Object.ID != "":
						args.ObjectID = op.Object.ID
					case len(op.IDs) > 0 && op.IDs[0] != "":
						args.ObjectID = op.IDs[0]
					}
				}
				if args.FrameID == "" {
					if op.FrameID != "" {
						args.FrameID = op.FrameID
					} else if op.Object != nil && op.Object.FrameID != "" {
						args.FrameID = op.Object.FrameID
					}
				}
			}
		}
		// Never forward canvas operation payloads (which may include text/URLs).
		args.Operations = nil
	}
	if tool == "edzet_batch" {
		var batch struct {
			Commands []struct {
				Target, Document, LayoutPatch, Snapshot, Restore, DocumentMove struct{ ID string }
			}
		}
		if json.Unmarshal(raw, &batch) == nil {
			for _, cmd := range batch.Commands {
				for _, id := range []string{cmd.Target.ID, cmd.Document.ID, cmd.LayoutPatch.ID, cmd.Snapshot.ID, cmd.Restore.ID, cmd.DocumentMove.ID} {
					if id != "" {
						args.DocumentID = id
					}
				}
			}
		}
	}
	data, _ := json.Marshal(args)
	return ai.RedactArguments(data, redact)
}

// Use the authoritative result ID. A title match can select an unrelated
// file when two agents create files concurrently or the sidebar is delayed.
func followResult(name string, result *sdk.CallToolResult) string {
	switch name {
	case "edzet_create_document", "edzet_import_document", "edzet_duplicate_document", "edzet_apply_template", "edzet_create_presentation", "edzet_create_spreadsheet", "edzet_import_spreadsheet", "edzet_create_canvas", "edzet_get_revision", "edzet_batch", "edzet_browser_list_annotations", "edzet_browser_add_annotation":
	default:
		return ""
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return ""
	}
	var target struct {
		ID          string
		DocumentID  string
		DocumentIDs []string
	}
	if json.Unmarshal(data, &target) != nil {
		return ""
	}
	if name == "edzet_get_revision" || strings.HasPrefix(name, "edzet_browser_") {
		return target.DocumentID
	}
	if len(target.DocumentIDs) > 0 {
		return target.DocumentIDs[len(target.DocumentIDs)-1]
	}
	return target.ID
}
