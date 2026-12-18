package convert

import (
	"archive/zip"
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"edzet/internal/presentations"
)

type pptReader struct {
	chartCache              map[string]*presentations.Chart
	parts                   map[string]*zip.File
	save                    AssetSaver
	saved                   map[string]string
	shared                  map[string]*pptPart
	count, visited, content int
}

type pptLayerKey struct {
	master *pptPart
	theme  *pptPart
}

type pptCachedLayer struct {
	hasBg         bool
	bg            string
	shapesLoaded  bool
	elements      []presentations.Element
	contentBytes  int
}

type pptPart struct {
	root, tree      *wordNode
	links           map[string]map[string]string
	byIndex, byType map[string]*wordNode

	// Pre-indexed theme/master lookup tables (populated once for shared parts).
	clrMap        map[string]string
	clrScheme     map[string]string
	majorLatin    string
	majorThaana   string
	minorLatin    string
	minorThaana   string
	txStyles      *wordNode
	layerCache    map[pptLayerKey]*pptCachedLayer
}

func (r *pptReader) read(name string, shared bool) (*pptPart, error) {
	if cached := r.shared[name]; cached != nil {
		return cached, nil
	}
	root, err := wordPart(r.parts[name])
	if err != nil {
		return nil, err
	}
	links, err := pptLinks(r.parts, name)
	if err != nil {
		return nil, err
	}
	p := &pptPart{root: root, tree: root.child("cSld").child("spTree"), links: links}
	if shared {
		p.byIndex = map[string]*wordNode{}
		p.byType = map[string]*wordNode{}
		if p.tree != nil {
			for _, sp := range p.tree.children {
				if ph := pptPlaceholder(sp); ph != nil {
					p.byIndex[pptIndex(ph)] = sp
					p.byType[pptType(ph)] = sp
				}
			}
		}
		if cm := root.child("clrMap"); cm != nil && len(cm.Attr) > 0 {
			p.clrMap = make(map[string]string, len(cm.Attr))
			for _, a := range cm.Attr {
				p.clrMap[a.Name.Local] = a.Value
			}
		}
		p.txStyles = root.child("txStyles")
		if te := root.child("themeElements"); te != nil {
			if cs := te.child("clrScheme"); cs != nil {
				p.clrScheme = make(map[string]string, len(cs.children))
				for _, entry := range cs.children {
					val := entry.val("srgbClr")
					if val == "" {
						val = entry.child("sysClr").attr("lastClr")
					}
					if isHex6(val) {
						p.clrScheme[entry.Name.Local] = "#" + val
					}
				}
			}
			if fs := te.child("fontScheme"); fs != nil {
				if mj := fs.child("majorFont"); mj != nil {
					p.majorLatin = mj.child("latin").attr("typeface")
					for _, f := range mj.children {
						if f.attr("script") == "Thaa" {
							p.majorThaana = f.attr("typeface")
							break
						}
					}
				}
				if mn := fs.child("minorFont"); mn != nil {
					p.minorLatin = mn.child("latin").attr("typeface")
					for _, f := range mn.children {
						if f.attr("script") == "Thaa" {
							p.minorThaana = f.attr("typeface")
							break
						}
					}
				}
			}
		}
		r.shared[name] = p
	}
	return p, nil
}

// Each of these relationships has at most one internal target. Never
// follow the reverse links from a master to its layouts or notes to a slide.
func (r *pptReader) related(owner *pptPart, kind, dir string) (*pptPart, error) {
	links := owner.links[kind]
	if len(links) > 1 {
		return nil, fmt.Errorf("multiple PPTX %s relationships", kind)
	}
	for _, target := range links {
		if !strings.HasPrefix(target, "ppt/"+dir+"/") {
			return nil, fmt.Errorf("invalid PPTX %s target", kind)
		}
		return r.read(target, kind != "notesSlide")
	}
	return &pptPart{}, nil
}

func pptPlaceholder(sp *wordNode) *wordNode {
	if sp != nil {
		for _, n := range sp.children {
			if ph := n.child("nvPr").child("ph"); ph != nil {
				return ph
			}
		}
	}
	return nil
}

