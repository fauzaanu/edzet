package mcp

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"edzet/internal/app"
	"edzet/internal/design"
	"edzet/internal/model"
)

type designTarget struct {
	DocumentID string `json:"documentId"`
	LayerID    string `json:"layerId,omitempty"`
	Background bool   `json:"background,omitempty"`
}

type designOperation struct {
	Op    string         `json:"op" jsonschema:"add_layer, update_layer, delete_layers, reorder_layers, group_layers, ungroup_layer, align_layers, distribute_layers, update_artboard or apply_smart_scrim"`
	ID    string         `json:"id,omitempty" jsonschema:"Target layer or new group ID"`
	IDs   []string       `json:"ids,omitempty" jsonschema:"Selection or complete back-to-front order"`
	Layer map[string]any `json:"layer,omitempty" jsonschema:"New layer with kind, id, x, y, width, height and style fields"`
	Patch map[string]any `json:"patch,omitempty" jsonschema:"Fields to replace on the specified layer or artboard"`
	Align string         `json:"align,omitempty" jsonschema:"left, center, right, top, middle or bottom"`
	Axis  string         `json:"axis,omitempty" jsonschema:"x or y"`
}

type designResult struct {
	app.DesignDocument
	LayerID string `json:"layerId,omitempty"`
}

func designOutput(d app.DesignDocument, layer string, err error) (designResult, error) {
	d.Inverse = nil
	return designResult{d, layer}, err
}

func designLayer(fields map[string]any) (*design.Layer, error) {
	var l design.Layer
	raw, err := json.Marshal(fields)
	if err == nil {
		err = json.Unmarshal(raw, &l)
	}
	if err != nil {
		return nil, err
	}
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	return &l, nil
}

