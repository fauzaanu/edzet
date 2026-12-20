package design

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

type Op struct {
	ContextDocs []string       `json:"contextDocs,omitempty"`
	Op          string         `json:"op"`
	ID          string         `json:"id,omitempty"`
	IDs         []string       `json:"ids,omitempty"`
	Layer       *Layer         `json:"layer,omitempty"`
	Patch       map[string]any `json:"patch,omitempty"`
	Align       string         `json:"align,omitempty"`
	Axis        string         `json:"axis,omitempty"`
	Scene       *Scene         `json:"scene,omitempty"`
}

// ApplyOps owns the mutable slice. Patches replace values, including nested
// styles, without mutating old pointers. One inverse restores the whole batch.
func ApplyOps(original Scene, ops []Op) (Scene, []Op, error) {
	if len(ops) < 1 || len(ops) > 500 {
		return Scene{}, nil, fmt.Errorf("expected 1–500 operations")
	}
	s := original
	s.Layers = slices.Clone(s.Layers)
	for i, op := range ops {
		if err := s.apply(op); err != nil {
			return Scene{}, nil, fmt.Errorf("operation %d: %w", i, err)
		}
		if len(s.Layers) > 500 {
			return Scene{}, nil, fmt.Errorf("too many layers")
		}
	}
	if err := s.Validate(); err != nil {
		return Scene{}, nil, err
	}
	return s, []Op{{Op: "restore_scene", Scene: &original}}, nil
}