func pptIndex(ph *wordNode) string {
	if idx := ph.attr("idx"); idx != "" {
		return idx
	}
	return "0"
}

func pptType(ph *wordNode) string {
	switch t := ph.attr("type"); t {
	case "ctrTitle", "title":
		return "title"
	case "dt", "ftr", "sldNum", "hdr":
		return t
	default:
		return "body"
	}
}

type pptPage struct {
	layout, master *pptPart
	themePart      *pptPart
	theme          *wordNode
}

func (r *pptReader) slide(ctx context.Context, slide *presentations.Slide, page *pptPart, canvas pptTransform) error {
	if page.tree == nil {
		return fmt.Errorf("missing slide shape tree")
	}
	layout, err := r.related(page, "slideLayout", "slideLayouts")
	if err != nil {
		return err
	}
	master, err := r.related(layout, "slideMaster", "slideMasters")
	if err != nil {
		return err
	}
	theme, err := r.related(master, "theme", "theme")
	if err != nil {
		return err
	}
	notes, err := r.related(page, "notesSlide", "notesSlides")
	if err != nil {
		return err
	}
	if notes.tree != nil {
		var lines []string
		for _, sp := range notes.tree.children {
			if pptPlaceholder(sp).attr("type") == "body" {
				lines = append(lines, pptText(sp.child("txBody")))
			}
		}
		slide.Notes = strings.Join(lines, "\n")
		r.content += len(slide.Notes)
		if r.content > MaxSourceBytes {
			return fmt.Errorf("PPTX exceeds 16 MiB content")
		}
	}
	slide.Hidden = pptFalse(page.root.attr("show"))
	layers := pptPage{layout: layout, master: master, themePart: theme, theme: theme.root.child("themeElements")}
	showMaster := !pptFalse(page.root.attr("showMasterSp")) && !pptFalse(layout.root.attr("showMasterSp"))

	// Shared master & layout layers: resolve background and non-placeholder
	// artwork once per (layer, master, theme) and clone elements per slide
	// with fresh IDs while still enforcing per-deck element and content caps.
	for _, layer := range []*pptPart{master, layout} {
		if layer.tree == nil {
			continue
		}
		cached := layer.layerCache[pptLayerKey{master: master, theme: theme}]
		if cached == nil {
			cached = &pptCachedLayer{}
			if bg := layer.root.child("cSld").child("bg"); bg != nil {
				cached.hasBg = true
				cached.bg = layers.color(bg.child("bgPr").child("solidFill"))
				if cached.bg == "" {
					cached.bg = layers.color(bg.child("bgRef"))
				}
			}
			if layer.layerCache == nil {
				layer.layerCache = make(map[pptLayerKey]*pptCachedLayer, 1)
			}
			layer.layerCache[pptLayerKey{master: master, theme: theme}] = cached
		}
		if cached.hasBg {
			slide.Background = cached.bg
		}
		if layer == master && !showMaster {
			continue
		}
		if !cached.shapesLoaded {
			var tmp presentations.Slide
			beforeContent := r.content
			beforeCount := r.count
			if err := r.shapes(ctx, &tmp, layers, layer, layer.tree, canvas); err != nil {
				return err
			}
			cached.elements = tmp.Elements
			cached.contentBytes = r.content - beforeContent
			// Restore before charging uniformly below so slide 1 and slides 2..N
			// follow the exact same accounting path.
			r.content = beforeContent
			r.count = beforeCount
			cached.shapesLoaded = true
		}
		if len(cached.elements) > 0 {
			for _, tmpl := range cached.elements {
				el := tmpl
				if tmpl.Style != nil {
					st := *tmpl.Style
					el.Style = &st
				}
				el.ID = presentations.NewID()
				r.count++
				if r.count > 20000 {
					return fmt.Errorf("PPTX exceeds 20000 elements or 16 MiB content")
				}
				slide.Elements = append(slide.Elements, el)
			}
			r.content += cached.contentBytes
			if r.content > MaxSourceBytes {
				return fmt.Errorf("PPTX exceeds 20000 elements or 16 MiB content")
			}
		}
	}

	// Slide's own layer (unique per slide).
	if bg := page.root.child("cSld").child("bg"); bg != nil {
		if c := layers.color(bg.child("bgPr").child("solidFill")); c != "" {
			slide.Background = c
		} else if c := layers.color(bg.child("bgRef")); c != "" {
			slide.Background = c
		}
	}
	if err := r.shapes(ctx, slide, layers, page, page.tree, canvas); err != nil {
		return err
	}
	return nil
}

