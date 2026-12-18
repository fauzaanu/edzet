package canvas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path"
	"slices"
	"strings"

	"edzet/internal/vault"
)

// JSONCanvasImportReport summarizes non-fatal issues found while importing a
// JSON Canvas 1.0 (.canvas) file into an Edzet canvas board.
type JSONCanvasImportReport struct {
	Warnings        []string `json:"warnings"`
	UnresolvedPaths []string `json:"unresolvedPaths"`
	DanglingEdges   []string `json:"danglingEdges"`
}

// JSONCanvasExportItem describes one lossy downgrade, drop, or rounding event
// when exporting an Edzet canvas to JSON Canvas 1.0.
type JSONCanvasExportItem struct {
	ObjectID string `json:"objectId"`
	Type     string `json:"type"`
	Action   string `json:"action"` // dropped, downgraded, rounded
	Reason   string `json:"reason"`
}

// JSONCanvasExportReport details whether exporting a scene to JSON Canvas 1.0
// loses native fidelity (freehand strokes, shapes, free connector ends,
// coordinate rounding, rotation, rich targets, etc.).
type JSONCanvasExportReport struct {
	Lossy        bool                   `json:"lossy"`
	DroppedCount int                    `json:"droppedCount"`
	RoundedCount int                    `json:"roundedCount"`
	Warnings     []string               `json:"warnings"`
	Items        []JSONCanvasExportItem `json:"items"`
}

// JSON Canvas 1.0 preset color palette ("1" through "6").
var jsonCanvasPresetColors = map[string]struct {
	hex       string
	noteColor string
}{
	"1": {hex: "#fb464c", noteColor: "pink"},
	"2": {hex: "#e9973f", noteColor: "yellow"},
	"3": {hex: "#e0de71", noteColor: "yellow"},
	"4": {hex: "#44cf6e", noteColor: "green"},
	"5": {hex: "#53dfdd", noteColor: "blue"},
	"6": {hex: "#a882ff", noteColor: "purple"},
}

var noteColorToJCPreset = map[string]string{
	"pink":   "1",
	"yellow": "3",
	"green":  "4",
	"blue":   "5",
	"purple": "6",
}

type jcFile struct {
	Nodes []json.RawMessage `json:"nodes,omitempty"`
	Edges []json.RawMessage `json:"edges,omitempty"`
}

type jcNode struct {
	ID              string  `json:"id"`
	Type            string  `json:"type"`
	X               float64 `json:"x"`
	Y               float64 `json:"y"`
	Width           float64 `json:"width"`
	Height          float64 `json:"height"`
	Color           string  `json:"color,omitempty"`
	Text            string  `json:"text,omitempty"`
	File            string  `json:"file,omitempty"`
	Subpath         string  `json:"subpath,omitempty"`
	URL             string  `json:"url,omitempty"`
	Label           string  `json:"label,omitempty"`
	Background      string  `json:"background,omitempty"`
	BackgroundStyle string  `json:"backgroundStyle,omitempty"`
}

var jcNodeKnownKeys = map[string]struct{}{
	"id": {}, "type": {}, "x": {}, "y": {}, "width": {}, "height": {}, "color": {},
	"text": {}, "file": {}, "subpath": {}, "url": {}, "label": {}, "background": {}, "backgroundStyle": {},
}

type jcEdge struct {
	ID       string `json:"id"`
	FromNode string `json:"fromNode"`
	FromSide string `json:"fromSide,omitempty"`
	FromEnd  string `json:"fromEnd,omitempty"`
	ToNode   string `json:"toNode"`
	ToSide   string `json:"toSide,omitempty"`
	ToEnd    string `json:"toEnd,omitempty"`
	Color    string `json:"color,omitempty"`
	Label    string `json:"label,omitempty"`
}

var jcEdgeKnownKeys = map[string]struct{}{
	"id": {}, "fromNode": {}, "fromSide": {}, "fromEnd": {},
	"toNode": {}, "toSide": {}, "toEnd": {}, "color": {}, "label": {},
}

