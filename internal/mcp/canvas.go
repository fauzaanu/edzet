package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"edzet/internal/app"
	"edzet/internal/canvas"
	"edzet/internal/model"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultCanvasObjectLimit = 200
	maxCanvasObjectLimit     = 500
	maxCanvasEditOps         = 100
)

type canvasSummaryResult struct {
	ID             string              `json:"id"`
	ProjectID      string              `json:"projectId"`
	FolderID       *string             `json:"folderId"`
	Title          string              `json:"title"`
	Version        int64               `json:"version"`
	UpdatedAt      string              `json:"updatedAt"`
	ReadOnly       bool                `json:"readOnly,omitempty"`
	ReadOnlyReason string              `json:"readOnlyReason,omitempty"`
	Corrupt        bool                `json:"corrupt,omitempty"`
	ErrorMessage   string              `json:"errorMessage,omitempty"`
	Meta           canvas.SceneMeta    `json:"meta"`
	Summary        canvas.SceneSummary `json:"summary"`
	TotalObjects   int                 `json:"totalObjects"`
	Offset         int                 `json:"offset"`
	Objects        []canvas.Object     `json:"objects"`
	NextOffset     *int                `json:"nextOffset,omitempty"`
}

type canvasEditResult struct {
	ID           string              `json:"id"`
	Version      int64               `json:"version"`
	UpdatedAt    string              `json:"updatedAt"`
	Summary      canvas.SceneSummary `json:"summary"`
	AppliedCount int                 `json:"appliedCount"`
}

// canvasObjectInput is the MCP input schema for creating canvas objects.
// Unlike canvas.Object (whose wire/Wails fields are required), id and geometry
// fields are optional here because strokes auto-compute bounds, connectors
// derive bounds from endpoints, and omitted IDs are generated automatically.
type canvasObjectInput struct {
	ID              string               `json:"id,omitempty" jsonschema:"Optional unique object ID (auto-generated when omitted)"`
	Type            string               `json:"type" jsonschema:"Object type: stroke, text, note, shape, frame, connector, or card"`
	X               float64              `json:"x,omitempty" jsonschema:"World X coordinate (optional for stroke/connector)"`
	Y               float64              `json:"y,omitempty" jsonschema:"World Y coordinate (optional for stroke/connector)"`
	Width           float64              `json:"width,omitempty" jsonschema:"Object width in world units (optional for stroke/connector)"`
	Height          float64              `json:"height,omitempty" jsonschema:"Object height in world units (optional for stroke/connector)"`
	Rotation        float64              `json:"rotation,omitempty" jsonschema:"Rotation angle in degrees"`
	Locked          bool                 `json:"locked,omitempty" jsonschema:"When true, prevents moving, editing, or deleting the object"`
	FrameID         string               `json:"frameId,omitempty" jsonschema:"Optional parent frame object ID"`
	Style           *canvas.Style        `json:"style,omitempty" jsonschema:"Optional visual style overrides (strokeColor, fillColor, textColor, strokeWidth, opacity, fontSize, fontFamily, textAlign, cornerRadius, dash, noteColor)"`
	Points          [][]float64          `json:"points,omitempty" jsonschema:"For stroke: list of [dx, dy] or [dx, dy, pressure] points relative to (x, y)"`
	Text            string               `json:"text,omitempty" jsonschema:"For text and note: visible body text"`
	Dir             string               `json:"dir,omitempty" jsonschema:"For text, note, shape, frame, and connector: text direction (auto, ltr, or rtl)"`
	Shape           string               `json:"shape,omitempty" jsonschema:"For shape: rectangle, rounded (default), pill, ellipse, diamond, or triangle"`
	Label           string               `json:"label,omitempty" jsonschema:"For shape and connector: visible label text"`
	Title           string               `json:"title,omitempty" jsonschema:"For frame and card: visible title text"`
	Background      string               `json:"background,omitempty" jsonschema:"For frame: optional vault-relative assets/<file> background image path"`
	BackgroundStyle string               `json:"backgroundStyle,omitempty" jsonschema:"For frame: background sizing — cover, ratio, or repeat"`
	From            *canvas.ConnectorEnd `json:"from,omitempty" jsonschema:"For connector: start endpoint ({x, y, objectId, side, anchorX, anchorY})"`
	To              *canvas.ConnectorEnd `json:"to,omitempty" jsonschema:"For connector: end endpoint ({x, y, objectId, side, anchorX, anchorY})"`
	Routing         string               `json:"routing,omitempty" jsonschema:"For connector: straight, curved, or elbow"`
	StartArrow      string               `json:"startArrow,omitempty" jsonschema:"For connector: start arrowhead — none, arrow, or dot"`
	EndArrow        string               `json:"endArrow,omitempty" jsonschema:"For connector: end arrowhead — none, arrow, or dot"`
	CardKind        string               `json:"cardKind,omitempty" jsonschema:"For card: document, design, presentation, spreadsheet, media, browser, or url. To embed a spreadsheet chart, use cardKind 'spreadsheet' with target {mode: 'chart', chartId?, sheetName?}"`
	DocID           string               `json:"docId,omitempty" jsonschema:"For card: linked vault document ID (document, design, presentation, spreadsheet, or browser)"`
	Asset           string               `json:"asset,omitempty" jsonschema:"For card: vault-relative assets/<file> path (media card)"`
	URL             string               `json:"url,omitempty" jsonschema:"For card: inert http/https URL (url or browser card; never fetched)"`
	Description     string               `json:"description,omitempty" jsonschema:"For card: optional caption or description text"`
	Target          *canvas.CardTarget   `json:"target,omitempty" jsonschema:"For card: optional sub-target (slideId, headingSlug, spreadsheet {mode: 'range'|'chart', sheetName, rangeRef, chartId}, mediaKind/poster, or browser clip fields)"`
}

