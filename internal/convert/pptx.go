package convert

import (
	"archive/zip"
	"context"
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"

	"edzet/internal/presentations"
)

// Presentation follows the slide ID list, since slide filenames do not
// reflect edits to the presentation order.
func Presentation(ctx context.Context, data []byte, save AssetSaver) (string, error) {
	if len(data) > MaxBinaryBytes {
		return "", fmt.Errorf("PPTX exceeds %d MiB", MaxBinaryBytes>>20)
	}
	parts, err := archiveParts(data)
	if err != nil {
		return "", err
	}
	root, err := wordPart(parts["ppt/presentation.xml"])
	if err != nil {
		return "", err
	}
	ids := root.child("sldIdLst")
	if ids == nil || len(ids.children) == 0 || len(ids.children) > presentations.MaxSlides {
		return "", fmt.Errorf("expected 1 to %d slides", presentations.MaxSlides)
	}
	links, err := pptLinks(parts, "ppt/presentation.xml")
	if err != nil {
		return "", err
	}
	deck := presentations.Deck{Settings: presentations.DefaultSettings(presentations.Size16x9)}
	size := root.child("sldSz")
	cx := nonnegative(size.attr("cx"), 12192000, 100000000)
	cy := nonnegative(size.attr("cy"), 6858000, 100000000)
	if cx == 0 || cy == 0 {
		return "", fmt.Errorf("invalid slide dimensions")
	}
	if float64(cx)/float64(cy) < 1.5 {
		deck.Settings = presentations.DefaultSettings(presentations.Size4x3)
	}
	width, height := presentations.Dimensions(deck.Settings.Size)
	scale := math.Min(width/float64(cx), height/float64(cy))
	canvas := pptTransform{x: math.Max(0, (width-scale*float64(cx))/2), y: math.Max(0, (height-scale*float64(cy))/2), sx: scale, sy: scale}
	reader := pptReader{parts: parts, save: save, saved: map[string]string{}, shared: map[string]*pptPart{}}
	seen := map[string]bool{}

	for _, id := range ids.children {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var name string
		for _, a := range id.Attr {
			if a.Name.Local == "id" && a.Name.Space != "" {
				name = links["slide"][a.Value]
			}
		}
		if !strings.HasPrefix(name, "ppt/slides/") || seen[name] {
			return "", fmt.Errorf("invalid or repeated slide reference")
		}
		seen[name] = true
		page, err := reader.read(name, false)
		if err != nil {
			return "", err
		}
		slide := deck.NewSlide(presentations.LayoutBlank)
		if err := reader.slide(ctx, &slide, page, canvas); err != nil {
			return "", err
		}
		// Last resort for shapes without a box anywhere in the inheritance chain.
		for i := range slide.Elements {
			el := &slide.Elements[i]
			if el.W == 0 || el.H == 0 {
				el.X, el.W = 48, width-96
				el.H = (height - 80) / float64(len(slide.Elements))
				el.Y = 40 + float64(i)*el.H
			}
		}
		deck.Slides = append(deck.Slides, slide)
	}
	if reader.count == 0 {
		return "", fmt.Errorf("no supported elements found in PPTX")
	}
	deck.Normalize()
	if err := validateImportedDeck(&deck); err != nil {
		return "", err
	}
	body := presentations.Serialize(deck)
	if len(body) > MaxSourceBytes {
		return "", fmt.Errorf("converted presentation exceeds 16 MiB")
	}
	return body, nil
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// validateImportedDeck verifies the structural invariants Serialize/Parse rely
// on without re-parsing up to 16 MiB of serialized deck Markdown.
func validateImportedDeck(deck *presentations.Deck) error {
	if len(deck.Slides) == 0 || len(deck.Slides) > presentations.MaxSlides {
		return fmt.Errorf("expected 1 to %d slides", presentations.MaxSlides)
	}
	for _, slide := range deck.Slides {
		for _, el := range slide.Elements {
			if !finiteFloat(el.X) || !finiteFloat(el.Y) || !finiteFloat(el.W) || !finiteFloat(el.H) ||
				!finiteFloat(el.Rotation) || !finiteFloat(el.Opacity) || !finiteFloat(el.Radius) {
				return fmt.Errorf("invalid non-finite element geometry")
			}
			if el.Style != nil {
				if !finiteFloat(el.Style.FontSize) || !finiteFloat(el.Style.StrokeWidth) {
					return fmt.Errorf("invalid non-finite element style")
				}
			}
			if el.Chart != nil {
				for _, s := range el.Chart.Series {
					for _, v := range s.Values {
						if !finiteFloat(v) {
							return fmt.Errorf("invalid non-finite chart value")
						}
					}
				}
			}
		}
	}
	return nil
}

func pptLinks(parts map[string]*zip.File, source string) (map[string]map[string]string, error) {
	dir := path.Dir(source)
	entry := parts[path.Join(dir, "_rels", path.Base(source)+".rels")]
	if entry == nil {
		return nil, nil
	}
	root, err := wordPart(entry)
	if err != nil {
		return nil, err
	}
	links := map[string]map[string]string{}
	for _, rel := range root.children {
		kind := path.Base(rel.attr("Type"))
		switch kind {
		case "slide", "image", "chart", "slideLayout", "slideMaster", "theme", "notesSlide":
		default:
			continue
		}
		if strings.EqualFold(rel.attr("TargetMode"), "External") {
			continue
		}
		target, err := url.PathUnescape(rel.attr("Target"))
		if err != nil || strings.ContainsAny(target, "\\:?#") {
			return nil, fmt.Errorf("invalid PPTX relationship")
		}
		if !path.IsAbs(target) {
			target = path.Join(dir, target)
		}
		if links[kind] == nil {
			links[kind] = map[string]string{}
		}
		links[kind][rel.attr("Id")] = strings.TrimPrefix(target, "/")
	}
	return links, nil
}

func pptText(body *wordNode) string {
	if body == nil {
		return ""
	}
	var out strings.Builder
	for _, p := range body.children {
		if p.Name.Local != "p" {
			continue
		}
		for _, run := range p.children {
			if run.Name.Local == "br" {
				out.WriteByte('\n')
			}
			if t := run.child("t"); t != nil {
				out.WriteString(t.text.String())
			}
		}
		out.WriteByte('\n')
	}
	return strings.TrimSpace(out.String())
}