// ImportJSONCanvas imports a JSON Canvas 1.0 document (https://jsoncanvas.org/spec/1.0/)
// into an Edzet Scene. resolver maps file paths referenced by file/group nodes
// to vault document IDs or validated vault-relative asset paths; resolver may be nil.
// URLs in link nodes are stored as inert url cards and are never fetched.
func ImportJSONCanvas(raw []byte, resolver func(filePath string) (docID string, cardKind string, assetPath string, resolved bool)) (Scene, JSONCanvasImportReport, error) {
	report := JSONCanvasImportReport{
		Warnings:        []string{},
		UnresolvedPaths: []string{},
		DanglingEdges:   []string{},
	}
	if len(raw) > MaxCanvasBytes {
		return Scene{}, report, fmt.Errorf("JSON Canvas file exceeds maximum size of %d bytes", MaxCanvasBytes)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Scene{}, report, errors.New("JSON Canvas file must be a JSON object")
	}

	var topMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &topMap); err != nil {
		return Scene{}, report, fmt.Errorf("invalid JSON Canvas JSON: %w", err)
	}
	var parsed jcFile
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return Scene{}, report, fmt.Errorf("invalid JSON Canvas structure: %w", err)
	}
	if len(parsed.Nodes)+len(parsed.Edges) > MaxObjects {
		return Scene{}, report, fmt.Errorf("JSON Canvas exceeds maximum of %d objects", MaxObjects)
	}

	scene := NewScene()
	for k, v := range topMap {
		if k == "nodes" || k == "edges" {
			continue
		}
		if scene.Extra == nil {
			scene.Extra = make(map[string]json.RawMessage)
		}
		scene.Extra[k] = slices.Clone(v)
	}

	seenIDs := make(map[string]struct{}, len(parsed.Nodes)+len(parsed.Edges))
	nodeObjects := make(map[string]Object, len(parsed.Nodes))

	addUnresolved := func(p string) {
		if p != "" && !slices.Contains(report.UnresolvedPaths, p) {
			report.UnresolvedPaths = append(report.UnresolvedPaths, p)
		}
	}

	// Import nodes in original back-to-front stacking order.
	// Overlap alone NEVER establishes frameId membership.
	for i, rawNode := range parsed.Nodes {
		var node jcNode
		var extra map[string]json.RawMessage
		if err := unmarshalWithExtra(rawNode, &node, jcNodeKnownKeys, &extra); err != nil {
			return Scene{}, report, fmt.Errorf("nodes[%d]: %w", i, err)
		}
		if strings.TrimSpace(node.ID) == "" {
			return Scene{}, report, fmt.Errorf("nodes[%d]: id is required", i)
		}
		if _, dup := seenIDs[node.ID]; dup {
			return Scene{}, report, fmt.Errorf("duplicate node id %q", node.ID)
		}
		if err := validateCoord("x", node.X); err != nil {
			return Scene{}, report, fmt.Errorf("nodes[%d] (%s): %w", i, node.ID, err)
		}
		if err := validateCoord("y", node.Y); err != nil {
			return Scene{}, report, fmt.Errorf("nodes[%d] (%s): %w", i, node.ID, err)
		}
		if err := validateNonNegCoord("width", node.Width); err != nil {
			return Scene{}, report, fmt.Errorf("nodes[%d] (%s): %w", i, node.ID, err)
		}
		if err := validateNonNegCoord("height", node.Height); err != nil {
			return Scene{}, report, fmt.Errorf("nodes[%d] (%s): %w", i, node.ID, err)
		}

		obj := Object{
			ID:     node.ID,
			X:      node.X,
			Y:      node.Y,
			Width:  node.Width,
			Height: node.Height,
			Extra:  extra,
		}
		if node.Color != "" {
			obj.Style = styleFromJCColor(node.Color, node.Type)
			if obj.Extra == nil {
				obj.Extra = make(map[string]json.RawMessage)
			}
			// Preserve exact JSON Canvas color token for lossless re-export when unchanged.
			if rawColor, err := json.Marshal(node.Color); err == nil {
				obj.Extra["jcColor"] = rawColor
			}
		}

		switch node.Type {
		case "text":
			obj.Type = TypeNote
			obj.Text = node.Text
			obj.Dir = "auto"
		case "file":
			obj.Type = TypeCard
			filePath := strings.TrimSpace(node.File)
			if filePath == "" {
				return Scene{}, report, fmt.Errorf("nodes[%d] (%s): file node requires file path", i, node.ID)
			}
			base := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
			title := strings.TrimSuffix(base, path.Ext(base))
			if title == "" {
				title = base
			}
			obj.Title = title

			var docID, cardKind, assetPath string
			var resolved bool
			if resolver != nil {
				docID, cardKind, assetPath, resolved = resolver(filePath)
			}
			if resolved && cardKind == CardMedia && assetPath != "" {
				if _, err := vault.MediaName(assetPath); err == nil {
					obj.CardKind = CardMedia
					obj.Asset = assetPath
					obj.Title = base
					if media, ok := vault.MediaPath(path.Base(assetPath)); ok {
						obj.Target = &CardTarget{MediaKind: media.Kind}
					}
				} else {
					resolved = false
				}
			}
			if resolved && cardKind != CardMedia && docID != "" {
				if cardKind == "" {
					cardKind = CardDocument
				}
				obj.CardKind = cardKind
				obj.DocID = docID
				if sp := strings.TrimSpace(node.Subpath); sp != "" {
					obj.Target = parseJCSubpath(cardKind, sp)
				}
			} else if !resolved {
				// Leave card repairable without storing unvalidated filesystem paths in Asset.
				if _, ok := vault.MediaPath(base); ok {
					obj.CardKind = CardMedia
					obj.Title = base
				} else {
					obj.CardKind = CardDocument
				}
				obj.Description = filePath
				if sp := strings.TrimSpace(node.Subpath); sp != "" {
					obj.Target = parseJCSubpath(obj.CardKind, sp)
				}
				if obj.Extra == nil {
					obj.Extra = make(map[string]json.RawMessage)
				}
				if rawFile, err := json.Marshal(filePath); err == nil {
					obj.Extra["jcFile"] = rawFile
				}
				if node.Subpath != "" {
					if rawSub, err := json.Marshal(node.Subpath); err == nil {
						obj.Extra["jcSubpath"] = rawSub
					}
				}
				addUnresolved(filePath)
				report.Warnings = append(report.Warnings, fmt.Sprintf("file node %q references unresolved path %q", node.ID, filePath))
			}
		case "link":
			obj.Type = TypeCard
			obj.CardKind = CardURL
			rawURL := strings.TrimSpace(node.URL)
			if rawURL == "" {
				return Scene{}, report, fmt.Errorf("nodes[%d] (%s): link node requires url", i, node.ID)
			}
			if !IsSafeCardURL(rawURL) {
				return Scene{}, report, fmt.Errorf("nodes[%d] (%s): link url must use http:// or https://", i, node.ID)
			}
			obj.URL = rawURL
			if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
				obj.Title = u.Host
			} else {
				obj.Title = rawURL
			}
		case "group":
			obj.Type = TypeFrame
			obj.Title = node.Label
			obj.Dir = "auto"
			switch node.BackgroundStyle {
			case "", "cover", "ratio", "repeat":
				obj.BackgroundStyle = node.BackgroundStyle
			default:
				report.Warnings = append(report.Warnings, fmt.Sprintf("group %q has unknown backgroundStyle %q", node.ID, node.BackgroundStyle))
			}
			if bg := strings.TrimSpace(node.Background); bg != "" {
				var assetPath string
				var resolved bool
				if resolver != nil {
					_, kind, ap, ok := resolver(bg)
					if ok && kind == CardMedia && ap != "" {
						if _, err := vault.MediaName(ap); err == nil {
							assetPath = ap
							resolved = true
						}
					}
				}
				if !resolved {
					// Also accept a direct literal "assets/<file>" path if valid.
					if _, err := vault.MediaName(bg); err == nil {
						assetPath = bg
						resolved = true
					}
				}
				if resolved {
					obj.Background = assetPath
				} else {
					addUnresolved(bg)
					report.Warnings = append(report.Warnings, fmt.Sprintf("group %q background %q could not be resolved to vault media", node.ID, bg))
				}
			}
		default:
			if strings.TrimSpace(node.Type) == "" {
				return Scene{}, report, fmt.Errorf("nodes[%d] (%s): type is required", i, node.ID)
			}
			// Preserve unknown node types safely in the scene.
			obj.Type = node.Type
			report.Warnings = append(report.Warnings, fmt.Sprintf("preserved unknown JSON Canvas node type %q on %q", node.Type, node.ID))
		}

		seenIDs[obj.ID] = struct{}{}
		nodeObjects[obj.ID] = obj
		scene.Objects = append(scene.Objects, obj)
	}

	byID := indexByID(scene.Objects)

	// Import edges as connectors.
	for i, rawEdge := range parsed.Edges {
		var edge jcEdge
		var extra map[string]json.RawMessage
		if err := unmarshalWithExtra(rawEdge, &edge, jcEdgeKnownKeys, &extra); err != nil {
			return Scene{}, report, fmt.Errorf("edges[%d]: %w", i, err)
		}
		if strings.TrimSpace(edge.ID) == "" {
			return Scene{}, report, fmt.Errorf("edges[%d]: id is required", i)
		}
		if _, dup := seenIDs[edge.ID]; dup {
			return Scene{}, report, fmt.Errorf("duplicate edge id %q", edge.ID)
		}
		if strings.TrimSpace(edge.FromNode) == "" || strings.TrimSpace(edge.ToNode) == "" {
			return Scene{}, report, fmt.Errorf("edges[%d] (%s): fromNode and toNode are required", i, edge.ID)
		}

		fromSide := normalizeJCSide(edge.FromSide)
		toSide := normalizeJCSide(edge.ToSide)
		startArrow := normalizeJCEnd(edge.FromEnd, "none")
		endArrow := normalizeJCEnd(edge.ToEnd, "arrow")

		fromEnd := &ConnectorEnd{Side: fromSide}
		toEnd := &ConnectorEnd{Side: toSide}

		_, fromExists := nodeObjects[edge.FromNode]
		_, toExists := nodeObjects[edge.ToNode]

		if fromExists {
			fromEnd.ObjectID = edge.FromNode
		} else {
			report.DanglingEdges = append(report.DanglingEdges, fmt.Sprintf("%s (missing fromNode %s)", edge.ID, edge.FromNode))
			report.Warnings = append(report.Warnings, fmt.Sprintf("edge %q references missing fromNode %q", edge.ID, edge.FromNode))
		}
		if toExists {
			toEnd.ObjectID = edge.ToNode
		} else {
			report.DanglingEdges = append(report.DanglingEdges, fmt.Sprintf("%s (missing toNode %s)", edge.ID, edge.ToNode))
			report.Warnings = append(report.Warnings, fmt.Sprintf("edge %q references missing toNode %q", edge.ID, edge.ToNode))
		}

		conn := Object{
			ID:         edge.ID,
			Type:       TypeConnector,
			From:       fromEnd,
			To:         toEnd,
			Label:      edge.Label,
			Routing:    "curved",
			StartArrow: startArrow,
			EndArrow:   endArrow,
			Extra:      extra,
		}
		if edge.Color != "" {
			conn.Style = styleFromJCColor(edge.Color, "edge")
			if conn.Extra == nil {
				conn.Extra = make(map[string]json.RawMessage)
			}
			if rawColor, err := json.Marshal(edge.Color); err == nil {
				conn.Extra["jcColor"] = rawColor
			}
		}
		updateConnectorGeometry(&conn, scene.Objects, byID)
		seenIDs[conn.ID] = struct{}{}
		scene.Objects = append(scene.Objects, conn)
	}

	if err := ValidateScene(scene); err != nil {
		return Scene{}, report, err
	}
	return scene, report, nil
}

