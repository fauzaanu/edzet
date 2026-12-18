package convert

import (
	"archive/zip"
	"context"
	"fmt"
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
	links, err := pptLinks(parts, "ppt/presentation.xml", "slide")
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
	saved := map[string]string{}
	seen := map[string]bool{}
	count := 0
	for _, id := range ids.children {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var name string
		for _, a := range id.Attr {
			if a.Name.Local == "id" && a.Name.Space != "" {
				name = links[a.Value]
			}
		}
		if !strings.HasPrefix(name, "ppt/slides/") || seen[name] {
			return "", fmt.Errorf("invalid or repeated slide reference")
		}
		seen[name] = true
		page, err := wordPart(parts[name])
		if err != nil {
			return "", err
		}
		tree := page.child("cSld").child("spTree")
		if tree == nil {
			return "", fmt.Errorf("missing slide shape tree")
		}
		images, err := pptLinks(parts, name, "image")
		if err != nil {
			return "", err
		}
		slide := deck.NewSlide(presentations.LayoutBlank)
		for _, shape := range tree.children {
			el := presentations.Element{ID: presentations.NewID()}
			transform := shape.child("spPr").child("xfrm")
			switch shape.Name.Local {
			case "sp":
				el.Type = presentations.ElementText
				el.Text = pptText(shape.child("txBody"))
				if el.Text == "" {
					continue
				}
			case "pic":
				target := images[shape.child("blipFill").child("blip").attr("embed")]
				if save == nil || !strings.HasPrefix(target, "ppt/media/") {
					continue
				}
				el.Src, err = saveRaster(parts, saved, save, target)
				if err != nil {
					return "", err
				}
				if el.Src == "" {
					continue
				}
				el.Type = presentations.ElementImage
				el.Fit = "contain"
				el.Alt = shape.child("nvPicPr").child("cNvPr").attr("descr")
			case "graphicFrame":
				table := shape.child("graphic").child("graphicData").child("tbl")
				if table == nil {
					continue
				}
				transform = shape.child("xfrm")
				el.Type = presentations.ElementTable
				for _, row := range table.children {
					if row.Name.Local != "tr" {
						continue
					}
					var cells []string
					for _, cell := range row.children {
						if cell.Name.Local == "tc" {
							cells = append(cells, pptText(cell.child("txBody")))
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
			off, ext := transform.child("off"), transform.child("ext")
			el.X = width * float64(nonnegative(off.attr("x"), 0, cx)) / float64(cx)
			el.Y = height * float64(nonnegative(off.attr("y"), 0, cy)) / float64(cy)
			el.W = width * float64(nonnegative(ext.attr("cx"), 0, cx)) / float64(cx)
			el.H = height * float64(nonnegative(ext.attr("cy"), 0, cy)) / float64(cy)
			slide.Elements = append(slide.Elements, el)
			count++
			if count > 20000 {
				return "", fmt.Errorf("PPTX exceeds 20000 editable elements")
			}
		}
		// Placeholders often inherit their geometry from a master.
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
	if count == 0 {
		return "", fmt.Errorf("no supported text, pictures or tables found in PPTX")
	}
	body := presentations.Serialize(deck)
	if len(body) > MaxSourceBytes {
		return "", fmt.Errorf("converted presentation exceeds 16 MiB")
	}
	if _, err := presentations.Parse(body); err != nil {
		return "", err
	}
	return body, nil
}

func pptLinks(parts map[string]*zip.File, source, kind string) (map[string]string, error) {
	dir := path.Dir(source)
	entry := parts[path.Join(dir, "_rels", path.Base(source)+".rels")]
	if entry == nil {
		return nil, nil
	}
	root, err := wordPart(entry)
	if err != nil {
		return nil, err
	}
	links := map[string]string{}
	for _, rel := range root.children {
		if !strings.HasSuffix(rel.attr("Type"), "/"+kind) || strings.EqualFold(rel.attr("TargetMode"), "External") {
			continue
		}
		target, err := url.PathUnescape(rel.attr("Target"))
		if err != nil || strings.ContainsAny(target, "\\:?#") {
			return nil, fmt.Errorf("invalid PPTX relationship")
		}
		if !path.IsAbs(target) {
			target = path.Join(dir, target)
		}
		links[rel.attr("Id")] = strings.TrimPrefix(target, "/")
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
