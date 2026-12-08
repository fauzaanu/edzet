package export

import (
	"bytes"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var blockedHTMLTags = map[string]bool{
	"script":   true,
	"iframe":   true,
	"object":   true,
	"embed":    true,
	"form":     true,
	"button":   true,
	"textarea": true,
	"select":   true,
	"option":   true,
	"base":     true,
	"meta":     true,
	"link":     true,
	"style":    true,
	"applet":   true,
	"frame":    true,
	"frameset": true,
	"noscript": true,
	"template": true,
}

var urlAttributes = map[string]bool{
	"href":       true,
	"src":        true,
	"xlink:href": true,
	"action":     true,
	"formaction": true,
	"poster":     true,
}

// SanitizeHTML strips active content (scripts, iframes, embeds, forms, inline
// event handlers, and javascript:/vbscript: URLs) from an HTML fragment while
// preserving safe semantic markup, callouts, tables, dir/lang/data-* attributes,
// and safe SVG/MathML tags.
func SanitizeHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	bodyCtx := &html.Node{
		Type:     html.ElementNode,
		DataAtom: atom.Body,
		Data:     "body",
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), bodyCtx)
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	for _, node := range nodes {
		if sanitized := sanitizeNode(node); sanitized != nil {
			_ = html.Render(&out, sanitized)
		}
	}
	return out.String()
}

func sanitizeNode(n *html.Node) *html.Node {
	if n == nil {
		return nil
	}
	switch n.Type {
	case html.CommentNode, html.DoctypeNode:
		return nil
	case html.TextNode:
		return n
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if blockedHTMLTags[tag] {
			return nil
		}
		if tag == "input" {
			if !isCheckboxInput(n.Attr) {
				return nil
			}
			n.Attr = sanitizeCheckboxAttrs(n.Attr)
			return n
		}
		n.Attr = sanitizeAttrs(n.Attr)
		for child := n.FirstChild; child != nil; {
			next := child.NextSibling
			if sanitizeNode(child) == nil {
				n.RemoveChild(child)
			}
			child = next
		}
		return n
	default:
		return nil
	}
}

func isCheckboxInput(attrs []html.Attribute) bool {
	for _, a := range attrs {
		if strings.EqualFold(a.Key, "type") && strings.EqualFold(strings.TrimSpace(a.Val), "checkbox") {
			return true
		}
	}
	return false
}

func sanitizeCheckboxAttrs(attrs []html.Attribute) []html.Attribute {
	out := []html.Attribute{
		{Key: "type", Val: "checkbox"},
		{Key: "disabled", Val: ""},
	}
	for _, a := range attrs {
		if strings.EqualFold(a.Key, "checked") {
			out = append(out, html.Attribute{Key: "checked", Val: ""})
			break
		}
	}
	return out
}

func sanitizeAttrs(attrs []html.Attribute) []html.Attribute {
	if len(attrs) == 0 {
		return nil
	}
	clean := make([]html.Attribute, 0, len(attrs))
	for _, a := range attrs {
		key := strings.ToLower(strings.TrimSpace(a.Key))
		if key == "" || strings.HasPrefix(key, "on") || key == "srcdoc" || key == "formaction" {
			continue
		}
		if urlAttributes[key] && !isSafeURL(a.Val) {
			continue
		}
		clean = append(clean, a)
	}
	return clean
}

func isSafeURL(raw string) bool {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	normalized := b.String()
	if strings.HasPrefix(normalized, "javascript:") || strings.HasPrefix(normalized, "vbscript:") {
		return false
	}
	if strings.HasPrefix(normalized, "data:") {
		return strings.HasPrefix(normalized, "data:image/png;") ||
			strings.HasPrefix(normalized, "data:image/jpeg;") ||
			strings.HasPrefix(normalized, "data:image/gif;") ||
			strings.HasPrefix(normalized, "data:image/webp;")
	}
	return true
}