// InspectJSONCanvasExport analyzes scene without writing or mutating it and
// reports every lossy aspect of exporting to JSON Canvas 1.0.
func InspectJSONCanvasExport(scene Scene) JSONCanvasExportReport {
	_, report, _ := buildJSONCanvasExport(scene, nil)
	return report
}

// ExportJSONCanvas encodes scene to JSON Canvas 1.0 format without mutating scene.
func ExportJSONCanvas(scene Scene) ([]byte, JSONCanvasExportReport, error) {
	return ExportJSONCanvasWithResolver(scene, nil)
}

// ExportJSONCanvasWithResolver encodes scene to JSON Canvas 1.0, using
// resolvePath(docID) when provided to turn vault document IDs into vault-relative
// file paths (e.g. "Notes/Plan.edzet").
func ExportJSONCanvasWithResolver(scene Scene, resolvePath func(docID string) string) ([]byte, JSONCanvasExportReport, error) {
	return buildJSONCanvasExport(scene, resolvePath)
}

func buildJSONCanvasExport(scene Scene, resolvePath func(docID string) string) ([]byte, JSONCanvasExportReport, error) {
	report := JSONCanvasExportReport{
		Warnings: []string{},
		Items:    []JSONCanvasExportItem{},
	}
	addWarning := func(msg string) {
		if !slices.Contains(report.Warnings, msg) {
			report.Warnings = append(report.Warnings, msg)
		}
	}
	addItem := func(obj Object, action, reason string) {
		report.Lossy = true
		report.Items = append(report.Items, JSONCanvasExportItem{
			ObjectID: obj.ID,
			Type:     obj.Type,
			Action:   action,
			Reason:   reason,
		})
	}

	nodes := make([]json.RawMessage, 0, len(scene.Objects))
	edges := make([]json.RawMessage, 0)
	exportedNodes := make(map[string]bool, len(scene.Objects))

	roundCoord := func(obj Object) (int, int, int, int) {
		rx := int(math.Round(obj.X))
		ry := int(math.Round(obj.Y))
		rw := int(math.Round(obj.Width))
		rh := int(math.Round(obj.Height))
		if float64(rx) != obj.X || float64(ry) != obj.Y || float64(rw) != obj.Width || float64(rh) != obj.Height {
			report.RoundedCount++
			addItem(obj, "rounded", "fractional coordinates rounded to integers for JSON Canvas 1.0")
			addWarning("Fractional coordinates were rounded to integers (JSON Canvas 1.0 requires integer coordinates).")
		}
		return rx, ry, rw, rh
	}

	// First pass: export non-connector objects as JSON Canvas nodes.
	for _, obj := range scene.Objects {
		if obj.Type == TypeConnector {
			continue
		}
		if obj.Type == TypeStroke {
			report.DroppedCount++
			addItem(obj, "dropped", "freehand ink strokes are not supported in JSON Canvas 1.0")
			addWarning("Freehand strokes cannot be represented in JSON Canvas 1.0 and will be omitted.")
			continue
		}

		extra := exportableExtra(obj.Extra)
		if obj.Rotation != 0 {
			addItem(obj, "downgraded", "object rotation is not supported in JSON Canvas 1.0")
			addWarning("Object rotation is not supported in JSON Canvas 1.0 and will be reset to 0.")
		}
		if obj.Locked {
			addItem(obj, "downgraded", "locked state is not part of JSON Canvas 1.0")
		}
		if obj.FrameID != "" {
			addItem(obj, "downgraded", "explicit frame membership (frameId) is not part of JSON Canvas 1.0")
		}

		x, y, w, h := roundCoord(obj)
		color := jcColorFromObject(obj)

		switch obj.Type {
		case TypeNote:
			m := map[string]any{
				"id":     obj.ID,
				"type":   "text",
				"x":      x,
				"y":      y,
				"width":  w,
				"height": h,
				"text":   obj.Text,
			}
			if color != "" {
				m["color"] = color
			}
			raw, err := marshalMapWithExtra(m, extra)
			if err != nil {
				return nil, report, err
			}
			nodes = append(nodes, raw)
			exportedNodes[obj.ID] = true

		case TypeText:
			m := map[string]any{
				"id":     obj.ID,
				"type":   "text",
				"x":      x,
				"y":      y,
				"width":  w,
				"height": h,
				"text":   obj.Text,
			}
			if color != "" {
				m["color"] = color
			}
			raw, err := marshalMapWithExtra(m, extra)
			if err != nil {
				return nil, report, err
			}
			nodes = append(nodes, raw)
			exportedNodes[obj.ID] = true

		case TypeShape:
			addItem(obj, "downgraded", fmt.Sprintf("shape (%s) exported as a plain text node", obj.Shape))
			addWarning("Vector shapes are exported as text nodes because JSON Canvas 1.0 does not support shape geometry.")
			m := map[string]any{
				"id":     obj.ID,
				"type":   "text",
				"x":      x,
				"y":      y,
				"width":  w,
				"height": h,
				"text":   obj.Label,
			}
			if color != "" {
				m["color"] = color
			}
			raw, err := marshalMapWithExtra(m, extra)
			if err != nil {
				return nil, report, err
			}
			nodes = append(nodes, raw)
			exportedNodes[obj.ID] = true

		case TypeFrame:
			m := map[string]any{
				"id":     obj.ID,
				"type":   "group",
				"x":      x,
				"y":      y,
				"width":  w,
				"height": h,
			}
			if obj.Title != "" {
				m["label"] = obj.Title
			}
			if obj.Background != "" {
				m["background"] = obj.Background
			}
			if obj.BackgroundStyle != "" {
				m["backgroundStyle"] = obj.BackgroundStyle
			}
			if color != "" {
				m["color"] = color
			}
			raw, err := marshalMapWithExtra(m, extra)
			if err != nil {
				return nil, report, err
			}
			nodes = append(nodes, raw)
			exportedNodes[obj.ID] = true

		case TypeCard:
			if obj.CardKind == CardURL || (obj.CardKind == CardBrowser && strings.TrimSpace(obj.URL) != "") {
				if obj.CardKind == CardBrowser || (obj.Target != nil && (obj.Target.BrowserDocID != "" || obj.Target.TrailNodeID != "" || obj.Target.AnnotationID != "" || obj.Target.SnapshotAsset != "" || obj.Target.Excerpt != "")) {
					addItem(obj, "downgraded", "browser/web card metadata (snapshots, trail links, or annotations) downgraded to plain JSON Canvas link")
					addWarning("Browser cards (snapshots, trail links, and annotations) were simplified to plain JSON Canvas link nodes.")
				}
				m := map[string]any{
					"id":     obj.ID,
					"type":   "link",
					"x":      x,
					"y":      y,
					"width":  w,
					"height": h,
					"url":    obj.URL,
				}
				if color != "" {
					m["color"] = color
				}
				raw, err := marshalMapWithExtra(m, extra)
				if err != nil {
					return nil, report, err
				}
				nodes = append(nodes, raw)
				exportedNodes[obj.ID] = true
				continue
			}
			if obj.CardKind == CardBrowser {
				addItem(obj, "downgraded", "browser trail card exported as a file node in JSON Canvas 1.0")
				addWarning("Browser cards (snapshots, trail links, and annotations) were simplified for JSON Canvas 1.0.")
			}

			filePath := ""
			switch {
			case obj.CardKind == CardMedia && obj.Asset != "":
				filePath = obj.Asset
			case obj.DocID != "" && resolvePath != nil:
				filePath = resolvePath(obj.DocID)
			}
			if filePath == "" {
				if rawFile, ok := obj.Extra["jcFile"]; ok {
					_ = json.Unmarshal(rawFile, &filePath)
				}
			}
			if filePath == "" {
				if safeTitle := sanitizeJCFilename(obj.Title); safeTitle != "" {
					filePath = safeTitle + ".edzet"
				} else if obj.DocID != "" {
					filePath = obj.DocID + ".edzet"
				} else {
					filePath = obj.ID + ".edzet"
				}
			}
			m := map[string]any{
				"id":     obj.ID,
				"type":   "file",
				"x":      x,
				"y":      y,
				"width":  w,
				"height": h,
				"file":   filePath,
			}
			if subpath, downgraded := formatJCSubpath(obj); subpath != "" {
				m["subpath"] = subpath
				if downgraded {
					addItem(obj, "downgraded", "rich Edzet card target simplified to JSON Canvas subpath")
					addWarning("Rich card targets (pinned slides or spreadsheet ranges) were simplified to JSON Canvas subpath strings.")
				}
			} else if obj.Target != nil && (obj.Target.SlideID != "" || obj.Target.RangeRef != "" || obj.Target.SheetName != "" || obj.Target.ChartID != "" || obj.Target.Poster != "") {
				addItem(obj, "downgraded", "rich Edzet card target metadata cannot be fully represented in JSON Canvas 1.0")
				addWarning("Rich card targets (pinned slides, spreadsheet ranges/charts, or media posters) cannot be fully represented in JSON Canvas 1.0.")
			}
			if color != "" {
				m["color"] = color
			}
			raw, err := marshalMapWithExtra(m, extra)
			if err != nil {
				return nil, report, err
			}
			nodes = append(nodes, raw)
			exportedNodes[obj.ID] = true

		default:
			report.DroppedCount++
			addItem(obj, "dropped", fmt.Sprintf("unknown object type %q is not supported in JSON Canvas 1.0", obj.Type))
			addWarning("Unknown object types cannot be represented in JSON Canvas 1.0 and will be omitted.")
		}
	}

	// Second pass: export connectors whose endpoints both attach to exported nodes.
	for _, obj := range scene.Objects {
		if obj.Type != TypeConnector {
			continue
		}
		if obj.From == nil || obj.To == nil ||
			obj.From.ObjectID == "" || obj.To.ObjectID == "" ||
			!exportedNodes[obj.From.ObjectID] || !exportedNodes[obj.To.ObjectID] {
			report.DroppedCount++
			addItem(obj, "dropped", "connectors with free or unexported endpoints cannot be represented in JSON Canvas 1.0")
			addWarning("Connectors with floating endpoints (or attached to dropped objects) cannot be represented in JSON Canvas 1.0 and will be omitted.")
			continue
		}
		if obj.StartArrow == "dot" || obj.EndArrow == "dot" {
			addItem(obj, "downgraded", "dot connector endpoints are exported as none/arrow in JSON Canvas 1.0")
			addWarning("Connector dot endpoints are simplified for JSON Canvas 1.0.")
		}
		if obj.Routing == "straight" || obj.Routing == "elbow" {
			addItem(obj, "downgraded", fmt.Sprintf("connector routing (%s) is not stored in JSON Canvas 1.0", obj.Routing))
		}
		m := map[string]any{
			"id":       obj.ID,
			"fromNode": obj.From.ObjectID,
			"toNode":   obj.To.ObjectID,
		}
		if side := exportJCSide(obj.From.Side); side != "" {
			m["fromSide"] = side
		}
		if side := exportJCSide(obj.To.Side); side != "" {
			m["toSide"] = side
		}
		if end := exportJCEnd(obj.StartArrow); end != "" && end != "none" {
			m["fromEnd"] = end
		}
		if end := exportJCEnd(obj.EndArrow); end != "" && end != "arrow" {
			m["toEnd"] = end
		}
		if obj.Label != "" {
			m["label"] = obj.Label
		}
		if color := jcColorFromObject(obj); color != "" {
			m["color"] = color
		}
		raw, err := marshalMapWithExtra(m, exportableExtra(obj.Extra))
		if err != nil {
			return nil, report, err
		}
		edges = append(edges, raw)
	}

	outMap := map[string]any{
		"nodes": nodes,
		"edges": edges,
	}
	raw, err := marshalMapWithExtra(outMap, scene.Extra)
	if err != nil {
		return nil, report, err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return raw, report, nil
	}
	pretty.WriteByte('\n')
	return pretty.Bytes(), report, nil
}

