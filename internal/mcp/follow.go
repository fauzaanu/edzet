package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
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
	if designCall(tool) {
		var a struct {
			DocumentID, LayerID string
			Background          bool
			Layers              []struct{ ID string }
			Operations          []struct {
				ID    string
				IDs   []string
				Layer struct{ ID string }
			}
		}
		if json.Unmarshal(raw, &a) != nil || a.Background {
			return "{}"
		}
		for _, op := range a.Operations {
			if a.LayerID != "" {
				break
			}
			a.LayerID = op.ID
			if a.LayerID == "" {
				a.LayerID = op.Layer.ID
			}
			if a.LayerID == "" && len(op.IDs) > 0 {
				a.LayerID = op.IDs[0]
			}
		}
		if a.LayerID == "" && len(a.Layers) > 0 {
			a.LayerID = a.Layers[len(a.Layers)-1].ID
		}
		return designCoordinates(a.DocumentID, a.LayerID, redact)
	}
	if tool == "edzet_browser_clip_to_canvas" {
		var clipArgs struct {
			CanvasID string `json:"canvasId,omitempty"`
			FrameID  string `json:"frameId,omitempty"`
		}
		if json.Unmarshal(raw, &clipArgs) != nil {
			return "{}"
		}
		out := struct {
			ID      string `json:"id,omitempty"`
			FrameID string `json:"frameId,omitempty"`
		}{
			ID:      clipArgs.CanvasID,
			FrameID: clipArgs.FrameID,
		}
		data, _ := json.Marshal(out)
		return ai.RedactArguments(data, redact)
	}
	if (strings.HasPrefix(tool, "edzet_browser_") && !strings.Contains(tool, "annotation")) || strings.HasPrefix(tool, "edzet_plugin_") || strings.HasPrefix(tool, "edzet_recorder_") {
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
	case "edzet_create_design", "edzet_edit_design", "edzet_resize_design", "edzet_get_design", "edzet_create_document", "edzet_import_document", "edzet_duplicate_document", "edzet_apply_template", "edzet_create_presentation", "edzet_create_spreadsheet", "edzet_import_spreadsheet", "edzet_create_canvas", "edzet_get_revision", "edzet_batch", "edzet_browser_list_annotations", "edzet_browser_add_annotation", "edzet_browser_clip_to_canvas":
	default:
		return ""
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return ""
	}
	var target struct {
		ID          string
		CanvasID    string
		DocumentID  string
		DocumentIDs []string
	}
	if json.Unmarshal(data, &target) != nil {
		return ""
	}
	if name == "edzet_browser_clip_to_canvas" {
		return target.CanvasID
	}
	if name == "edzet_get_revision" || strings.HasPrefix(name, "edzet_browser_") {
		return target.DocumentID
	}
	if len(target.DocumentIDs) > 0 {
		return target.DocumentIDs[len(target.DocumentIDs)-1]
	}
	return target.ID
}

// followResultCoordinates forwards non-sensitive focus coordinates (such as
// newly created canvas objectId / frameId) on completion without exposing any
// user content, URLs, titles, or selectors.
func followResultCoordinates(name string, result *sdk.CallToolResult, redact func(string) string) string {
	if designCall(name) && result != nil {
		raw, _ := json.Marshal(result.StructuredContent)
		var d struct{ ID, DocumentID, LayerID string }
		if json.Unmarshal(raw, &d) == nil && d.LayerID != "" {
			if d.DocumentID == "" {
				d.DocumentID = d.ID
			}
			return designCoordinates(d.DocumentID, d.LayerID, redact)
		}
		return ""
	}
	if name != "edzet_browser_clip_to_canvas" || result == nil || result.StructuredContent == nil {
		return ""
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return ""
	}
	var target struct {
		ObjectID string `json:"objectId,omitempty"`
		FrameID  string `json:"frameId,omitempty"`
	}
	if json.Unmarshal(data, &target) != nil || (target.ObjectID == "" && target.FrameID == "") {
		return ""
	}
	encoded, err := json.Marshal(target)
	if err != nil {
		return ""
	}
	return ai.RedactArguments(encoded, redact)
}

