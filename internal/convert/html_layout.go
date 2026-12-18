package convert

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"strconv"
	"strings"

	"edzet/internal/docmodel"
	"golang.org/x/net/html"
)

// inlineStyle holds the small fixed set of recognized inline CSS declarations,
// parsed once per element instead of re-splitting the style attribute on every
// property lookup.
type inlineStyle struct {
	direction       string
	textAlign       string
	breakBefore     string
	pageBreakBefore string
	breakAfter      string
	pageBreakAfter  string
	width           string
	height          string
	float           string
	fontSize        string
	color           string
}

func parseInlineStyle(raw string) inlineStyle {
	var st inlineStyle
	if raw == "" {
		return st
	}
	for declaration := range strings.SplitSeq(raw, ";") {
		name, value, ok := strings.Cut(declaration, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		switch strings.ToLower(name) {
		case "direction":
			st.direction = strings.ToLower(strings.TrimSpace(value))
		case "text-align":
			st.textAlign = strings.ToLower(strings.TrimSpace(value))
		case "break-before":
			st.breakBefore = strings.ToLower(strings.TrimSpace(value))
		case "page-break-before":
			st.pageBreakBefore = strings.ToLower(strings.TrimSpace(value))
		case "break-after":
			st.breakAfter = strings.ToLower(strings.TrimSpace(value))
		case "page-break-after":
			st.pageBreakAfter = strings.ToLower(strings.TrimSpace(value))
		case "width":
			st.width = strings.ToLower(strings.TrimSpace(value))
		case "height":
			st.height = strings.ToLower(strings.TrimSpace(value))
		case "float":
			st.float = strings.ToLower(strings.TrimSpace(value))
		case "font-size":
			st.fontSize = strings.ToLower(strings.TrimSpace(value))
		case "color":
			st.color = strings.ToLower(strings.TrimSpace(value))
		}
	}
	return st
}

// Read only recognized declarations, never transfer source CSS into the vault.
func htmlStyle(n *html.Node, key string) string {
	var result string
	for declaration := range strings.SplitSeq(attribute(n, "style"), ";") {
		name, value, _ := strings.Cut(declaration, ":")
		if strings.EqualFold(strings.TrimSpace(name), key) {
			result = strings.ToLower(strings.TrimSpace(value))
		}
	}
	return result
}

func htmlParagraph(n *html.Node, figures, value string) string {
	var dirAttr, styleAttr string
	for _, attr := range n.Attr {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "dir":
			if dirAttr == "" {
				dirAttr = attr.Val
			}
		case "style":
			if styleAttr == "" {
				styleAttr = attr.Val
			}
		}
	}
	st := parseInlineStyle(styleAttr)
	var attrs []string
	dir := strings.ToLower(dirAttr)
	if st.direction != "" {
		dir = st.direction
	}
	if dir == "rtl" || dir == "ltr" {
		attrs = append(attrs, "dir="+dir)
	}
	switch st.textAlign {
	case "right", "left", "center", "justify", "start", "end":
		attrs = append(attrs, "align="+st.textAlign)
	}
	value = strings.TrimSpace(value)
	if len(attrs) > 0 && value != "" {
		value = richAttrs(attrs) + "\n" + value
	}
	value = figures + value
	if st.breakBefore == "page" || st.pageBreakBefore == "always" {
		value = block(":::pagebreak") + value
	}
	if st.breakAfter == "page" || st.pageBreakAfter == "always" {
		value += block(":::pagebreak")
	}
	return block(value)
}

func parseHTMLDimension(raw string) string {
	if raw == "" {
		return ""
	}
	if pixels, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64); err == nil && pixels > 0 && pixels <= 7500 {
		return wordPoints(int(pixels*15 + 0.5))
	}
	if l, ok := docmodel.ParseLength(raw); ok && l.V > 0 && (l.Unit == "tw" && l.V <= 113385 || l.Unit == "%" && l.V <= 100000) {
		return l.CSS()
	}
	return ""
}

func htmlDimension(n *html.Node, key string) string {
	raw := htmlStyle(n, key)
	if raw == "" {
		raw = strings.TrimSpace(attribute(n, key))
	}
	return parseHTMLDimension(raw)
}

func hashStringSHA256(s string) [32]byte {
	h := sha256.New()
	_, _ = io.WriteString(h, s)
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}