func styleFromJCColor(color, nodeType string) *Style {
	color = strings.TrimSpace(color)
	if color == "" {
		return nil
	}
	if preset, ok := jsonCanvasPresetColors[color]; ok {
		if nodeType == "text" {
			return &Style{NoteColor: preset.noteColor, FillColor: preset.hex}
		}
		return &Style{StrokeColor: preset.hex}
	}
	if nodeType == "text" {
		return &Style{FillColor: color}
	}
	return &Style{StrokeColor: color}
}

func sanitizeJCFilename(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, "\\", "-")
	s = strings.ReplaceAll(s, "..", "_")
	s = strings.Trim(s, ". ")
	return s
}

func jcColorFromObject(obj Object) string {
	if obj.Extra != nil {
		if raw, ok := obj.Extra["jcColor"]; ok {
			var c string
			if json.Unmarshal(raw, &c) == nil && c != "" {
				return c
			}
		}
	}
	if obj.Style == nil {
		return ""
	}
	if obj.Style.NoteColor != "" {
		if preset, ok := noteColorToJCPreset[strings.ToLower(obj.Style.NoteColor)]; ok {
			return preset
		}
	}
	if obj.Type == TypeConnector || obj.Type == TypeFrame {
		if obj.Style.StrokeColor != "" {
			return obj.Style.StrokeColor
		}
	}
	if obj.Style.FillColor != "" {
		return obj.Style.FillColor
	}
	return obj.Style.StrokeColor
}

