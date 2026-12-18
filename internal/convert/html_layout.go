package convert

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"edzet/internal/docmodel"
	"golang.org/x/net/html"
)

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
	var attrs []string
	dir := strings.ToLower(attribute(n, "dir"))
	if css := htmlStyle(n, "direction"); css != "" {
		dir = css
	}
	if dir == "rtl" || dir == "ltr" {
		attrs = append(attrs, "dir="+dir)
	}
	switch align := htmlStyle(n, "text-align"); align {
	case "right", "left", "center", "justify", "start", "end":
		attrs = append(attrs, "align="+align)
	}
	value = strings.TrimSpace(value)
	if len(attrs) > 0 && value != "" {
		value = richAttrs(attrs) + "\n" + value
	}
	value = figures + value
	if htmlStyle(n, "break-before") == "page" || htmlStyle(n, "page-break-before") == "always" {
		value = block(":::pagebreak") + value
	}
	if htmlStyle(n, "break-after") == "page" || htmlStyle(n, "page-break-after") == "always" {
		value += block(":::pagebreak")
	}
	return block(value)
}

func htmlDimension(n *html.Node, key string) string {
	raw := htmlStyle(n, key)
	if raw == "" {
		raw = strings.TrimSpace(attribute(n, key))
	}
	if pixels, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64); err == nil && pixels > 0 && pixels <= 7500 {
		return wordPoints(int(pixels*15 + 0.5))
	}
	if l, ok := docmodel.ParseLength(raw); ok && l.V > 0 && (l.Unit == "tw" && l.V <= 113385 || l.Unit == "%" && l.V <= 100000) {
		return l.CSS()
	}
	return ""
}

func (r *htmlRenderer) image(n *html.Node) string {
	alt := strings.Join(strings.Fields(attribute(n, "alt")), " ")
	src := attribute(n, "src")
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
	path, cached := r.saved[src]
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
			r.saved = make(map[string]string)
		}
		r.saved[src] = path
	}
	if path == "" {
		return richText(alt)
	}
	var attrs []string
	for _, key := range []string{"width", "height"} {
		if size := htmlDimension(n, key); size != "" {
			attrs = append(attrs, key+"="+size)
		}
	}
	side := htmlStyle(n, "float")
	if side == "" {
		side = strings.ToLower(attribute(n, "align"))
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
	var attrs []string
	if dir := strings.ToLower(attribute(n, "dir")); dir == "ltr" || dir == "rtl" {
		attrs = append(attrs, "dir="+dir)
	}
	if size, ok := docmodel.ParseLength(htmlDimension(n, "font-size")); ok && size.Unit == "tw" && size.V >= 80 && size.V <= 8000 {
		attrs = append(attrs, "size="+size.CSS())
	}
	color := htmlStyle(n, "color")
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
