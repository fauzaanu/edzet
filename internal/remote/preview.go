package remote

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/docmodel"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

// Only display data crosses the wire. Never serialize an editor model, which
// can include private notes, link destinations, asset paths and plugin data.
func preview(ctx context.Context, d model.Document) []byte {
	p := &savedPreview{OK: true, Version: d.Version}
	switch d.Kind {
	case model.DocumentSpreadsheet:
		if len(d.Body) > 4<<20 {
			return failure("too_large")
		}
		p.Format = "sheets"
		p.workbook(ctx, spreadsheets.FromStored(d.Body))
	case model.DocumentPresentation:
		if len(d.Body) > 2<<20 {
			return failure("too_large")
		}
		deck, err := presentations.Parse(d.Body)
		if err != nil {
			return failure("unsupported")
		}
		p.Format = "slides"
		p.deck(ctx, deck)
	case model.DocumentDesign:
		p.Format = "document"
		p.Blocks = append(p.Blocks, previewBlock{Kind: "paragraph", Runs: []previewRun{{Text: design.BuildPreview(d.Body).Text}}})
	case model.DocumentCanvas:
		if len(d.Body) > 8<<20 {
			return failure("too_large")
		}
		p.Format = "document"
		p.canvasBoard(d)
	default:
		p.Format = "document"
		body := p.excerpt(d.Body, 64<<10)
		layout, _ := docmodel.ParseLayout(d.Layout)
		doc := docmodel.Parse(body, layout, docmodel.Options{Direction: string(d.Direction)})
		p.document(docmodel.Resolve(doc, docmodel.ResolveBase{}), doc.Blocks, "")
	}
	return encode(p)
}

type savedPreview struct {
	OK          bool           `json:"ok"`
	Version     int            `json:"version"`
	Format      string         `json:"format"`
	Truncated   bool           `json:"truncated"`
	Blocks      []previewBlock `json:"blocks,omitempty"`
	Slides      []previewSlide `json:"slides,omitempty"`
	Sheets      []previewSheet `json:"sheets,omitempty"`
	runs, cells int
}

func (p *savedPreview) excerpt(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	p.Truncated = true
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

type previewBlock struct {
	Kind  string          `json:"kind"`
	Level int             `json:"level,omitempty"`
	Align string          `json:"align,omitempty"`
	Runs  []previewRun    `json:"runs,omitempty"`
	Rows  [][]previewCell `json:"rows,omitempty"`
}

type previewRun struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Strike bool   `json:"strike,omitempty"`
	Code   bool   `json:"code,omitempty"`
}

func (p *savedPreview) document(r *docmodel.Resolved, blocks []*docmodel.Block, container string) {
	for i, b := range blocks {
		if len(p.Blocks) >= 100 || p.runs >= 1024 {
			p.Truncated = true
			return
		}
		out := previewBlock{Kind: string(b.Kind), Level: b.Level}
		out.Align, _ = r.Block(b)["align"].(string)
		switch b.Kind {
		case docmodel.KindTable:
			for _, row := range b.Children {
				if p.cells >= 128 {
					p.Truncated = true
					break
				}
				var cells []previewCell
				for _, cell := range row.Children {
					if len(cells) >= 8 {
						p.Truncated = true
						break
					}
					text := docmodel.PlainText(cell.Inlines)
					for _, child := range cell.Children {
						text += docmodel.PlainText(child.Inlines)
					}
					cells = append(cells, previewCell{Text: p.excerpt(text, 256), Bold: cell.Cell != nil && cell.Cell.Header})
					p.cells++
				}
				out.Rows = append(out.Rows, cells)
			}
		case docmodel.KindImage:
			label := "Image"
			if b.Image != nil && b.Image.Alt != "" {
				label = b.Image.Alt
			}
			out.Runs = []previewRun{{Text: label, Italic: true}}
		case docmodel.KindCode, docmodel.KindMath:
			out.Runs = []previewRun{{Text: b.Literal, Code: true}}
		case docmodel.KindRule, docmodel.KindPageBreak:
			out.Kind = "rule"
		default:
			if len(b.Children) > 0 {
				style := container
				switch b.Kind {
				case docmodel.KindQuote, docmodel.KindCallout, docmodel.KindBox:
					style = "quote"
				case docmodel.KindList:
					style = "bullet"
					if b.List != nil && b.List.Ordered {
						style = "ordered"
					}
				}
				start := len(p.Blocks)
				p.document(r, b.Children, style)
				if b.Kind == docmodel.KindListItem && start < len(p.Blocks) {
					prefix := "•  "
					if container == "ordered" {
						prefix = strconv.Itoa(i+1) + ".  "
					}
					first := &p.Blocks[start]
					first.Runs = append([]previewRun{{Text: prefix}}, first.Runs...)
				}
				continue
			}
			if container == "quote" {
				out.Kind = "quote"
			}
			var visit func([]*docmodel.Inline, []*docmodel.Inline)
			visit = func(nodes, path []*docmodel.Inline) {
				for _, n := range nodes {
					if p.runs >= 1024 {
						p.Truncated = true
						return
					}
					next := append(path, n)
					if len(n.Children) > 0 {
						visit(n.Children, next)
						continue
					}
					text := docmodel.PlainText([]*docmodel.Inline{n})
					if text == "" {
						continue
					}
					props := r.Run(b, next)
					out.Runs = append(out.Runs, previewRun{Text: text, Bold: props["bold"] == true, Italic: props["italic"] == true, Strike: props["strike"] == "single", Code: n.Kind == docmodel.InlineCode})
					p.runs++
				}
			}
			visit(b.Inlines, nil)
			if len(out.Runs) == 0 {
				continue
			}
		}
		p.Blocks = append(p.Blocks, out)
	}
}