func parseJCSubpath(cardKind, subpath string) *CardTarget {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(subpath), "#"))
	if trimmed == "" {
		return nil
	}
	switch cardKind {
	case CardPresentation:
		if id, ok := strings.CutPrefix(trimmed, "slide:"); ok {
			return &CardTarget{Mode: "slide", SlideID: strings.TrimSpace(id)}
		}
		return &CardTarget{Mode: "slide", SlideTitle: trimmed}
	case CardSpreadsheet:
		if sheet, rest, ok := strings.Cut(trimmed, "!"); ok {
			sheetName := strings.Trim(strings.TrimSpace(sheet), "'")
			rest = strings.TrimSpace(rest)
			if chartID, isChart := strings.CutPrefix(rest, "chart:"); isChart {
				return &CardTarget{Mode: "chart", SheetName: sheetName, ChartID: strings.TrimSpace(chartID)}
			}
			return &CardTarget{SheetName: sheetName, RangeRef: rest}
		}
		if chartID, isChart := strings.CutPrefix(trimmed, "chart:"); isChart {
			return &CardTarget{Mode: "chart", ChartID: strings.TrimSpace(chartID)}
		}
		return &CardTarget{SheetName: trimmed}
	default:
		return &CardTarget{
			Mode:        "heading",
			HeadingText: trimmed,
			HeadingSlug: vault.HeadingSlug(trimmed),
		}
	}
}

