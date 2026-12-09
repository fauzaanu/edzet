package export

import (
	"bytes"
	"regexp"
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
		if key == "style" {
			a.Val = sanitizeStyleAttr(a.Val)
			if a.Val == "" {
				continue
			}
		}
		clean = append(clean, a)
	}
	return clean
}

var (
	styleProperty = regexp.MustCompile(`^-?[a-z][a-z0-9-]*$`)
	styleUnsafe   = regexp.MustCompile(`(?i)url\s*\(|expression\s*\(|javascript\s*:|vbscript\s*:|@import|behavior\s*:|-moz-binding|image-set\s*\(|image\s*\(|src\s*\(`)
)

// sanitizeStyleAttr keeps the declarations of a style attribute that load
// nothing and cannot break out of it: docmodel's direct formatting (fonts,
// sizes, colours, borders, spacing, columns) passes, resource references,
// legacy script hooks, escapes and markup are dropped per declaration.
func sanitizeStyleAttr(raw string) string {
	if len(raw) > 8<<10 || strings.ContainsAny(raw, "\\<>") {
		return ""
	}
	var kept []string
	for _, decl := range strings.Split(cssComment.ReplaceAllString(raw, ""), ";") {
		name, value, ok := strings.Cut(decl, ":")
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		if !ok || value == "" || !styleProperty.MatchString(name) || styleUnsafe.MatchString(value) ||
			strings.ContainsFunc(value, unicode.IsControl) {
			continue
		}
		kept = append(kept, name+":"+value)
	}
	return strings.Join(kept, ";")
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

// headLinkRels are the link relations a plugin may add to an exported page.
// None of them loads a stylesheet, a script or a module.
var headLinkRels = map[string]bool{"canonical": true, "icon": true, "alternate": true, "author": true, "license": true}

// headMetaAttrs and headLinkAttrs are the only attributes kept on each tag.
var headMetaAttrs = map[string]bool{"name": true, "property": true, "content": true, "charset": true}
var headLinkAttrs = map[string]bool{"rel": true, "href": true, "hreflang": true, "type": true, "title": true, "sizes": true}

const maxHeadHTML = 16 << 10
const maxHeadTags = 64

// SanitizeHeadHTML keeps only inert <meta> and <link> tags from markup a
// plugin adds to an exported page's head through the html:head filter. It is a
// strict allowlist: scripts, styles, frames, event handlers, http-equiv (which
// could replace the page's Content-Security-Policy or redirect), <base>, and
// links that load code or styles are all dropped. Each kept tag is written
// out again from its parsed attributes, one per line.
func SanitizeHeadHTML(raw string) string {
	if strings.TrimSpace(raw) == "" || len(raw) > maxHeadHTML {
		return ""
	}
	headCtx := &html.Node{Type: html.ElementNode, DataAtom: atom.Head, Data: "head"}
	nodes, err := html.ParseFragment(strings.NewReader(raw), headCtx)
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	kept := 0
	// Only top-level tags count: anything nested inside another element is dropped with it.
	for _, node := range nodes {
		if node.Type != html.ElementNode || kept >= maxHeadTags {
			continue
		}
		var clean *html.Node
		switch node.DataAtom {
		case atom.Meta:
			clean = headMeta(node)
		case atom.Link:
			clean = headLink(node)
		}
		if clean == nil {
			continue
		}
		_ = html.Render(&out, clean)
		out.WriteByte('\n')
		kept++
	}
	return strings.TrimRight(out.String(), "\n")
}

func headAttrs(node *html.Node, allowed map[string]bool) (map[string]string, []html.Attribute) {
	values := map[string]string{}
	var attrs []html.Attribute
	for _, a := range node.Attr {
		key := strings.ToLower(strings.TrimSpace(a.Key))
		if a.Namespace != "" || !allowed[key] {
			continue
		}
		if _, dup := values[key]; dup || len(a.Val) > 2048 {
			continue
		}
		values[key] = a.Val
		attrs = append(attrs, html.Attribute{Key: key, Val: a.Val})
	}
	return values, attrs
}

func headMeta(node *html.Node) *html.Node {
	values, attrs := headAttrs(node, headMetaAttrs)
	if charset, ok := values["charset"]; ok {
		// The page is always UTF-8; a different charset could change how it parses.
		if len(attrs) != 1 || !strings.EqualFold(strings.TrimSpace(charset), "utf-8") {
			return nil
		}
	} else {
		_, named := values["name"]
		_, property := values["property"]
		if _, content := values["content"]; !content || (!named && !property) {
			return nil
		}
		// These names act like http-equiv in some browsers, or override the page's own tags.
		switch strings.ToLower(strings.TrimSpace(values["name"])) {
		case "viewport", "referrer", "content-security-policy":
			return nil
		}
	}
	return &html.Node{Type: html.ElementNode, DataAtom: atom.Meta, Data: "meta", Attr: attrs}
}

func headLink(node *html.Node) *html.Node {
	values, attrs := headAttrs(node, headLinkAttrs)
	rels := strings.Fields(strings.ToLower(values["rel"]))
	if len(rels) == 0 {
		return nil
	}
	for _, rel := range rels {
		if !headLinkRels[rel] {
			return nil
		}
	}
	if !headURL(values["href"]) {
		return nil
	}
	return &html.Node{Type: html.ElementNode, DataAtom: atom.Link, Data: "link", Attr: attrs}
}

// headURL accepts http, https and mailto links only. Relative URLs are
// refused too: an exported file has no site to resolve them against.
func headURL(raw string) bool {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	url := b.String()
	return strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "mailto:")
}