func pptFalse(s string) bool { return s == "0" || s == "false" || s == "off" }

func (r *pptReader) shapes(ctx context.Context, slide *presentations.Slide, layers pptPage, layer *pptPart, tree *wordNode, parent pptTransform) error {
	for _, shape := range tree.children {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Reused master artwork can expand many times over the archive budget.
		r.visited++
		if r.visited > maxMarkupNodes {
			return fmt.Errorf("too many PPTX drawing objects")
		}
		if shape.Name.Local == "grpSp" {
			group := parent.group(shape.child("grpSpPr").child("xfrm"))
			if group.sx > 1e4 || group.sy > 1e4 {
				return fmt.Errorf("invalid PPTX group scale")
			}
			if err := r.shapes(ctx, slide, layers, layer, shape, group); err != nil {
				return err
			}
			continue
		}
		ph := pptPlaceholder(shape)
		var layout, master *wordNode
		if ph != nil {
			// Prompt text belongs to the template, not the authored slide.
			if layer == layers.master || layer == layers.layout {
				continue
			}
			layout = layers.layout.byIndex[pptIndex(ph)]
			if layout != nil {
				ph = pptPlaceholder(layout)
			}
			master = layers.master.byType[pptType(ph)]
		}
		el := presentations.Element{}
		props := shape.child("spPr")
		switch shape.Name.Local {
		case "sp":
			el.Text = pptText(shape.child("txBody"))
			fill := layers.color(props.child("solidFill"))
			if fill == "" && props.child("noFill") == nil && shape.child("style").child("fillRef").attr("idx") != "0" {
				fill = layers.color(shape.child("style").child("fillRef"))
			}
			if el.Text == "" && fill == "" {
				continue
			}
			el.Type = presentations.ElementText
			if el.Text != "" {
				el.Style = layers.style(el.Text, parent, shape, layout, master, ph)
			}
			if fill != "" {
				switch geom := props.child("prstGeom").attr("prst"); geom {
				case "rect", "roundRect", "ellipse":
					el.Type = presentations.ElementShape
					el.Shape = geom
					if el.Style == nil {
						el.Style = &presentations.Style{}
					}
					el.Style.Fill = fill
					line := props.child("ln")
					el.Style.Stroke = layers.color(line.child("solidFill"))
					el.Style.StrokeWidth = parent.sx * float64(nonnegative(line.attr("w"), 0, 20116800))
				default:
					if el.Text == "" {
						continue
					}
				}
			}
		case "pic":
			blip := shape.child("blipFill")
			target := layer.links["image"][blip.child("blip").attr("embed")]
			if r.save == nil || !strings.HasPrefix(target, "ppt/media/") {
				continue
			}
			src, err := saveRaster(r.parts, r.saved, r.save, target)
			if err != nil {
				return err
			}
			if src == "" {
				continue
			}
			el.Type, el.Src, el.Fit = presentations.ElementImage, src, "contain"
			if blip.child("stretch") != nil {
				el.Fit = "fill"
			}
			if crop := blip.child("srcRect"); crop != nil {
				left, right, top, bottom := pptNumber(crop, "l", 0), pptNumber(crop, "r", 0), pptNumber(crop, "t", 0), pptNumber(crop, "b", 0)
				// object-position is relative to the excess width/height, not the full picture.
				focus := func(a, b float64) float64 {
					if a+b <= 0 {
						return 50
					}
					return math.Round(100 * a / (a + b))
				}
				if left >= 0 && right >= 0 && top >= 0 && bottom >= 0 && left+right+top+bottom > 0 {
					el.Fit = "cover"
					el.Focus = fmt.Sprintf("%.0f%% %.0f%%", focus(left, right), focus(top, bottom))
				}
			}
			el.Alt = shape.child("nvPicPr").child("cNvPr").attr("descr")
		case "graphicFrame":
			props = shape
			data := shape.child("graphic").child("graphicData")
			if ref := data.child("chart"); ref != nil {
				chart, err := r.chart(layer.links["chart"][ref.attr("id")])
				if err != nil {
					return err
				}
				if chart == nil {
					continue
				}
				if err := r.countChart(chart); err != nil {
					return err
				}
				el.Type, el.Chart = presentations.ElementChart, chart
				break
			}
			table := data.child("tbl")
			if table == nil {
				continue
			}
			el.Type = presentations.ElementTable
			for _, row := range table.children {
				if row.Name.Local != "tr" {
					continue
				}
				var cells []string
				for _, cell := range row.children {
					if cell.Name.Local == "tc" {
						text := pptText(cell.child("txBody"))
						r.content += len(text) + 3
						if r.content > MaxSourceBytes {
							return fmt.Errorf("PPTX exceeds 20000 elements or 16 MiB content")
						}
						cells = append(cells, text)
					}
				}
				if len(cells) > 0 {
					el.Table = append(el.Table, cells)
				}
			}
			if len(el.Table) == 0 {
				continue
			}
		default:
			continue
		}
		parent.position(&el, props.child("xfrm"), layout.child("spPr").child("xfrm"), master.child("spPr").child("xfrm"))
		if el.Type == presentations.ElementText && el.W > 0 && el.H > 0 {
			pptFitText(&el, shape)
		}
		el.ID = presentations.NewID()
		r.count++
		r.content += len(el.Text) + len(el.Alt) + len(el.Src)
		if r.count > 20000 || r.content > MaxSourceBytes {
			return fmt.Errorf("PPTX exceeds 20000 elements or 16 MiB content")
		}
		slide.Elements = append(slide.Elements, el)
	}
	return nil
}