func (o canvasObjectInput) toCanvasObject() canvas.Object {
	obj := canvas.Object{
		ID: o.ID, Type: o.Type, X: o.X, Y: o.Y, Width: o.Width, Height: o.Height,
		Rotation: o.Rotation, Locked: o.Locked, FrameID: o.FrameID, Style: o.Style,
		Points: o.Points, Text: o.Text, Dir: o.Dir, Shape: o.Shape, Label: o.Label,
		Title: o.Title, Background: o.Background, BackgroundStyle: o.BackgroundStyle,
		From: o.From, To: o.To, Routing: o.Routing, StartArrow: o.StartArrow, EndArrow: o.EndArrow,
		CardKind: o.CardKind, DocID: o.DocID, Asset: o.Asset, URL: o.URL,
		Description: o.Description, Target: o.Target,
	}.Clone()
	canvas.NormalizeCardObject(&obj)
	return obj
}

// canvasEditOp accepts standard canvas.Op payloads plus AI-friendly shortcuts
// ("connect" and "add_card").
type canvasEditOp struct {
	Op      string             `json:"op" jsonschema:"Operation: add_object, update_object, move_objects, delete_objects, add_stroke, erase_strokes, reorder_objects, set_locked, connect, or add_card"`
	Object  *canvasObjectInput `json:"object,omitempty" jsonschema:"Full object for add_object or add_stroke"`
	ID      string             `json:"id,omitempty" jsonschema:"Object ID for update_object, or optional ID for connect / add_card"`
	Patch   map[string]any     `json:"patch,omitempty" jsonschema:"Partial JSON object patch for update_object"`
	IDs     []string           `json:"ids,omitempty" jsonschema:"Object IDs for move_objects, delete_objects, erase_strokes, reorder_objects, or set_locked"`
	DX      float64         `json:"dx,omitempty" jsonschema:"Horizontal delta for move_objects"`
	DY      float64         `json:"dy,omitempty" jsonschema:"Vertical delta for move_objects"`
	Locked  *bool           `json:"locked,omitempty" jsonschema:"Target lock state for set_locked"`
	Order   string          `json:"order,omitempty" jsonschema:"Reorder mode: front, back, forward, backward, or exact"`

	// Convenience fields for "connect".
	FromID     string `json:"fromId,omitempty" jsonschema:"Source object ID for connect"`
	ToID       string `json:"toId,omitempty" jsonschema:"Target object ID for connect"`
	FromSide   string `json:"fromSide,omitempty" jsonschema:"Source anchor side: top, right, bottom, left, or auto"`
	ToSide     string `json:"toSide,omitempty" jsonschema:"Target anchor side: top, right, bottom, left, or auto"`
	Label      string `json:"label,omitempty" jsonschema:"Optional connector label"`
	Routing    string `json:"routing,omitempty" jsonschema:"Connector routing: straight, curved, or elbow"`
	StartArrow string `json:"startArrow,omitempty" jsonschema:"Start arrowhead: none, arrow, or dot"`
	EndArrow   string `json:"endArrow,omitempty" jsonschema:"End arrowhead: none, arrow, or dot"`

	// Convenience fields for "add_card".
	X           float64            `json:"x,omitempty" jsonschema:"World X position for add_card"`
	Y           float64            `json:"y,omitempty" jsonschema:"World Y position for add_card"`
	Width       float64            `json:"width,omitempty" jsonschema:"Width for add_card (defaults to 280)"`
	Height      float64            `json:"height,omitempty" jsonschema:"Height for add_card (defaults to 180)"`
	FrameID     string             `json:"frameId,omitempty" jsonschema:"Optional parent frame ID for add_card"`
	CardKind    string             `json:"cardKind,omitempty" jsonschema:"Card kind for add_card: document, design, presentation, spreadsheet, media, browser, or url. To place a spreadsheet chart card, use cardKind 'spreadsheet' with target {mode: 'chart', chartId?, sheetName?}"`
	DocID       string             `json:"docId,omitempty" jsonschema:"Vault document ID for linked document/presentation/spreadsheet/browser card"`
	Asset       string             `json:"asset,omitempty" jsonschema:"Vault-relative assets/<file> path for media card"`
	URL         string             `json:"url,omitempty" jsonschema:"Inert URL for url/browser card (never fetched)"`
	Title       string             `json:"title,omitempty" jsonschema:"Display title for add_card"`
	Description string             `json:"description,omitempty" jsonschema:"Optional caption/description for add_card"`
	Target      *canvas.CardTarget `json:"target,omitempty" jsonschema:"Optional sub-target (slideId, headingSlug, spreadsheet {mode: 'range'|'chart', sheetName, rangeRef, chartId}, mediaKind/poster, or browserDocId/trailNodeId/annotationId/snapshotAsset/excerpt/anchorColor)"`
}