// Chart activity can include descriptions, labels, a destination and a retry
// key. Only forward navigation coordinates on either event stream. Check the
// actual run grant before asking the desktop to reveal a document.
func chartActivity(ctx context.Context, cat *toolCatalog, name string, raw json.RawMessage, redact func(string) string) (string, bool) {
	switch name {
	case "edzet_run_analysis", "edzet_get_analysis", "edzet_list_charts", "edzet_get_chart", "edzet_profile_range", "edzet_preview_chart", "edzet_apply_chart_changes", "edzet_export_chart",
		"edzet_list_dashboards", "edzet_evaluate_dashboard", "edzet_preview_dashboard", "edzet_apply_dashboard_changes", "edzet_export_story":
	default:
		return "", false
	}
	entry := cat.byName[name]
	if entry == nil || !cat.available(entry) || cat.workspace == nil {
		return "{}", true
	}
	var in struct {
		ID          string                  `json:"id"`
		Sheet       string                  `json:"sheet,omitempty"`
		Range       string                  `json:"range,omitempty"`
		ChartID     string                  `json:"chartId,omitempty"`
		DashboardID string                  `json:"dashboardId,omitempty"`
		StoryID     string                  `json:"storyId,omitempty"`
		Background  bool                    `json:"background,omitempty"`
		Spec        *struct{ Range string } `json:"spec,omitempty"`
		AnalysisID  string                  `json:"analysisId,omitempty"`
		Analyses    []struct {
			AnalysisID string
			Spec       *struct{ Range string }
		} `json:"analyses,omitempty"`
		Dashboards []struct {
			DashboardID string `json:"dashboardId,omitempty"`
		} `json:"dashboards,omitempty"`
		Stories []struct {
			StoryID string `json:"storyId,omitempty"`
		} `json:"stories,omitempty"`
		Changes []struct {
			ChartID, Range string
			SourceSheet    *string
		} `json:"changes,omitempty"`
	}
	if json.Unmarshal(raw, &in) != nil || in.Background || in.ID == "" {
		return "{}", true
	}
	doc, err := cat.workspace.GetDocument(ctx, in.ID)
	if err != nil || doc.Kind != model.DocumentSpreadsheet || cat.run != nil && cat.run.ProjectID != "" && cat.run.ProjectID != doc.ProjectID {
		return "{}", true
	}
	if _, err := targetProject(ctx, cat.workspace, doc.ProjectID); err != nil {
		return "{}", true
	}
	var (
		parsedMeta spreadsheets.Meta
		haveMeta   bool
	)
	loadMeta := func() spreadsheets.Meta {
		if !haveMeta {
			parsedMeta, _ = spreadsheets.SplitStored(doc.Body)
			haveMeta = true
		}
		return parsedMeta
	}
	if in.Sheet == "" {
		meta := loadMeta()
		if meta.Active >= 0 && meta.Active < len(meta.Sheets) {
			in.Sheet = meta.Sheets[meta.Active].Name
		}
	}
	if len(in.Analyses) > 0 {
		in.Spec = in.Analyses[0].Spec
		in.AnalysisID = in.Analyses[0].AnalysisID
	}
	if in.Spec != nil {
		in.Range = in.Spec.Range
	} else if in.AnalysisID != "" {
		meta := loadMeta()
		for _, owner := range meta.Sheets {
			if !strings.EqualFold(owner.Name, in.Sheet) {
				continue
			}
			for _, a := range owner.Analyses {
				if a.ID == in.AnalysisID {
					in.Range = a.Range
					break
				}
			}
		}
	}
	in.Spec = nil
	in.Analyses = nil
	in.AnalysisID = ""
	if len(in.Dashboards) > 0 && in.DashboardID == "" {
		in.DashboardID = in.Dashboards[0].DashboardID
	}
	if len(in.Stories) > 0 && in.StoryID == "" {
		in.StoryID = in.Stories[0].StoryID
	}
	in.Dashboards = nil
	in.Stories = nil
	if len(in.Changes) > 0 {
		first := in.Changes[0]
		in.ChartID, in.Range = first.ChartID, first.Range
		// The chart stays on the owner tab. A source on another tab cannot
		// be highlighted in the owner grid without pointing at unrelated cells.
		if first.SourceSheet != nil {
			if *first.SourceSheet != "" && !strings.EqualFold(*first.SourceSheet, in.Sheet) {
				in.Range = ""
			}
		} else if in.Range != "" && first.ChartID != "" {
			meta, _ := spreadsheets.SplitStored(doc.Body)
			for _, owner := range meta.Sheets {
				if !strings.EqualFold(owner.Name, in.Sheet) {
					continue
				}
				for _, c := range owner.Charts {
					if c.ID == first.ChartID && c.SourceSheet != "" && !strings.EqualFold(c.SourceSheet, in.Sheet) {
						in.Range = ""
					}
				}
			}
		}
		in.Changes = nil
	}
	data, _ := json.Marshal(in)
	return ai.RedactArguments(data, redact), true
}

func designCall(name string) bool {
	switch name {
	case "edzet_create_design", "edzet_edit_design", "edzet_resize_design", "edzet_get_design", "edzet_lint_design", "edzet_preview_design", "edzet_export_design", "edzet_mask_layer", "edzet_refine_mask_edge", "edzet_design_edit_image_layer", "edzet_detect_mask_targets":
		return true
	}
	return false
}
func designCoordinates(doc, layer string, redact func(string) string) string {
	data, _ := json.Marshal(struct {
		DocumentID string `json:"documentId,omitempty"`
		LayerID    string `json:"layerId,omitempty"`
	}{doc, layer})
	return ai.RedactArguments(data, redact)
}