func (r *htmlRenderer) image(n *html.Node) string {
	var altAttr, src, styleAttr, widthAttr, heightAttr, alignAttr string
	for _, attr := range n.Attr {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "alt":
			if altAttr == "" {
				altAttr = attr.Val
			}
		case "src":
			if src == "" {
				src = attr.Val
			}
		case "style":
			if styleAttr == "" {
				styleAttr = attr.Val
			}
		case "width":
			if widthAttr == "" {
				widthAttr = attr.Val
			}
		case "height":
			if heightAttr == "" {
				heightAttr = attr.Val
			}
		case "align":
			if alignAttr == "" {
				alignAttr = attr.Val
			}
		}
	}
	alt := strings.Join(strings.Fields(altAttr), " ")
	header, payload, ok := strings.Cut(src, ",")
	if !ok || len(header) > 32 {
		return richText(alt)
	}
	header = strings.ToLower(header)
	switch header {
	case "data:image/png;base64", "data:image/jpeg;base64", "data:image/gif;base64", "data:image/webp;base64":
	default:
		return richText(alt)
	}
	key := hashStringSHA256(src)
	path, cached := r.saved[key]
	if !cached {
		if len(r.saved) >= maxArchiveEntries {
			r.err = fmt.Errorf("too many HTML images")
			return ""
		}
		data, err := base64.StdEncoding.DecodeString(payload)
		format := rasterFormat(data)
		if err != nil || format == "" || header != "data:image/"+format+";base64" {
			r.err = fmt.Errorf("invalid or oversized embedded HTML raster image")
			return ""
		}
		if format == "jpeg" {
			format = "jpg"
		}
		path, r.err = r.save(fmt.Sprintf("image-%d.%s", len(r.saved)+1, format), data)
		if r.err != nil {
			return ""
		}
		if r.saved == nil {
			r.saved = make(map[[32]byte]string)
		}
		r.saved[key] = path
	}
	if path == "" {
		return richText(alt)
	}
	st := parseInlineStyle(styleAttr)
	var attrs []string
	wRaw := st.width
	if wRaw == "" {
		wRaw = strings.TrimSpace(widthAttr)
	}
	if size := parseHTMLDimension(wRaw); size != "" {
		attrs = append(attrs, "width="+size)
	}
	hRaw := st.height
	if hRaw == "" {
		hRaw = strings.TrimSpace(heightAttr)
	}
	if size := parseHTMLDimension(hRaw); size != "" {
		attrs = append(attrs, "height="+size)
	}
	side := st.float
	if side == "" {
		side = strings.ToLower(alignAttr)
	}
	if side == "left" || side == "right" {
		wrap := "start"
		if side == "right" {
			wrap = "end"
		}
		attrs = append(attrs, "dir=ltr", "wrap="+wrap, "spaceBefore=0pt")
		return block(richImage(alt, path) + richAttrs(attrs))
	}
	return richImage(alt, path) + richAttrs(attrs)
}

func htmlRun(n *html.Node, value string) string {
	if value == "" || strings.Contains(value, "\n") {
		return value
	}
	var dirAttr, styleAttr, fontSizeAttr string
	for _, attr := range n.Attr {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "dir":
			if dirAttr == "" {
				dirAttr = attr.Val
			}
		case "style":
			if styleAttr == "" {
				styleAttr = attr.Val
			}
		case "font-size":
			if fontSizeAttr == "" {
				fontSizeAttr = attr.Val
			}
		}
	}
	st := parseInlineStyle(styleAttr)
	var attrs []string
	if dir := strings.ToLower(dirAttr); dir == "ltr" || dir == "rtl" {
		attrs = append(attrs, "dir="+dir)
	}
	fsRaw := st.fontSize
	if fsRaw == "" {
		fsRaw = strings.TrimSpace(fontSizeAttr)
	}
	if size, ok := docmodel.ParseLength(parseHTMLDimension(fsRaw)); ok && size.Unit == "tw" && size.V >= 80 && size.V <= 8000 {
		attrs = append(attrs, "size="+size.CSS())
	}
	color := st.color
	if strings.HasPrefix(color, "#") && (len(color) == 4 || len(color) == 7) && strings.Trim(color[1:], "0123456789abcdef") == "" {
		attrs = append(attrs, "color="+color)
	} else {
		switch color {
		case "teal", "red", "blue", "green", "black", "white", "purple", "gray", "orange", "yellow":
			attrs = append(attrs, "color="+color)
		}
	}
	if len(attrs) == 0 {
		return value
	}
	return "[" + value + "]" + richAttrs(attrs)
}