func formatJCSubpath(obj Object) (string, bool) {
	if obj.Target == nil {
		if obj.Extra != nil {
			if raw, ok := obj.Extra["jcSubpath"]; ok {
				var sp string
				if json.Unmarshal(raw, &sp) == nil && sp != "" {
					return sp, false
				}
			}
		}
		return "", false
	}
	switch obj.CardKind {
	case CardDocument:
		if obj.Target.Mode == "heading" {
			if obj.Target.HeadingText != "" {
				return "#" + obj.Target.HeadingText, false
			}
			if obj.Target.HeadingSlug != "" {
				return "#" + obj.Target.HeadingSlug, false
			}
		}
	case CardPresentation:
		if obj.Target.Mode == "slide" {
			if obj.Target.SlideID != "" {
				return "#slide:" + obj.Target.SlideID, true
			}
			if obj.Target.SlideTitle != "" {
				return "#" + obj.Target.SlideTitle, true
			}
		}
	case CardSpreadsheet:
		if obj.Target.Mode == "chart" || obj.Target.ChartID != "" {
			if obj.Target.SheetName != "" && obj.Target.ChartID != "" {
				return "#" + obj.Target.SheetName + "!chart:" + obj.Target.ChartID, true
			}
			if obj.Target.ChartID != "" {
				return "#chart:" + obj.Target.ChartID, true
			}
		}
		if obj.Target.SheetName != "" && obj.Target.RangeRef != "" {
			return "#" + obj.Target.SheetName + "!" + obj.Target.RangeRef, true
		}
		if obj.Target.SheetName != "" {
			return "#" + obj.Target.SheetName, true
		}
		if obj.Target.RangeRef != "" {
			return "#" + obj.Target.RangeRef, true
		}
	}
	return "", false
}