func patch[T any](v *T, fields map[string]any) error {
	if len(fields) == 0 {
		return fmt.Errorf("missing patch")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var obj Extra
	if err = json.Unmarshal(data, &obj); err != nil {
		return err
	}
	for k, value := range fields {
		if strings.EqualFold(k, "id") || strings.EqualFold(k, "kind") {
			return fmt.Errorf("cannot patch %s", k)
		}
		obj[k], err = json.Marshal(value)
		if err != nil {
			return err
		}
	}
	data, err = json.Marshal(obj)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func (s *Scene) apply(o Op) error {
	idx := map[string]int{}
	for i, l := range s.Layers {
		idx[l.ID] = i
	}
	index, found := idx[o.ID]
	selected := map[string]bool{}
	var items []*Layer
	for _, id := range o.IDs {
		i, ok := idx[id]
		if !ok || selected[id] {
			return fmt.Errorf("unknown or repeated layer %q", id)
		}
		selected[id] = true
		items = append(items, &s.Layers[i])
	}
	childOf := func(l Layer, parents map[string]bool) bool {
		for n, p := 0, l.ParentID; p != "" && n < len(s.Layers); n++ {
			if parents[p] {
				return true
			}
			i, ok := idx[p]
			if !ok {
				break
			}
			p = s.Layers[i].ParentID
		}
		return false
	}
	transform := func(before, after Layer) {
		if before.Kind != "group" || before.Width <= 0 || before.Height <= 0 {
			return
		}
		sx, sy := after.Width/before.Width, after.Height/before.Height
		parents := map[string]bool{before.ID: true}
		for i, l := range s.Layers {
			if childOf(l, parents) {
				l.X = after.X + (l.X-before.X)*sx
				l.Y = after.Y + (l.Y-before.Y)*sy
				scaleLayer(&l, sx, sy)
				s.Layers[i] = l
			}
		}
	}
	switch o.Op {
	case "set_context_docs":
		s.ContextDocs = o.ContextDocs
	case "restore_scene":
		if o.Scene == nil {
			return fmt.Errorf("missing undo state")
		}
		*s = *o.Scene
		s.Layers = slices.Clone(s.Layers)
		s.retainLegacyEffects()
	case "add_layer":
		if o.Layer == nil {
			return fmt.Errorf("missing layer")
		}
		s.Layers = append(s.Layers, *o.Layer)
	case "update_artboard":
		return patch(&s.Artboard, o.Patch)
	case "update_layer", "ungroup_layer", "apply_smart_scrim":
		if !found {
			return fmt.Errorf("missing layer %q", o.ID)
		}
		l := s.Layers[index]
		if o.Op == "update_layer" {
			if err := patch(&s.Layers[index], o.Patch); err != nil {
				return err
			}
			if next := s.Layers[index].Effects; next != nil && l.Effects != nil {
				next.legacyTone = l.Effects.legacyTone
			}
			transform(l, s.Layers[index])
			return nil
		}
		if o.Op == "apply_smart_scrim" {
			if l.Kind != "text" {
				return fmt.Errorf("select a text layer")
			}
			scrim := BuildSmartScrim(l)
			if existing, ok := idx[scrim.ID]; ok {
				if s.Layers[existing].Kind != "rect" || s.Layers[existing].Name != scrim.Name {
					return fmt.Errorf("scrim id in use")
				}
				scrim.Extra = s.Layers[existing].Extra
				s.Layers = slices.Delete(s.Layers, existing, existing+1)
				if existing < index {
					index--
				}
				s.Layers = slices.Insert(s.Layers, index, scrim)
			} else {
				s.Layers = slices.Insert(s.Layers, index, scrim)
			}
			return nil
		}
		if l.Kind != "group" {
			return fmt.Errorf("expected group")
		}
		for i := range s.Layers {
			v := &s.Layers[i]
			if v.ParentID == l.ID {
				dx, dy := v.X+v.Width/2-l.X-l.Width/2, v.Y+v.Height/2-l.Y-l.Height/2
				sn, cs := math.Sincos(l.Rotation * math.Pi / 180)
				nx, ny := dx*cs-dy*sn-dx, dx*sn+dy*cs-dy
				old := *v
				v.X += nx
				v.Y += ny
				v.Rotation += l.Rotation
				v.ParentID = l.ParentID
				v.Opacity *= l.Opacity
				v.Visible = v.Visible && l.Visible
				v.Locked = v.Locked || l.Locked
				if (v.BlendMode == "" || v.BlendMode == "normal") && l.BlendMode != "" {
					v.BlendMode = l.BlendMode
				}
				transform(old, *v)
			}
		}
		s.Layers = slices.Delete(s.Layers, index, index+1)
	case "delete_layers":
		if len(items) == 0 {
			return fmt.Errorf("select layers")
		}
		var keep []Layer
		for _, l := range s.Layers {
			if !selected[l.ID] && !childOf(l, selected) {
				keep = append(keep, l)
			}
		}
		s.Layers = keep
	case "reorder_layers":
		if len(items) != len(s.Layers) {
			return fmt.Errorf("supply all ids in back-to-front order")
		}
		order := make([]Layer, len(items))
		for i, l := range items {
			order[i] = *l
		}
		s.Layers = order
	case "group_layers", "align_layers", "distribute_layers":
		if len(items) < 2 {
			return fmt.Errorf("select at least two siblings")
		}
		first := items[0]
		x, y, right, bottom := first.X, first.Y, first.X+first.Width, first.Y+first.Height
		for _, l := range items {
			if l.ParentID != first.ParentID {
				return fmt.Errorf("select siblings")
			}
			x = min(x, l.X)
			y = min(y, l.Y)
			right = max(right, l.X+l.Width)
			bottom = max(bottom, l.Y+l.Height)
		}
		switch o.Op {
		case "group_layers":
			g := Layer{ID: o.ID, Kind: "group", Name: "Group", ParentID: first.ParentID, X: x, Y: y, Width: right - x, Height: bottom - y, Opacity: 1, Visible: true}
			top := 0
			for _, l := range items {
				l.ParentID = o.ID
				if i := idx[l.ID]; i > top {
					top = i
				}
			}
			s.Layers = slices.Insert(s.Layers, top+1, g)
		case "align_layers":
			for _, l := range items {
				old := *l
				switch o.Align {
				case "left":
					l.X = x
				case "right":
					l.X = right - l.Width
				case "center":
					l.X = (x + right - l.Width) / 2
				case "top":
					l.Y = y
				case "bottom":
					l.Y = bottom - l.Height
				case "middle":
					l.Y = (y + bottom - l.Height) / 2
				default:
					return fmt.Errorf("unknown alignment")
				}
				transform(old, *l)
			}
		case "distribute_layers":
			if len(items) < 3 || !one(o.Axis, "x", "y") {
				return fmt.Errorf("select at least three layers and axis x or y")
			}
			vertical := o.Axis == "y"
			coord := func(l *Layer) float64 {
				if vertical {
					return l.Y
				}
				return l.X
			}
			size := func(l *Layer) float64 {
				if vertical {
					return l.Height
				}
				return l.Width
			}
			slices.SortStableFunc(items, func(a, b *Layer) int { return cmp.Compare(coord(a), coord(b)) })
			pos := coord(items[0])
			gap := coord(items[len(items)-1]) - pos
			for _, l := range items[:len(items)-1] {
				gap -= size(l)
			}
			gap /= float64(len(items) - 1)
			for _, l := range items {
				old := *l
				if vertical {
					l.Y = pos
				} else {
					l.X = pos
				}
				transform(old, *l)
				pos += size(l) + gap
			}
		}
	default:
		return fmt.Errorf("unsupported operation %q", o.Op)
	}
	return nil
}

// ImageEditOps keeps the source's group, crop, transform, mask and styling.
// Reordering in the same batch gives a new variant a single undo step.
func ImageEditOps(s Scene, id, src, newID string) ([]Op, error) {
	index := slices.IndexFunc(s.Layers, func(l Layer) bool { return l.ID == id })
	if index < 0 || s.Layers[index].Kind != "image" {
		return nil, fmt.Errorf("select an image layer")
	}
	if newID == "" {
		return []Op{{Op: "update_layer", ID: id, Patch: map[string]any{"src": src}}}, nil
	}
	layer := s.Layers[index]
	layer.ID, layer.Name, layer.Src = newID, cmp.Or(layer.Name, "Image")+" · Edit", src
	ids := make([]string, 0, len(s.Layers)+1)
	for i, l := range s.Layers {
		ids = append(ids, l.ID)
		if i == index {
			ids = append(ids, newID)
		}
	}
	return []Op{{Op: "add_layer", Layer: &layer}, {Op: "reorder_layers", IDs: ids}}, nil
}

// CutoutOps inserts full-frame planes immediately above the source, in
// back-to-front order. Children keep artboard coordinates, so rotation belongs
// on the children only. The group inherits the original parent transform.
func CutoutOps(s Scene, source Layer, groupID, name string, hide bool, planes []Layer) []Op {
	group := Layer{ID: groupID, Kind: "group", Name: name, ParentID: source.ParentID, X: source.X, Y: source.Y, Width: source.Width, Height: source.Height, Opacity: 1, Visible: true}
	ops := []Op{{Op: "add_layer", Layer: &group}}
	if hide {
		ops = append(ops, Op{Op: "update_layer", ID: source.ID, Patch: map[string]any{"visible": false}})
	}
	for _, plane := range planes {
		layer := source
		layer.ID, layer.Name, layer.Src, layer.ParentID = plane.ID, plane.Name, plane.Src, groupID
		layer.Mask, layer.Visible = nil, true
		ops = append(ops, Op{Op: "add_layer", Layer: &layer})
	}
	ids := make([]string, 0, len(s.Layers)+len(planes)+1)
	for _, l := range s.Layers {
		ids = append(ids, l.ID)
		if l.ID == source.ID {
			for _, plane := range planes {
				ids = append(ids, plane.ID)
			}
			ids = append(ids, groupID)
		}
	}
	return append(ops, Op{Op: "reorder_layers", IDs: ids})
}