func registerDesignStudioTools(cat *toolCatalog, w *app.Workspace, e *app.Exports) {
	check := func(ctx context.Context, project string) (string, error) {
		id, err := targetProject(ctx, w, project)
		if err != nil {
			return "", err
		}
		if cat.run != nil && cat.run.ProjectID != "" && id != cat.run.ProjectID {
			return "", &model.Error{Code: model.ErrValidation, Message: "design outside this project"}
		}
		return id, nil
	}
	allow := func(ctx context.Context, id string) error {
		d, err := w.GetDocument(ctx, id)
		if err != nil {
			return err
		}
		_, err = check(ctx, d.ProjectID)
		return err
	}
	tool(cat, "design", "list_designs", "List single-artboard design files in this project.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string `json:"projectId,omitempty"`
	}) (page[app.DesignSummary], error) {
		project, err := check(ctx, in.ProjectID)
		if err != nil {
			return page[app.DesignSummary]{}, err
		}
		items, err := w.ListDesigns(ctx, project)
		return paginate(items, in.pagination, err)
	})
	tool(cat, "design", "create_design", "Create one editable graphic. Presets ig-square, ig-portrait, ig-story, landscape-16-9, fb-post or custom width and height. Layers in paint order use flat fields. Coordinates are pixels, colors hex, opacity 0–1. Text uses content, fontFamily, fontSize, color, align, direction. Images use src assets/file and fit. Shapes use fill and stroke. Icons use name such as sun, sparkles, leaf or globe.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID   string           `json:"projectId,omitempty"`
		FolderID    *string          `json:"folderId,omitempty"`
		Title       string           `json:"title"`
		PresetID    string           `json:"presetId,omitempty"`
		Width       float64          `json:"width,omitempty"`
		Height      float64          `json:"height,omitempty"`
		Artboard    map[string]any   `json:"artboard,omitempty" jsonschema:"Optional overrides such as backgroundColor, backgroundGradient, safeZonePreset, caption and altText"`
		Layers      []map[string]any `json:"layers,omitempty" jsonschema:"Each layer needs kind (text, rect, ellipse, line, image, icon or group), width and height. Optional id, parentId, x, y, name, rotation, opacity, visible, locked, blendMode."`
		ContextDocs []string         `json:"contextDocs,omitempty"`
		Background  bool             `json:"background,omitempty"`
	}) (designResult, error) {
		project, err := check(ctx, in.ProjectID)
		if err != nil {
			return designResult{}, err
		}
		if p, ok := in.Artboard["presetId"].(string); ok {
			in.PresetID = p
		}
		if in.PresetID == "" && in.Width == 0 && in.Height == 0 {
			if _, hasW := in.Artboard["width"]; hasW {
				in.PresetID = "custom"
			} else if _, hasH := in.Artboard["height"]; hasH {
				in.PresetID = "custom"
			}
		}
		s := design.NewScene(in.PresetID, in.Width, in.Height)
		s.ContextDocs = in.ContextDocs
		if len(in.Artboard) > 0 {
			s, _, err = design.ApplyOps(s, []design.Op{{Op: "update_artboard", Patch: in.Artboard}})
			if err != nil {
				return designResult{}, err
			}
		}
		focus := ""
		for _, raw := range in.Layers {
			l, err := designLayer(raw)
			if err != nil {
				return designResult{}, err
			}
			s.Layers = append(s.Layers, *l)
			focus = l.ID
		}
		d, err := w.CreateDesign(ctx, project, in.FolderID, in.Title, s)
		return designOutput(d, focus, err)
	})
	tool(cat, "design", "get_design", "Read a design, editable scene, version and context document references. Pass layerId to focus.", func(ctx context.Context, _ *sdk.CallToolRequest, in designTarget) (designResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return designResult{}, err
		}
		d, err := w.GetDesign(ctx, in.DocumentID)
		return designOutput(d, in.LayerID, err)
	})
	tool(cat, "design", "edit_design", "Apply one atomic batch at the latest version. Use layer for add_layer, id + patch for update_layer, patch for update_artboard, ids for multi-selection. Group and ungroup use id. Use apply_smart_scrim with a text id. Optionally set contextDocs.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		designTarget
		Version     int               `json:"version"`
		Operations  []designOperation `json:"operations,omitempty"`
		ContextDocs *[]string         `json:"contextDocs,omitempty"`
	}) (designResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return designResult{}, err
		}
		var ops []design.Op
		for _, p := range in.Operations {
			op := design.Op{Op: p.Op, ID: p.ID, IDs: p.IDs, Patch: p.Patch, Axis: p.Axis, Align: p.Align}
			if p.Layer != nil {
				l, err := designLayer(p.Layer)
				if err != nil {
					return designResult{}, err
				}
				op.Layer = l
			}
			if in.LayerID == "" {
				if op.Layer != nil {
					in.LayerID = op.Layer.ID
				} else if op.ID != "" {
					in.LayerID = op.ID
				} else if len(op.IDs) > 0 {
					in.LayerID = op.IDs[0]
				}
			}
			ops = append(ops, op)
		}
		if in.ContextDocs != nil {
			ops = append(ops, design.Op{Op: "set_context_docs", ContextDocs: *in.ContextDocs})
		}
		d, err := w.ApplyDesignOps(ctx, in.DocumentID, in.Version, ops)
		return designOutput(d, in.LayerID, err)
	})
	tool(cat, "design", "resize_design", "Resize and reflow proportionally to a preset or custom dimensions.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		designTarget
		Version  int     `json:"version"`
		PresetID string  `json:"presetId,omitempty"`
		Width    float64 `json:"width,omitempty"`
		Height   float64 `json:"height,omitempty"`
	}) (designResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return designResult{}, err
		}
		d, err := w.ResizeDesign(ctx, in.DocumentID, in.Version, in.PresetID, in.Width, in.Height)
		return designOutput(d, in.LayerID, err)
	})
	type lintResult struct {
		Findings []design.Finding `json:"findings"`
	}
	tool(cat, "design", "lint_design", "Check contrast, safe zones, clipping and estimated text fit.", func(ctx context.Context, _ *sdk.CallToolRequest, in designTarget) (lintResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return lintResult{}, err
		}
		findings, err := w.LintDesign(ctx, in.DocumentID)
		return lintResult{findings}, err
	})
	type previewResult struct {
		DocumentID string `json:"documentId"`
	}
	toolRaw(cat, "design", "preview_design", "Render the saved design as a PNG image for visual inspection.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		designTarget
		ShowSafeZones bool `json:"showSafeZones,omitempty"`
	}) (*sdk.CallToolResult, previewResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return nil, previewResult{}, err
		}
		data, err := w.RenderDesignPNG(ctx, in.DocumentID, in.ShowSafeZones)
		if err != nil {
			return nil, previewResult{}, err
		}
		out := previewResult{in.DocumentID}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.ImageContent{Data: data, MIMEType: "image/png"}}, StructuredContent: out}, out, nil
	})
	tool(cat, "design", "export_design", "Export png, jpeg, webp or pdf at scale 1, 2 or 3. Specify a relative destination under exports for large files.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		designTarget
		Format      string `json:"format,omitempty"`
		Scale       int    `json:"scale,omitempty"`
		Transparent bool   `json:"transparent,omitempty"`
		Destination string `json:"destination,omitempty"`
	}) (model.ExportResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return model.ExportResult{}, err
		}
		return e.ExportDesignFile(ctx, in.DocumentID, in.Format, in.Destination, in.Scale, in.Transparent)
	})
}
