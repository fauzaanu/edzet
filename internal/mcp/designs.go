package mcp

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"edzet/internal/ai"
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
		// Catalog entries are shared across grants. Only the request context
		// carries the current chat's project.
		run, _ := ai.GrantOptionsFromContext(ctx)
		if project == "" {
			project = run.ProjectID
		}
		id, err := targetProject(ctx, w, project)
		if err != nil {
			return "", err
		}
		if run.ProjectID != "" && id != run.ProjectID {
			return "", &model.Error{Code: model.ErrValidation, Message: "Target outside this project"}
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
	tool(cat, "design", "design_catalog", "List artboard presets, safe zones, Lucide icon names and exact layer, gradient, mask, effects and edit operation examples.", catalogDesign)
	tool(cat, "media", "list_media", "List assets in this project with size, type and document references. Inspect an image by path with edzet_inspect_media.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string `json:"projectId,omitempty"`
	}) (page[model.MediaItem], error) {
		project, err := check(ctx, in.ProjectID)
		if err != nil {
			return page[model.MediaItem]{}, err
		}
		items, err := w.ListProjectMedia(ctx, project)
		return paginate(items, in.pagination, err)
	})
	toolRaw(cat, "media", "inspect_media", "Read a vault asset's size, MIME type and dimensions. Returns a bounded inline image for visual inspection.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		Path      string `json:"path" jsonschema:"Vault path e.g. assets/photo.jpg"`
		ProjectID string `json:"projectId,omitempty"`
	}) (*sdk.CallToolResult, mediaInspection, error) {
		project, err := check(ctx, in.ProjectID)
		if err != nil {
			return nil, mediaInspection{}, err
		}
		return inspectMedia(ctx, w, project, in.Path)
	})
	type maskTarget struct {
		DocumentID string `json:"documentId"`
		LayerID    string `json:"layerId"`
		Background bool   `json:"background,omitempty"`
	}
	tool(cat, "design", "detect_mask_targets", "Detect foreground objects on-device (macOS). Returns instance IDs and normalized x,y,w,h bounds in the full image.", func(ctx context.Context, _ *sdk.CallToolRequest, in maskTarget) (app.MaskTargets, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return app.MaskTargets{}, err
		}
		return w.DetectMaskTargets(ctx, in.DocumentID, in.LayerID)
	})
	tool(cat, "design", "design_edit_image_layer", `To split or separate an image into grouped layers, use editMode "decompose" and planes ["Clean Background","Subject"]. Omit harness and model for auto-selection. Splitting uses only Google: Nano Banana 3 via OpenRouter. Sends source, mask if present and optional artboard. Use latest version.`, func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		maskTarget
		Version int `json:"version"`
		app.DesignImageRequest
		AspectRatio    string `json:"aspectRatio,omitempty" jsonschema:"e.g. 1:1, 4:5, 16:9"`
		ImageSize      string `json:"imageSize,omitempty" jsonschema:"1K, 2K, 4K or 8K"`
		EditMode       string `json:"editMode,omitempty" jsonschema:"edit, relight, inpaint, remove_bg, extract_layer, style_transfer, upscale or decompose"`
		GroupName      string `json:"groupName,omitempty"`
		HideSource     *bool  `json:"hideSource,omitempty"`
		KeepBackground bool   `json:"keepBackground,omitempty"`
		OutputMode     string `json:"outputMode,omitempty" jsonschema:"new_layer (default), replace or cutouts"`
	}) (designResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return designResult{}, err
		}
		if in.OutputMode != "" && in.OutputMode != "new_layer" && in.OutputMode != "replace" && in.OutputMode != "cutouts" {
			return designResult{}, &model.Error{Code: model.ErrValidation, Message: "Choose new_layer, replace or cutouts"}
		}
		req := in.DesignImageRequest
		if in.AspectRatio != "" {
			req.ImageOptions.AspectRatio = in.AspectRatio
		}
		if in.ImageSize != "" {
			req.ImageOptions.ImageSize = in.ImageSize
		}
		if in.EditMode != "" {
			req.ImageOptions.EditMode = in.EditMode
		}
		decompose := req.ImageOptions.EditMode == "decompose"
		if decompose {
			in.OutputMode = "cutouts"
		}
		if req.ImageOptions.Count > 1 && in.OutputMode != "cutouts" {
			return designResult{}, &model.Error{Code: model.ErrValidation, Message: "Use AI Edit in the inspector to choose between multiple variants"}
		}
		if extend, ok := ctx.Value(imageDeadlineKey{}).(func()); ok {
			extend()
		}
		preview, err := w.GenerateDesignImages(ctx, in.DocumentID, in.LayerID, in.Version, req)
		if err != nil {
			return designResult{}, err
		}
		output := app.DesignImageOutput{Mode: in.OutputMode, Images: preview.Images[:1]}
		if in.OutputMode == "cutouts" {
			output.Images = preview.Images
			output.Names = req.Planes
			if decompose {
				output.Names = preview.Planes
			}
			output.GroupName = in.GroupName
			output.KeepBackground = decompose || in.KeepBackground
			output.HideSource = in.HideSource == nil || *in.HideSource
		}
		d, err := w.ApplyDesignImages(ctx, in.DocumentID, in.LayerID, in.Version, output)
		if err == nil && in.OutputMode != "replace" {
			for i, l := range d.Scene.Layers {
				if l.ID == in.LayerID {
					in.LayerID = d.Scene.Layers[i+1].ID
					break
				}
			}
		}
		return designOutput(d, in.LayerID, err)
	})
	tool(cat, "design", "mask_layer", "Isolate subject, person or selected object on an image at the latest version, or clear its mask. For object pass instances, point or box. Use mode tolerance for border-color isolation on any platform.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		maskTarget
		Version int `json:"version"`
		app.MaskRequest
	}) (app.MaskResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return app.MaskResult{}, err
		}
		out, err := w.MaskLayer(ctx, in.DocumentID, in.Version, in.LayerID, in.MaskRequest)
		out.Design.Inverse = nil
		return out, err
	})
	tool(cat, "design", "refine_mask_edge", "Refine an existing subject mask into a new PNG. Radii are whole source pixels. Negative expand chokes the edge.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		maskTarget
		Version  int      `json:"version"`
		Expand   int      `json:"expand,omitempty" jsonschema:"Grow or choke by -20 to 20 pixels"`
		Feather  int      `json:"feather,omitempty" jsonschema:"Blur radius 0 to 50 pixels"`
		Contrast *float64 `json:"contrast,omitempty" jsonschema:"0.5 to 4, default 1"`
	}) (designResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return designResult{}, err
		}
		contrast := 1.
		if in.Contrast != nil {
			contrast = *in.Contrast
		}
		d, err := w.RefineMaskEdge(ctx, in.DocumentID, in.Version, in.LayerID, in.Expand, in.Feather, contrast)
		return designOutput(d, in.LayerID, err)
	})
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
	tool(cat, "design", "create_design", "Create one editable graphic. Presets ig-square, ig-portrait, ig-story, landscape-16-9, fb-post or custom width and height. Layers in paint order use flat pixel coordinates and hex colors."+layerGuide, func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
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
	tool(cat, "design", "edit_design", "Apply one atomic batch at the latest version. Use layer for add_layer, id + patch for update_layer, patch for update_artboard, ids for multi-selection. Group and ungroup use id. Use apply_smart_scrim with a text id. Optionally set contextDocs. Nested styles are replaced in full."+layerGuide, func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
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
		Width         float64 `json:"width"`
		Height        float64 `json:"height"`
		Version       int     `json:"version"`
		LayerCount    int     `json:"layerCount"`
		ShowSafeZones bool    `json:"showSafeZones"`
		DocumentID    string  `json:"documentId"`
	}
	toolRaw(cat, "design", "preview_design", "Render the saved design as a PNG image for visual inspection.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		designTarget
		ShowSafeZones bool `json:"showSafeZones,omitempty"`
	}) (*sdk.CallToolResult, previewResult, error) {
		if err := allow(ctx, in.DocumentID); err != nil {
			return nil, previewResult{}, err
		}
		d, err := w.GetDesign(ctx, in.DocumentID)
		if err != nil {
			return nil, previewResult{}, err
		}
		data, err := w.PreviewDesign(ctx, d, in.ShowSafeZones)
		if err != nil {
			return nil, previewResult{}, err
		}
		out := previewResult{d.Scene.Artboard.Width, d.Scene.Artboard.Height, d.Version, len(d.Scene.Layers), in.ShowSafeZones, d.ID}
		return imageResult(out, data, "image/png"), out, nil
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