// Flatten groups into independently editable elements. Offsets may be
// negative and extents may exceed the canvas for intentional bleed.
type pptTransform struct{ x, y, sx, sy float64 }

func pptNumber(n *wordNode, attr string, fallback float64) float64 {
	v, err := strconv.ParseInt(n.attr(attr), 10, 32)
	if err != nil {
		return fallback
	}
	return float64(v)
}

func (m pptTransform) group(t *wordNode) pptTransform {
	off, ext, co, ce := t.child("off"), t.child("ext"), t.child("chOff"), t.child("chExt")
	axis := func(x, s float64, coord, size string) (float64, float64) {
		parent, child := pptNumber(ext, size, 0), pptNumber(ce, size, 0)
		x += s * pptNumber(off, coord, 0)
		if parent > 0 && child > 0 {
			s *= parent / child
		}
		return x - s*pptNumber(co, coord, 0), s
	}
	m.x, m.sx = axis(m.x, m.sx, "x", "cx")
	m.y, m.sy = axis(m.y, m.sy, "y", "cy")
	return m
}

func (m pptTransform) position(el *presentations.Element, transforms ...*wordNode) {
	var x, y, w, h, rot float64
	for i := len(transforms) - 1; i >= 0; i-- {
		t := transforms[i]
		off, ext := t.child("off"), t.child("ext")
		x, y = pptNumber(off, "x", x), pptNumber(off, "y", y)
		w, h = pptNumber(ext, "cx", w), pptNumber(ext, "cy", h)
		rot = pptNumber(t, "rot", rot)
	}
	el.X, el.Y = m.x+m.sx*x, m.y+m.sy*y
	el.W, el.H = math.Max(0, m.sx*w), math.Max(0, m.sy*h)
	el.Rotation = math.Mod(rot/60000, 360)
}