func (c canvasEditOp) toCanvasOp() (canvas.Op, error) {
	switch c.Op {
	case canvas.OpAddObject, canvas.OpAddStroke:
		if c.Object == nil {
			return canvas.Op{}, fmt.Errorf("%s requires object", c.Op)
		}
		obj := c.Object.toCanvasObject()
		if strings.TrimSpace(obj.ID) == "" {
			obj.ID = "obj_" + uuid.NewString()[:8]
		}
		return canvas.Op{Op: c.Op, Object: &obj}, nil

	case "connect":
		if strings.TrimSpace(c.FromID) == "" || strings.TrimSpace(c.ToID) == "" {
			return canvas.Op{}, fmt.Errorf("connect requires fromId and toId")
		}
		id := strings.TrimSpace(c.ID)
		if id == "" {
			id = "conn_" + uuid.NewString()[:8]
		}
		routing := strings.TrimSpace(c.Routing)
		if routing == "" {
			routing = "curved"
		}
		startArrow := strings.TrimSpace(c.StartArrow)
		if startArrow == "" {
			startArrow = "none"
		}
		endArrow := strings.TrimSpace(c.EndArrow)
		if endArrow == "" {
			endArrow = "arrow"
		}
		conn := &canvas.Object{
			ID:         id,
			Type:       canvas.TypeConnector,
			From:       &canvas.ConnectorEnd{ObjectID: strings.TrimSpace(c.FromID), Side: strings.TrimSpace(c.FromSide)},
			To:         &canvas.ConnectorEnd{ObjectID: strings.TrimSpace(c.ToID), Side: strings.TrimSpace(c.ToSide)},
			Label:      c.Label,
			Routing:    routing,
			StartArrow: startArrow,
			EndArrow:   endArrow,
		}
		return canvas.Op{Op: canvas.OpAddObject, Object: conn}, nil

	case "add_card":
		id := strings.TrimSpace(c.ID)
		if id == "" {
			id = "card_" + uuid.NewString()[:8]
		}
		w := c.Width
		if w == 0 {
			w = 280
		}
		h := c.Height
		if h == 0 {
			h = 180
		}
		kind := strings.TrimSpace(c.CardKind)
		if kind == "" {
			switch {
			case c.URL != "":
				kind = canvas.CardURL
			case c.Asset != "":
				kind = canvas.CardMedia
			case c.Target != nil && (strings.EqualFold(strings.TrimSpace(c.Target.Mode), "chart") ||
				strings.TrimSpace(c.Target.ChartID) != "" ||
				strings.TrimSpace(c.Target.SheetName) != "" ||
				strings.TrimSpace(c.Target.RangeRef) != ""):
				kind = canvas.CardSpreadsheet
			default:
				kind = canvas.CardDocument
			}
		}
		card := canvas.Object{
			ID:          id,
			Type:        canvas.TypeCard,
			X:           c.X,
			Y:           c.Y,
			Width:       w,
			Height:      h,
			FrameID:     c.FrameID,
			CardKind:    kind,
			DocID:       c.DocID,
			Asset:       c.Asset,
			URL:         c.URL,
			Title:       c.Title,
			Description: c.Description,
			Target:      c.Target,
		}.Clone()
		canvas.NormalizeCardObject(&card)
		return canvas.Op{Op: canvas.OpAddObject, Object: &card}, nil

	default:
		if c.Op == "restore_objects" || c.Op == "replace_objects" {
			return canvas.Op{}, fmt.Errorf("unsupported canvas operation %q", c.Op)
		}
		var objPtr *canvas.Object
		if c.Object != nil {
			obj := c.Object.toCanvasObject()
			objPtr = &obj
		}
		var rawPatch json.RawMessage
		if c.Patch != nil {
			encoded, err := json.Marshal(c.Patch)
			if err != nil {
				return canvas.Op{}, fmt.Errorf("patch must be JSON: %w", err)
			}
			rawPatch = encoded
		}
		return canvas.Op{
			Op:     c.Op,
			Object: objPtr,
			ID:     c.ID,
			Patch:  rawPatch,
			IDs:    c.IDs,
			DX:     c.DX,
			DY:     c.DY,
			Locked: c.Locked,
			Order:  c.Order,
		}, nil
	}
}