func normalizeJCSide(side string) string {
	switch strings.ToLower(strings.TrimSpace(side)) {
	case "top", "right", "bottom", "left":
		return strings.ToLower(strings.TrimSpace(side))
	default:
		return "auto"
	}
}

func exportJCSide(side string) string {
	switch strings.ToLower(strings.TrimSpace(side)) {
	case "top", "right", "bottom", "left":
		return strings.ToLower(strings.TrimSpace(side))
	default:
		return ""
	}
}

func normalizeJCEnd(end, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(end)) {
	case "none", "arrow":
		return strings.ToLower(strings.TrimSpace(end))
	default:
		return fallback
	}
}

func exportJCEnd(end string) string {
	switch strings.ToLower(strings.TrimSpace(end)) {
	case "none", "arrow":
		return strings.ToLower(strings.TrimSpace(end))
	default:
		return "none"
	}
}

// exportableExtra strips internal jc* helper keys so only genuine third-party
// unknown fields are re-emitted on JSON Canvas export.
func exportableExtra(extra map[string]json.RawMessage) map[string]json.RawMessage {
	if len(extra) == 0 {
		return nil
	}
	var out map[string]json.RawMessage
	for k, v := range extra {
		if k == "jcColor" || k == "jcFile" || k == "jcSubpath" {
			continue
		}
		if out == nil {
			out = make(map[string]json.RawMessage)
		}
		out[k] = slices.Clone(v)
	}
	return out
}

func marshalMapWithExtra(fields map[string]any, extra map[string]json.RawMessage) (json.RawMessage, error) {
	if len(extra) > 0 {
		merged := make(map[string]any, len(fields)+len(extra))
		for k, v := range extra {
			if _, exists := fields[k]; !exists {
				merged[k] = json.RawMessage(v)
			}
		}
		for k, v := range fields {
			merged[k] = v
		}
		fields = merged
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(fields); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}