type previewSlide struct {
	Width      float64          `json:"width"`
	Background string           `json:"background"`
	EndColor   string           `json:"endColor,omitempty"`
	Elements   []map[string]any `json:"elements"`
}

func (p *savedPreview) deck(ctx context.Context, deck presentations.Deck) {
	theme := deck.Settings.Theme
	width, _ := presentations.Dimensions(deck.Settings.Size)
	elements := 0
	for _, slide := range deck.Slides {
		if len(p.Slides) >= 24 || elements >= 240 || ctx.Err() != nil {
			p.Truncated = true
			break
		}
		roles := presentations.ResolveSlideVariant(deck, slide)
		color := func(value, fallback string) string {
			return presentations.ResolveColor(theme, roles, value, fallback)
		}
		out := previewSlide{Width: width, Background: roles.Surface}
		bg := slide.EffectiveBackground()
		if bg == nil {
			bg = deck.Settings.Masters[slide.Layout].EffectiveBackground()
		}
		if bg != nil {
			out.Background = color(bg.Color, roles.Surface)
			if bg.Type == "gradient" && len(bg.Stops) > 1 {
				out.Background = color(bg.Stops[0], roles.Surface)
				out.EndColor = color(bg.Stops[len(bg.Stops)-1], roles.Surface)
			}
		}
		for _, e := range deck.Resolved(slide) {
			if elements >= 240 {
				p.Truncated = true
				break
			}
			style := e.Style
			if style == nil {
				style = &presentations.Style{}
			}
			item := map[string]any{"x": e.X, "y": e.Y, "w": e.W, "h": e.H, "color": color(style.Color, roles.OnSurface), "fill": color(style.Fill, ""), "size": style.FontSize, "bold": style.Bold, "italic": style.Italic, "align": style.Align}
			switch e.Type {
			case presentations.ElementText:
				var lines []string
				for _, para := range presentations.Paragraphs(p.excerpt(e.Text, 4096)) {
					text := para.Plain()
					if para.List != "" {
						text = "•  " + text
					}
					lines = append(lines, text)
				}
				item["text"] = strings.Join(lines, "\n")
			case presentations.ElementShape, presentations.ElementLine:
				item["shape"] = e.Shape
				item["fill"] = color(style.Fill, color(style.Stroke, roles.Primary))
			default:
				// A visible placeholder avoids loading arbitrary media or URLs.
				item["fill"] = roles.SurfaceAlt
				item["text"] = "Media"
				if e.Alt != "" {
					item["text"] = p.excerpt(e.Alt, 256)
				}
				item["align"] = "center"
			}
			out.Elements = append(out.Elements, item)
			elements++
		}
		p.Slides = append(p.Slides, out)
	}
}

type previewSheet struct {
	Name string          `json:"name"`
	RTL  bool            `json:"rtl"`
	Rows [][]previewCell `json:"rows"`
}

type previewCell struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Color  string `json:"color,omitempty"`
	Fill   string `json:"fill,omitempty"`
	Align  string `json:"align,omitempty"`
}

func (p *savedPreview) workbook(ctx context.Context, wb *spreadsheets.Workbook) {
	eval := spreadsheets.NewEvaluator(wb)
	for i, sheet := range wb.Sheets {
		if i >= 4 || ctx.Err() != nil {
			p.Truncated = true
			break
		}
		out := previewSheet{Name: sheet.Name, RTL: sheet.RTL}
		rows, cols := sheet.Bounds()
		if rows > 24 || cols > 8 {
			p.Truncated = true
		}
		for row := 0; row < min(rows, 24); row++ {
			if ctx.Err() != nil {
				return
			}
			var cells []previewCell
			for col := 0; col < min(cols, 8); col++ {
				cell := spreadsheets.Cell{Row: row, Col: col}
				style := sheet.Styles[cell.String()]
				value := spreadsheets.FormatCell(eval, i, cell)
				cells = append(cells, previewCell{Text: p.excerpt(value, 256), Bold: style.Bold, Italic: style.Italic, Color: style.Color, Fill: style.Fill, Align: style.Align})
			}
			out.Rows = append(out.Rows, cells)
		}
		p.Sheets = append(p.Sheets, out)
	}
}

func (p *savedPreview) canvasBoard(d model.Document) {
	parsed := canvas.ParseBody(d.Body)
	if parsed.Corrupt {
		p.Blocks = append(p.Blocks, previewBlock{
			Kind: "paragraph",
			Runs: []previewRun{{Text: "Canvas board could not be parsed.", Italic: true}},
		})
		return
	}
	summary := canvas.Summary(parsed.Scene)
	if summary.ObjectCount == 0 {
		p.Blocks = append(p.Blocks, previewBlock{
			Kind: "paragraph",
			Runs: []previewRun{{Text: "Empty canvas board.", Italic: true}},
		})
		return
	}
	unit := "items"
	if summary.ObjectCount == 1 {
		unit = "item"
	}
	p.Blocks = append(p.Blocks, previewBlock{
		Kind:  "heading",
		Level: 2,
		Runs:  []previewRun{{Text: fmt.Sprintf("Canvas board (%d %s)", summary.ObjectCount, unit), Bold: true}},
	})
	rawText := catalogText(canvas.ExtractSearchText(d.Body))
	added := 0
	for _, line := range strings.Split(rawText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if added >= 12 {
			p.Truncated = true
			break
		}
		p.Blocks = append(p.Blocks, previewBlock{
			Kind: "paragraph",
			Runs: []previewRun{{Text: p.excerpt(line, 256)}},
		})
		added++
	}
}