func registerCanvasTools(cat *toolCatalog, w *app.Workspace) {
	tool(cat, "canvas", "list_canvases", "List all Edzet Canvas boards (.edzet files with kind canvas) in the open vault or a specified project, with object counts and versions.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		pagination
		ProjectID string `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open vault"`
	}) (page[app.CanvasSummaryItem], error) {
		items, err := w.ListCanvases(ctx, in.ProjectID)
		return paginate(items, in.pagination, err)
	})

	tool(cat, "canvas", "create_canvas", "Create an Edzet Canvas board (.edzet file with kind canvas) in the open folder or a specified folder, optionally seeded with initial objects (notes, text, shapes, frames, connectors, cards). Text fields: text for text/note, label for shape/connector, title for frame/card. For spreadsheet chart cards, set cardKind 'spreadsheet', docId to the spreadsheet ID, and target {mode: 'chart', chartId?, sheetName?}.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ProjectID string              `json:"projectId,omitempty" jsonschema:"Workspace ID; omit for the open folder"`
		FolderID  *string             `json:"folderId,omitempty" jsonschema:"Direct subfolder ID; omit for the vault root"`
		Title     string              `json:"title" jsonschema:"Board title"`
		Objects   []canvasObjectInput `json:"objects,omitempty" jsonschema:"Optional initial objects to place on the board"`
	}) (canvasSummaryResult, error) {
		projectID, err := targetProject(ctx, w, in.ProjectID)
		if err != nil {
			return canvasSummaryResult{}, err
		}
		created, err := w.CreateCanvas(ctx, projectID, in.FolderID, in.Title)
		if err != nil {
			return canvasSummaryResult{}, err
		}
		if len(in.Objects) > 0 {
			ops := make([]canvas.Op, 0, len(in.Objects))
			for _, rawObj := range in.Objects {
				obj := rawObj.toCanvasObject()
				if strings.TrimSpace(obj.ID) == "" {
					obj.ID = "obj_" + uuid.NewString()[:8]
				}
				ops = append(ops, canvas.Op{Op: canvas.OpAddObject, Object: &obj})
			}
			applied, err := w.ApplyCanvasOps(ctx, created.ID, created.Version, "", ops)
			if err != nil {
				return canvasSummaryResult{}, err
			}
			created.Version = applied.Version
			created.UpdatedAt = applied.UpdatedAt
			created.Scene = applied.Scene
		}
		return formatCanvasSummary(created, false, 0, defaultCanvasObjectLimit), nil
	})

	tool(cat, "canvas", "get_canvas", "Read a canvas board's summary, bounds, version, and objects (paginated). Dense stroke point arrays are omitted unless includePoints is true.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID            string `json:"id" jsonschema:"Canvas document ID"`
		IncludePoints bool   `json:"includePoints,omitempty" jsonschema:"Include raw freehand stroke point arrays (default false)"`
		Offset        int    `json:"offset,omitempty" jsonschema:"Zero-based starting object index"`
		Limit         int    `json:"limit,omitempty" jsonschema:"Maximum objects to return (default 200, max 500)"`
		ObjectID      string `json:"objectId,omitempty" jsonschema:"Optional focus object ID for live desktop following"`
		FrameID       string `json:"frameId,omitempty" jsonschema:"Optional focus frame ID for live desktop following"`
	}) (canvasSummaryResult, error) {
		if in.Offset < 0 || in.Limit < 0 || in.Limit > maxCanvasObjectLimit {
			return canvasSummaryResult{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("offset must be nonnegative and limit must be 1 to %d", maxCanvasObjectLimit)}
		}
		limit := in.Limit
		if limit == 0 {
			limit = defaultCanvasObjectLimit
		}
		doc, err := w.GetCanvas(ctx, in.ID)
		if err != nil {
			return canvasSummaryResult{}, err
		}
		return formatCanvasSummary(doc, in.IncludePoints, in.Offset, limit), nil
	})

	tool(cat, "canvas", "edit_canvas", "Apply 1 to 100 atomic operations to a canvas board at the expected version: add_object, update_object, move_objects, delete_objects, add_stroke, erase_strokes, reorder_objects, set_locked, connect, or add_card. Text fields: text for text/note, label for shape/connector, title for frame/card. For spreadsheet chart cards, use cardKind 'spreadsheet' with docId and target {mode: 'chart', chartId?, sheetName?}.", func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
		ID         string         `json:"id" jsonschema:"Canvas document ID"`
		Version    int64          `json:"version" jsonschema:"Expected canvas version from edzet_get_canvas; a stale version is a conflict"`
		ObjectID   string         `json:"objectId,omitempty" jsonschema:"Optional focus object ID for live desktop following"`
		FrameID    string         `json:"frameId,omitempty" jsonschema:"Optional focus frame ID for live desktop following"`
		Operations []canvasEditOp `json:"operations" jsonschema:"1 to 100 atomic canvas operations"`
	}) (canvasEditResult, error) {
		if len(in.Operations) == 0 || len(in.Operations) > maxCanvasEditOps {
			return canvasEditResult{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("provide 1 to %d canvas operations", maxCanvasEditOps)}
		}
		ops := make([]canvas.Op, 0, len(in.Operations))
		for i, rawOp := range in.Operations {
			op, err := rawOp.toCanvasOp()
			if err != nil {
				return canvasEditResult{}, &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf("operations[%d]: %s", i, err)}
			}
			ops = append(ops, op)
		}
		res, err := w.ApplyCanvasOps(ctx, in.ID, in.Version, "", ops)
		if err != nil {
			return canvasEditResult{}, err
		}
		return canvasEditResult{
			ID:           res.ID,
			Version:      res.Version,
			UpdatedAt:    res.UpdatedAt,
			Summary:      canvas.Summary(res.Scene),
			AppliedCount: len(ops),
		}, nil
	})
}

func formatCanvasSummary(doc app.CanvasDocument, includePoints bool, offset, limit int) canvasSummaryResult {
	summary := canvas.Summary(doc.Scene)
	total := len(doc.Scene.Objects)
	start := min(offset, total)
	end := min(start+limit, total)
	objects := make([]canvas.Object, 0, end-start)
	for _, obj := range doc.Scene.Objects[start:end] {
		cloned := obj.Clone()
		if !includePoints && cloned.Type == canvas.TypeStroke {
			cloned.Points = nil
		}
		objects = append(objects, cloned)
	}
	res := canvasSummaryResult{
		ID:             doc.ID,
		ProjectID:      doc.ProjectID,
		FolderID:       doc.FolderID,
		Title:          doc.Title,
		Version:        doc.Version,
		UpdatedAt:      doc.UpdatedAt,
		ReadOnly:       doc.ReadOnly,
		ReadOnlyReason: doc.ReadOnlyReason,
		Corrupt:        doc.Corrupt,
		ErrorMessage:   doc.ErrorMessage,
		Meta:           doc.Scene.Meta,
		Summary:        summary,
		TotalObjects:   total,
		Offset:         start,
		Objects:        objects,
	}
	if end < total {
		next := end
		res.NextOffset = &next
	}
	return res
}
