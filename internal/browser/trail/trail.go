// Package trail implements Edzet Browser's File-over-App research workspace
// model: a lossless Markdown Trail and element-anchored Annotations parser,
// serializer, and mutation engine using only the Go standard library.
package trail

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Default browser workspace settings and annotation colors.
const (
	DefaultZoom       = 1.0
	DefaultAppearance = "system"
	DefaultViewport   = "responsive"
	DefaultColor      = "amber"
)

// Frontmatter keys persisted in .edzet YAML frontmatter for kind: browser files.
const (
	FrontmatterActiveNode = "active_node"
	FrontmatterZoom       = "zoom"
	FrontmatterAppearance = "appearance"
	FrontmatterViewport   = "viewport"
)

// ValidColors lists the supported highlight/annotation badge colors.
var ValidColors = []string{"amber", "blue", "green", "rose", "violet"}

const (
	storedPrefix      = "<!-- edzet:browser "
	anchorPrefix      = "<!-- edzet-anchor: "
	commentSuffix     = " -->"
	activeMarker      = "*(active)*"
	pageNotePlaceholder = "[Page note]"
	elementPrefix     = "[Element: "
)

var (
	nodeLinePattern    = regexp.MustCompile(`^[-*]\s+\[([^\]]+)\]\s+(.*)$`)
	headingNodePattern = regexp.MustCompile(`^###\s+\[([^\]]+)\](?:\s+(.*))?$`)
	nodeIDNumPattern   = regexp.MustCompile(`^n(\d+)$`)
	annIDNumPattern    = regexp.MustCompile(`^c(\d+)$`)
)

// BrowserSettingsMeta stores browser-specific workspace settings persisted in
// frontmatter on disk and in the stored header line inside SQLite.
type BrowserSettingsMeta struct {
	ActiveNode string  `json:"active_node,omitempty" yaml:"active_node,omitempty"`
	Zoom       float64 `json:"zoom" yaml:"zoom"`
	Appearance string  `json:"appearance" yaml:"appearance"`
	Viewport   string  `json:"viewport" yaml:"viewport"`
}

// DefaultMeta returns BrowserSettingsMeta populated with default values.
func DefaultMeta() BrowserSettingsMeta {
	return BrowserSettingsMeta{
		Zoom:       DefaultZoom,
		Appearance: DefaultAppearance,
		Viewport:   DefaultViewport,
	}
}

// Normalize enforces valid defaults on BrowserSettingsMeta in place.
func (m *BrowserSettingsMeta) Normalize() {
	m.ActiveNode = strings.TrimSpace(m.ActiveNode)
	if math.IsNaN(m.Zoom) || math.IsInf(m.Zoom, 0) || m.Zoom <= 0 {
		m.Zoom = DefaultZoom
	}
	switch strings.ToLower(strings.TrimSpace(m.Appearance)) {
	case "light", "dark", "system":
		m.Appearance = strings.ToLower(strings.TrimSpace(m.Appearance))
	default:
		m.Appearance = DefaultAppearance
	}
	vp := strings.ToLower(strings.TrimSpace(m.Viewport))
	if vp == "" {
		vp = DefaultViewport
	}
	m.Viewport = vp
}

// TrailNode represents one visited page in the research Trail tree.
type TrailNode struct {
	ID       string       `json:"id"`
	ParentID string       `json:"parentId,omitempty"`
	Title    string       `json:"title"`
	URL      string       `json:"url"`
	Active   bool         `json:"active,omitempty"`
	Children []*TrailNode `json:"children,omitempty"`
}

// AnchorRect holds optional normalized (0..1) viewport/element coordinates for
// an element-anchored annotation.
type AnchorRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Annotation represents a highlighted quote, element-anchored note, or
// page-level note attached to a TrailNode.
type Annotation struct {
	ID           string      `json:"id"`
	NodeID       string      `json:"node"`
	Selector     string      `json:"selector,omitempty"`
	Exact        string      `json:"exact,omitempty"`
	ElementLabel string      `json:"elementLabel,omitempty"`
	Prefix       string      `json:"prefix,omitempty"`
	Suffix       string      `json:"suffix,omitempty"`
	Rect         *AnchorRect `json:"rect,omitempty"`
	Color        string      `json:"color,omitempty"`
	PageLevel    bool        `json:"pageLevel,omitempty"`
	Unanchored   bool        `json:"unanchored,omitempty"`
	Quote        string      `json:"quote,omitempty"`
	Body         string      `json:"body"`
}

// AnnotationPatch carries optional field updates for UpdateAnnotation.
type AnnotationPatch struct {
	Body         *string     `json:"body,omitempty"`
	Color        *string     `json:"color,omitempty"`
	Quote        *string     `json:"quote,omitempty"`
	Selector     *string     `json:"selector,omitempty"`
	Exact        *string     `json:"exact,omitempty"`
	ElementLabel *string     `json:"elementLabel,omitempty"`
	Prefix       *string     `json:"prefix,omitempty"`
	Suffix       *string     `json:"suffix,omitempty"`
	Rect         *AnchorRect `json:"rect,omitempty"`
	ClearRect    bool        `json:"clearRect,omitempty"`
	PageLevel    *bool       `json:"pageLevel,omitempty"`
	Unanchored   *bool       `json:"unanchored,omitempty"`
}

type anchorPayload struct {
	ID           string      `json:"id"`
	NodeID       string      `json:"node"`
	Selector     string      `json:"selector,omitempty"`
	Exact        string      `json:"exact,omitempty"`
	ElementLabel string      `json:"elementLabel,omitempty"`
	Prefix       string      `json:"prefix,omitempty"`
	Suffix       string      `json:"suffix,omitempty"`
	Rect         *AnchorRect `json:"rect,omitempty"`
	Color        string      `json:"color,omitempty"`
	PageLevel    bool        `json:"pageLevel,omitempty"`
	Unanchored   bool        `json:"unanchored,omitempty"`
}

// Document holds the full structured state of a kind: browser .edzet file.
type Document struct {
	Meta        BrowserSettingsMeta `json:"meta"`
	Nodes       []TrailNode         `json:"nodes"`
	Annotations []Annotation        `json:"annotations"`
}

// NewDocument returns an empty Browser workspace document with default meta.
func NewDocument() Document {
	return Document{
		Meta:        DefaultMeta(),
		Nodes:       []TrailNode{},
		Annotations: []Annotation{},
	}
}

// NormalizeColor returns a canonical highlight color, defaulting to "amber".
func NormalizeColor(color string) string {
	c := strings.ToLower(strings.TrimSpace(color))
	if slices.Contains(ValidColors, c) {
		return c
	}
	return DefaultColor
}

// ParseMetaFromFrontmatter reads BrowserSettingsMeta fields from an arbitrary
// YAML/JSON frontmatter map and normalizes defaults.
func ParseMetaFromFrontmatter(extra map[string]any) BrowserSettingsMeta {
	meta := DefaultMeta()
	if extra == nil {
		return meta
	}
	if v, ok := extra[FrontmatterActiveNode].(string); ok {
		meta.ActiveNode = v
	}
	if v, ok := extra[FrontmatterZoom]; ok {
		if f, ok := asFloat64(v); ok {
			meta.Zoom = f
		}
	}
	if v, ok := extra[FrontmatterAppearance].(string); ok {
		meta.Appearance = v
	}
	if v, ok := extra[FrontmatterViewport].(string); ok {
		meta.Viewport = v
	}
	meta.Normalize()
	return meta
}

// WriteMetaToFrontmatter writes normalized BrowserSettingsMeta fields into
// extra, leaving unrelated keys intact. Empty ActiveNode removes active_node.
func WriteMetaToFrontmatter(extra map[string]any, meta BrowserSettingsMeta) {
	if extra == nil {
		return
	}
	meta.Normalize()
	if meta.ActiveNode != "" {
		extra[FrontmatterActiveNode] = meta.ActiveNode
	} else {
		delete(extra, FrontmatterActiveNode)
	}
	extra[FrontmatterZoom] = meta.Zoom
	extra[FrontmatterAppearance] = meta.Appearance
	extra[FrontmatterViewport] = meta.Viewport
}

func asFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// JoinStored prefixes clean Trail/Annotations Markdown with the single-line
// JSON settings header used for SQLite storage.
func JoinStored(meta BrowserSettingsMeta, markdown string) string {
	meta.Normalize()
	data, _ := json.Marshal(meta)
	body := strings.TrimLeft(markdown, "\r\n")
	if body == "" {
		return storedPrefix + string(data) + commentSuffix + "\n"
	}
	return storedPrefix + string(data) + commentSuffix + "\n\n" + body
}

// SplitStored separates the optional stored settings header from the clean
// Markdown body. The boolean reports whether a valid header was present.
func SplitStored(stored string) (BrowserSettingsMeta, string, bool) {
	rest, ok := strings.CutPrefix(stored, storedPrefix)
	if !ok {
		return DefaultMeta(), stored, false
	}
	line, body, _ := strings.Cut(rest, "\n")
	rawJSON, ok := strings.CutSuffix(strings.TrimRight(line, "\r"), commentSuffix)
	if !ok {
		return DefaultMeta(), stored, false
	}
	meta := DefaultMeta()
	if err := json.Unmarshal([]byte(rawJSON), &meta); err != nil {
		return DefaultMeta(), stored, false
	}
	meta.Normalize()
	return meta, strings.TrimLeft(body, "\r\n"), true
}

// SerializeStored renders doc with its settings header for SQLite storage.
func SerializeStored(doc Document) string {
	doc.Normalize()
	return JoinStored(doc.Meta, doc.SerializeMarkdown())
}

// Parse reads a stored browser document (with or without the settings header)
// into a normalized Document.
func Parse(input string) (Document, error) {
	meta, markdown, hasHeader := SplitStored(input)
	doc, err := ParseMarkdown(markdown)
	if err != nil {
		return Document{}, err
	}
	if hasHeader {
		activeFromBody := doc.Meta.ActiveNode
		doc.Meta = meta
		if doc.Meta.ActiveNode == "" && activeFromBody != "" {
			doc.Meta.ActiveNode = activeFromBody
		}
	}
	doc.Normalize()
	return doc, nil
}

// ParseMarkdown parses a pure Markdown Trail & Annotations body (without the
// stored settings header) into a normalized Document.
func ParseMarkdown(markdown string) (Document, error) {
	doc := NewDocument()
	normalized := strings.ReplaceAll(strings.ReplaceAll(markdown, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(normalized) == "" {
		return doc, nil
	}

	lines := strings.Split(normalized, "\n")
	const (
		sectionNone = iota
		sectionTrail
		sectionAnnotations
	)
	section := sectionNone
	var trailLines []string
	var annLines []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			heading := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "## ")))
			switch heading {
			case "trail":
				section = sectionTrail
				continue
			case "annotations":
				section = sectionAnnotations
				continue
			default:
				section = sectionNone
				continue
			}
		}
		switch section {
		case sectionTrail:
			trailLines = append(trailLines, line)
		case sectionAnnotations:
			annLines = append(annLines, line)
		}
	}

	nodes, err := parseTrailSection(trailLines)
	if err != nil {
		return Document{}, err
	}
	doc.Nodes = nodes

	annotations, err := parseAnnotationsSection(annLines)
	if err != nil {
		return Document{}, err
	}
	doc.Annotations = annotations

	doc.Normalize()
	return doc, nil
}

func parseTrailSection(lines []string) ([]TrailNode, error) {
	type stackEntry struct {
		depth int
		id    string
	}
	var stack []stackEntry
	nodes := []TrailNode{}

	for _, raw := range lines {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		depth, trimmed := measureIndent(raw)
		m := nodeLinePattern.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		id := strings.TrimSpace(m[1])
		rest := strings.TrimSpace(m[2])
		active := false
		if strings.HasSuffix(rest, activeMarker) {
			active = true
			rest = strings.TrimSpace(strings.TrimSuffix(rest, activeMarker))
		}
		title, url, ok := parseMarkdownLink(rest)
		if !ok {
			return nil, fmt.Errorf("invalid trail node link for [%s]: %q", id, rest)
		}
		for len(stack) > 0 && stack[len(stack)-1].depth >= depth {
			stack = stack[:len(stack)-1]
		}
		parentID := ""
		if len(stack) > 0 {
			parentID = stack[len(stack)-1].id
		}
		nodes = append(nodes, TrailNode{
			ID:       id,
			ParentID: parentID,
			Title:    title,
			URL:      url,
			Active:   active,
		})
		stack = append(stack, stackEntry{depth: depth, id: id})
	}
	return nodes, nil
}

func measureIndent(line string) (int, string) {
	spaces := 0
	i := 0
	for i < len(line) {
		switch line[i] {
		case ' ':
			spaces++
			i++
		case '\t':
			spaces += 2
			i++
		default:
			return spaces / 2, strings.TrimSpace(line[i:])
		}
	}
	return spaces / 2, ""
}

func parseAnnotationsSection(lines []string) ([]Annotation, error) {
	annotations := []Annotation{}
	currentNodeID := ""

	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			i++
			continue
		}
		if hm := headingNodePattern.FindStringSubmatch(trimmed); hm != nil {
			currentNodeID = strings.TrimSpace(hm[1])
			i++
			continue
		}

		// Determine if this position starts an annotation: either quote lines
		// immediately followed by an edzet-anchor comment, or an edzet-anchor
		// comment directly.
		quoteLines, anchorIdx, hasAnchor := peekAnnotationStart(lines, i)
		if !hasAnchor {
			i++
			continue
		}

		ann, err := parseAnchorComment(lines[anchorIdx])
		if err != nil {
			return nil, err
		}
		if ann.NodeID == "" {
			ann.NodeID = currentNodeID
		}
		applyParsedQuote(&ann, quoteLines)

		// Collect body lines until the next heading or next annotation start.
		i = anchorIdx + 1
		bodyStart := i
		for i < len(lines) {
			t := strings.TrimSpace(lines[i])
			if headingNodePattern.MatchString(t) {
				break
			}
			if _, _, nextAnchor := peekAnnotationStart(lines, i); nextAnchor {
				break
			}
			i++
		}
		bodyLines := lines[bodyStart:i]
		// Trim trailing blank lines separating annotations, preserving internal
		// newlines and blank lines within multi-paragraph notes.
		for len(bodyLines) > 0 && strings.TrimSpace(bodyLines[len(bodyLines)-1]) == "" {
			bodyLines = bodyLines[:len(bodyLines)-1]
		}
		ann.Body = strings.Join(bodyLines, "\n")
		ann.Color = NormalizeColor(ann.Color)
		annotations = append(annotations, ann)
	}
	return annotations, nil
}

// peekAnnotationStart checks if lines[start] is either an edzet-anchor comment
// or a run of blockquote lines immediately followed by an edzet-anchor comment.
func peekAnnotationStart(lines []string, start int) (quoteLines []string, anchorIdx int, ok bool) {
	if isAnchorCommentLine(lines[start]) {
		return nil, start, true
	}
	if !isQuoteLine(lines[start]) {
		return nil, -1, false
	}
	j := start
	for j < len(lines) && isQuoteLine(lines[j]) {
		quoteLines = append(quoteLines, stripQuotePrefix(lines[j]))
		j++
	}
	if j < len(lines) && isAnchorCommentLine(lines[j]) {
		return quoteLines, j, true
	}
	return nil, -1, false
}

func isQuoteLine(line string) bool {
	trimmed := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(trimmed, ">")
}

func stripQuotePrefix(line string) string {
	trimmed := strings.TrimLeft(line, " \t")
	trimmed = strings.TrimPrefix(trimmed, ">")
	if strings.HasPrefix(trimmed, " ") {
		return trimmed[1:]
	}
	return trimmed
}

func isAnchorCommentLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, anchorPrefix) && strings.HasSuffix(trimmed, commentSuffix)
}

func parseAnchorComment(line string) (Annotation, error) {
	trimmed := strings.TrimSpace(line)
	raw := strings.TrimPrefix(trimmed, anchorPrefix)
	raw = strings.TrimSuffix(raw, commentSuffix)
	var p anchorPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return Annotation{}, fmt.Errorf("invalid edzet-anchor comment: %w", err)
	}
	return Annotation{
		ID:           strings.TrimSpace(p.ID),
		NodeID:       strings.TrimSpace(p.NodeID),
		Selector:     p.Selector,
		Exact:        p.Exact,
		ElementLabel: p.ElementLabel,
		Prefix:       p.Prefix,
		Suffix:       p.Suffix,
		Rect:         cloneRect(p.Rect),
		Color:        NormalizeColor(p.Color),
		PageLevel:    p.PageLevel,
		Unanchored:   p.Unanchored,
	}, nil
}

func applyParsedQuote(ann *Annotation, quoteLines []string) {
	if len(quoteLines) == 0 {
		if ann.Quote == "" && !ann.PageLevel && ann.ElementLabel == "" && ann.Exact != "" {
			ann.Quote = ann.Exact
		}
		return
	}
	joined := strings.Join(quoteLines, "\n")
	if joined == pageNotePlaceholder && ann.PageLevel {
		ann.Quote = ""
		return
	}
	if strings.HasPrefix(joined, elementPrefix) && strings.HasSuffix(joined, "]") {
		label := joined[len(elementPrefix) : len(joined)-1]
		if ann.ElementLabel == "" {
			ann.ElementLabel = label
		}
		ann.Quote = ""
		return
	}
	if len(joined) >= 2 && strings.HasPrefix(joined, `"`) && strings.HasSuffix(joined, `"`) {
		ann.Quote = joined[1 : len(joined)-1]
		return
	}
	ann.Quote = joined
}

// SerializeMarkdown renders the document's Trail and Annotations sections as
// clean portable Markdown (without any stored settings header).
func (d Document) SerializeMarkdown() string {
	cp := d.Clone()
	cp.Normalize()

	var b strings.Builder
	b.WriteString("## Trail\n")

	if len(cp.Nodes) > 0 {
		b.WriteByte('\n')
		roots := cp.Tree()
		visited := make(map[string]bool, len(cp.Nodes))
		var writeNode func(node *TrailNode, depth int)
		writeNode = func(node *TrailNode, depth int) {
			if visited[node.ID] {
				return
			}
			visited[node.ID] = true
			title := node.Title
			if title == "" {
				title = node.URL
			}
			if title == "" {
				title = "Untitled"
			}
			b.WriteString(strings.Repeat("  ", depth))
			fmt.Fprintf(&b, "- [%s] [%s](%s)", node.ID, escapeLinkTitle(title), formatLinkURL(node.URL))
			if node.Active {
				b.WriteByte(' ')
				b.WriteString(activeMarker)
			}
			b.WriteByte('\n')
			for _, child := range node.Children {
				writeNode(child, depth+1)
			}
		}
		for _, root := range roots {
			writeNode(root, 0)
		}
	}

	if len(cp.Annotations) > 0 {
		b.WriteString("\n## Annotations\n")
		byNode := make(map[string][]Annotation)
		var orphanOrder []string
		nodeByID := make(map[string]TrailNode, len(cp.Nodes))
		for _, n := range cp.Nodes {
			nodeByID[n.ID] = n
		}
		for _, ann := range cp.Annotations {
			if _, exists := nodeByID[ann.NodeID]; !exists && len(byNode[ann.NodeID]) == 0 {
				orphanOrder = append(orphanOrder, ann.NodeID)
			}
			byNode[ann.NodeID] = append(byNode[ann.NodeID], ann)
		}

		writeGroup := func(nodeID, title string, items []Annotation) {
			if len(items) == 0 {
				return
			}
			b.WriteByte('\n')
			if cleanTitle := singleLine(title); cleanTitle != "" {
				fmt.Fprintf(&b, "### [%s] %s\n", nodeID, cleanTitle)
			} else {
				fmt.Fprintf(&b, "### [%s]\n", nodeID)
			}
			for i, ann := range items {
				if i > 0 {
					b.WriteByte('\n')
				}
				writeAnnotationQuote(&b, ann)
				payload := anchorPayload{
					ID:           ann.ID,
					NodeID:       ann.NodeID,
					Selector:     ann.Selector,
					Exact:        ann.Exact,
					ElementLabel: ann.ElementLabel,
					Prefix:       ann.Prefix,
					Suffix:       ann.Suffix,
					Rect:         ann.Rect,
					Color:        NormalizeColor(ann.Color),
					PageLevel:    ann.PageLevel,
					Unanchored:   ann.Unanchored,
				}
				raw, _ := json.Marshal(payload)
				b.WriteString(anchorPrefix)
				b.Write(raw)
				b.WriteString(commentSuffix)
				b.WriteByte('\n')
				body := strings.ReplaceAll(strings.ReplaceAll(ann.Body, "\r\n", "\n"), "\r", "\n")
				body = strings.TrimRight(body, "\n")
				if body != "" {
					b.WriteString(body)
					b.WriteByte('\n')
				}
			}
		}

		// Emit groups in pre-order trail order first, then any orphan node IDs.
		seenGroup := map[string]bool{}
		var walkOrder func(node *TrailNode)
		walkOrder = func(node *TrailNode) {
			if seenGroup[node.ID] {
				return
			}
			seenGroup[node.ID] = true
			writeGroup(node.ID, node.Title, byNode[node.ID])
			for _, child := range node.Children {
				walkOrder(child)
			}
		}
		for _, root := range cp.Tree() {
			walkOrder(root)
		}
		for _, orphanID := range orphanOrder {
			if !seenGroup[orphanID] {
				seenGroup[orphanID] = true
				writeGroup(orphanID, "", byNode[orphanID])
			}
		}
	}

	return b.String()
}

func writeAnnotationQuote(b *strings.Builder, ann Annotation) {
	quote := ann.Quote
	if quote == "" && !ann.PageLevel && ann.ElementLabel == "" && ann.Exact != "" {
		quote = ann.Exact
	}
	switch {
	case quote != "":
		normalized := strings.ReplaceAll(strings.ReplaceAll(quote, "\r\n", "\n"), "\r", "\n")
		lines := strings.Split(normalized, "\n")
		for i, line := range lines {
			b.WriteString("> ")
			if i == 0 {
				b.WriteByte('"')
			}
			b.WriteString(line)
			if i == len(lines)-1 {
				b.WriteByte('"')
			}
			b.WriteByte('\n')
		}
	case ann.ElementLabel != "":
		fmt.Fprintf(b, "> %s%s]\n", elementPrefix, singleLine(ann.ElementLabel))
	case ann.PageLevel:
		fmt.Fprintf(b, "> %s\n", pageNotePlaceholder)
	}
}

// Clone returns a deep copy of Document.
func (d Document) Clone() Document {
	out := Document{
		Meta:        d.Meta,
		Nodes:       make([]TrailNode, len(d.Nodes)),
		Annotations: make([]Annotation, len(d.Annotations)),
	}
	for i, n := range d.Nodes {
		n.Children = nil
		out.Nodes[i] = n
	}
	for i, a := range d.Annotations {
		a.Rect = cloneRect(a.Rect)
		out.Annotations[i] = a
	}
	return out
}

func cloneRect(r *AnchorRect) *AnchorRect {
	if r == nil {
		return nil
	}
	cp := *r
	return &cp
}

// Normalize reconciles Meta, active flags, non-nil slices, and annotation colors.
func (d *Document) Normalize() {
	d.Meta.Normalize()
	if d.Nodes == nil {
		d.Nodes = []TrailNode{}
	}
	if d.Annotations == nil {
		d.Annotations = []Annotation{}
	}

	// Reconcile Meta.ActiveNode and per-node Active flags.
	activeID := ""
	if d.Meta.ActiveNode != "" && d.nodeIndex(d.Meta.ActiveNode) >= 0 {
		activeID = d.Meta.ActiveNode
	} else {
		for _, n := range d.Nodes {
			if n.Active {
				activeID = n.ID
				break
			}
		}
	}
	d.Meta.ActiveNode = activeID
	for i := range d.Nodes {
		d.Nodes[i].Active = d.Nodes[i].ID == activeID && activeID != ""
		d.Nodes[i].Children = nil
	}
	for i := range d.Annotations {
		d.Annotations[i].Color = NormalizeColor(d.Annotations[i].Color)
	}
}

// Tree builds a nested forest of TrailNode copies with Children populated.
func (d Document) Tree() []*TrailNode {
	if len(d.Nodes) == 0 {
		return []*TrailNode{}
	}
	byID := make(map[string]*TrailNode, len(d.Nodes))
	ordered := make([]*TrailNode, len(d.Nodes))
	for i, n := range d.Nodes {
		cp := n
		cp.Children = nil
		ordered[i] = &cp
		byID[cp.ID] = &cp
	}
	var roots []*TrailNode
	for _, node := range ordered {
		if node.ParentID == "" || node.ParentID == node.ID {
			roots = append(roots, node)
			continue
		}
		if parent, ok := byID[node.ParentID]; ok {
			parent.Children = append(parent.Children, node)
		} else {
			roots = append(roots, node)
		}
	}
	return roots
}

func (d *Document) nodeIndex(nodeID string) int {
	for i := range d.Nodes {
		if d.Nodes[i].ID == nodeID {
			return i
		}
	}
	return -1
}

// FindNode returns a pointer to the TrailNode with nodeID, or nil if absent.
func (d *Document) FindNode(nodeID string) *TrailNode {
	if idx := d.nodeIndex(nodeID); idx >= 0 {
		return &d.Nodes[idx]
	}
	return nil
}

// ActiveNode returns a pointer to the active TrailNode, or nil if none.
func (d *Document) ActiveNode() *TrailNode {
	if d.Meta.ActiveNode != "" {
		if n := d.FindNode(d.Meta.ActiveNode); n != nil {
			return n
		}
	}
	for i := range d.Nodes {
		if d.Nodes[i].Active {
			return &d.Nodes[i]
		}
	}
	return nil
}

// NextNodeID returns the next unused sequential node ID (e.g. "n1", "n2").
func (d Document) NextNodeID() string {
	maxID := 0
	for _, n := range d.Nodes {
		if m := nodeIDNumPattern.FindStringSubmatch(n.ID); m != nil {
			if num, err := strconv.Atoi(m[1]); err == nil && num > maxID {
				maxID = num
			}
		}
	}
	return fmt.Sprintf("n%d", maxID+1)
}

// NextAnnotationID returns the next unused sequential annotation ID (e.g. "c1", "c2").
func (d Document) NextAnnotationID() string {
	maxID := 0
	for _, a := range d.Annotations {
		if m := annIDNumPattern.FindStringSubmatch(a.ID); m != nil {
			if num, err := strconv.Atoi(m[1]); err == nil && num > maxID {
				maxID = num
			}
		}
	}
	return fmt.Sprintf("c%d", maxID+1)
}

// AddRoot appends a new top-level root branch (trailhead) and makes it active.
func (d *Document) AddRoot(url, title string) TrailNode {
	url = strings.TrimSpace(url)
	title = strings.TrimSpace(title)
	if title == "" {
		if url != "" {
			title = url
		} else {
			title = "New Page"
		}
	}
	node := TrailNode{
		ID:     d.NextNodeID(),
		Title:  title,
		URL:    url,
		Active: true,
	}
	d.Nodes = append(d.Nodes, node)
	_ = d.ActivateNode(node.ID)
	return *d.FindNode(node.ID)
}

// NavigateFrom records a navigation from parentID to url/title.
//   - If parentID is empty, adds a new top-level root branch.
//   - If url matches parentID's current URL, deduplicates the reload in place
//     (updating title if provided) and activates parentID.
//   - If url matches an existing direct child of parentID, activates that child
//     (updating title if provided) without creating a duplicate sibling.
//   - Otherwise creates a new child branch under parentID without erasing
//     existing sibling branches and makes the new child active.
func (d *Document) NavigateFrom(parentID, url, title string) (TrailNode, error) {
	parentID = strings.TrimSpace(parentID)
	url = strings.TrimSpace(url)
	title = strings.TrimSpace(title)
	if url == "" {
		return TrailNode{}, errors.New("url is required")
	}
	if parentID == "" {
		return d.AddRoot(url, title), nil
	}
	parentIdx := d.nodeIndex(parentID)
	if parentIdx < 0 {
		return TrailNode{}, fmt.Errorf("trail node %q not found", parentID)
	}

	// Same-URL reload on current node: deduplicate in place.
	if d.Nodes[parentIdx].URL == url {
		if title != "" {
			d.Nodes[parentIdx].Title = title
		}
		_ = d.ActivateNode(parentID)
		return d.Nodes[parentIdx], nil
	}

	// Existing direct child with the same URL: activate it rather than duplicating.
	for i := range d.Nodes {
		if d.Nodes[i].ParentID == parentID && d.Nodes[i].URL == url {
			if title != "" {
				d.Nodes[i].Title = title
			}
			_ = d.ActivateNode(d.Nodes[i].ID)
			return d.Nodes[i], nil
		}
	}

	if title == "" {
		title = url
	}
	node := TrailNode{
		ID:       d.NextNodeID(),
		ParentID: parentID,
		Title:    title,
		URL:      url,
		Active:   true,
	}
	insertAt := d.subtreeEndIndex(parentIdx)
	d.Nodes = slices.Insert(d.Nodes, insertAt, node)
	_ = d.ActivateNode(node.ID)
	return *d.FindNode(node.ID), nil
}

// subtreeEndIndex returns the index immediately after the subtree rooted at
// d.Nodes[rootIdx] in flat pre-order slice order.
func (d *Document) subtreeEndIndex(rootIdx int) int {
	inSubtree := map[string]bool{d.Nodes[rootIdx].ID: true}
	end := rootIdx + 1
	for end < len(d.Nodes) {
		if inSubtree[d.Nodes[end].ParentID] {
			inSubtree[d.Nodes[end].ID] = true
			end++
			continue
		}
		break
	}
	return end
}

// ActivateNode marks nodeID as the active TrailNode and updates Meta.ActiveNode.
func (d *Document) ActivateNode(nodeID string) error {
	nodeID = strings.TrimSpace(nodeID)
	if d.nodeIndex(nodeID) < 0 {
		return fmt.Errorf("trail node %q not found", nodeID)
	}
	d.Meta.ActiveNode = nodeID
	for i := range d.Nodes {
		d.Nodes[i].Active = d.Nodes[i].ID == nodeID
	}
	return nil
}

// UpdateNodeMeta updates a TrailNode's URL and/or Title when non-empty.
func (d *Document) UpdateNodeMeta(nodeID, url, title string) (TrailNode, error) {
	idx := d.nodeIndex(strings.TrimSpace(nodeID))
	if idx < 0 {
		return TrailNode{}, fmt.Errorf("trail node %q not found", nodeID)
	}
	if u := strings.TrimSpace(url); u != "" {
		d.Nodes[idx].URL = u
	}
	if t := strings.TrimSpace(title); t != "" {
		d.Nodes[idx].Title = t
	}
	return d.Nodes[idx], nil
}

// RemoveNode removes nodeID from the Trail, re-parenting its direct children to
// the removed node's ParentID so research history is preserved, drops
// annotations belonging to nodeID, and selects a sane next active node.
func (d *Document) RemoveNode(nodeID string) error {
	nodeID = strings.TrimSpace(nodeID)
	idx := d.nodeIndex(nodeID)
	if idx < 0 {
		return fmt.Errorf("trail node %q not found", nodeID)
	}
	removed := d.Nodes[idx]
	wasActive := removed.Active || d.Meta.ActiveNode == nodeID

	// Re-parent direct children to removed.ParentID.
	firstChildID := ""
	for i := range d.Nodes {
		if d.Nodes[i].ParentID == nodeID {
			d.Nodes[i].ParentID = removed.ParentID
			if firstChildID == "" {
				firstChildID = d.Nodes[i].ID
			}
		}
	}

	// Pick sibling candidate before deleting.
	nextSiblingID := ""
	prevSiblingID := ""
	for i, n := range d.Nodes {
		if i == idx || n.ParentID != removed.ParentID {
			continue
		}
		if i < idx {
			prevSiblingID = n.ID
		} else if nextSiblingID == "" {
			nextSiblingID = n.ID
		}
	}

	d.Nodes = slices.Delete(d.Nodes, idx, idx+1)
	d.Annotations = slices.DeleteFunc(d.Annotations, func(a Annotation) bool {
		return a.NodeID == nodeID
	})

	if wasActive {
		nextActive := ""
		switch {
		case firstChildID != "":
			nextActive = firstChildID
		case nextSiblingID != "":
			nextActive = nextSiblingID
		case prevSiblingID != "":
			nextActive = prevSiblingID
		case removed.ParentID != "" && d.nodeIndex(removed.ParentID) >= 0:
			nextActive = removed.ParentID
		case len(d.Nodes) > 0:
			nextActive = d.Nodes[0].ID
		}
		d.Meta.ActiveNode = nextActive
	}
	d.Normalize()
	return nil
}

// ExtractSingleNode creates a standalone Document containing only nodeID
// remapped to root node "n1", along with that node's annotations remapped to "n1".
func (d Document) ExtractSingleNode(nodeID string) (Document, error) {
	nodeID = strings.TrimSpace(nodeID)
	idx := d.nodeIndex(nodeID)
	if idx < 0 {
		return Document{}, fmt.Errorf("trail node %q not found", nodeID)
	}
	src := d.Nodes[idx]
	out := NewDocument()
	out.Meta = d.Meta
	out.Meta.ActiveNode = "n1"
	out.Meta.Normalize()
	out.Nodes = []TrailNode{
		{
			ID:     "n1",
			Title:  src.Title,
			URL:    src.URL,
			Active: true,
		},
	}
	for _, ann := range d.Annotations {
		if ann.NodeID != nodeID {
			continue
		}
		cp := ann
		cp.NodeID = "n1"
		cp.Rect = cloneRect(ann.Rect)
		cp.Color = NormalizeColor(cp.Color)
		if cp.ID == "" {
			cp.ID = out.NextAnnotationID()
		}
		out.Annotations = append(out.Annotations, cp)
	}
	out.Normalize()
	return out, nil
}

// AddAnnotation validates and appends an annotation to the document.
func (d *Document) AddAnnotation(ann Annotation) (Annotation, error) {
	ann.NodeID = strings.TrimSpace(ann.NodeID)
	if ann.NodeID == "" || d.nodeIndex(ann.NodeID) < 0 {
		return Annotation{}, fmt.Errorf("trail node %q not found", ann.NodeID)
	}
	ann.ID = strings.TrimSpace(ann.ID)
	if ann.ID == "" {
		ann.ID = d.NextAnnotationID()
	} else {
		for _, existing := range d.Annotations {
			if existing.ID == ann.ID {
				return Annotation{}, fmt.Errorf("annotation %q already exists", ann.ID)
			}
		}
	}
	ann.Color = NormalizeColor(ann.Color)
	ann.Rect = cloneRect(ann.Rect)
	if ann.Quote == "" && !ann.PageLevel && ann.ElementLabel == "" && ann.Exact != "" {
		ann.Quote = ann.Exact
	}
	d.Annotations = append(d.Annotations, ann)
	return ann, nil
}

func (d *Document) annotationIndex(id string) int {
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			return i
		}
	}
	return -1
}

// UpdateAnnotation applies patch to the annotation with id.
func (d *Document) UpdateAnnotation(id string, patch AnnotationPatch) (Annotation, error) {
	idx := d.annotationIndex(strings.TrimSpace(id))
	if idx < 0 {
		return Annotation{}, fmt.Errorf("annotation %q not found", id)
	}
	ann := &d.Annotations[idx]
	if patch.Body != nil {
		ann.Body = *patch.Body
	}
	if patch.Color != nil {
		ann.Color = NormalizeColor(*patch.Color)
	}
	if patch.Quote != nil {
		ann.Quote = *patch.Quote
	}
	if patch.Selector != nil {
		ann.Selector = *patch.Selector
	}
	if patch.Exact != nil {
		ann.Exact = *patch.Exact
	}
	if patch.ElementLabel != nil {
		ann.ElementLabel = *patch.ElementLabel
	}
	if patch.Prefix != nil {
		ann.Prefix = *patch.Prefix
	}
	if patch.Suffix != nil {
		ann.Suffix = *patch.Suffix
	}
	if patch.ClearRect {
		ann.Rect = nil
	} else if patch.Rect != nil {
		ann.Rect = cloneRect(patch.Rect)
	}
	if patch.PageLevel != nil {
		ann.PageLevel = *patch.PageLevel
	}
	if patch.Unanchored != nil {
		ann.Unanchored = *patch.Unanchored
	}
	return *ann, nil
}

// DeleteAnnotation removes the annotation with id.
func (d *Document) DeleteAnnotation(id string) error {
	idx := d.annotationIndex(strings.TrimSpace(id))
	if idx < 0 {
		return fmt.Errorf("annotation %q not found", id)
	}
	d.Annotations = slices.Delete(d.Annotations, idx, idx+1)
	return nil
}

// HealAnnotationSelector updates an annotation's CSS selector after DOM drift
// and clears its Unanchored flag.
func (d *Document) HealAnnotationSelector(id, newSelector string) (Annotation, error) {
	idx := d.annotationIndex(strings.TrimSpace(id))
	if idx < 0 {
		return Annotation{}, fmt.Errorf("annotation %q not found", id)
	}
	d.Annotations[idx].Selector = strings.TrimSpace(newSelector)
	d.Annotations[idx].Unanchored = false
	return d.Annotations[idx], nil
}

// ConvertToPageNote converts an annotation into a page-level note by clearing
// element/text anchor locators and setting PageLevel = true, Unanchored = false.
func (d *Document) ConvertToPageNote(id string) (Annotation, error) {
	idx := d.annotationIndex(strings.TrimSpace(id))
	if idx < 0 {
		return Annotation{}, fmt.Errorf("annotation %q not found", id)
	}
	ann := &d.Annotations[idx]
	ann.PageLevel = true
	ann.Unanchored = false
	ann.Selector = ""
	ann.Exact = ""
	ann.ElementLabel = ""
	ann.Prefix = ""
	ann.Suffix = ""
	ann.Rect = nil
	return *ann, nil
}

// SetAnnotationUnanchored updates the Unanchored status of an annotation.
func (d *Document) SetAnnotationUnanchored(id string, unanchored bool) (Annotation, error) {
	idx := d.annotationIndex(strings.TrimSpace(id))
	if idx < 0 {
		return Annotation{}, fmt.Errorf("annotation %q not found", id)
	}
	d.Annotations[idx].Unanchored = unanchored
	return d.Annotations[idx], nil
}

// AnnotationsForNode returns all annotations belonging to nodeID in order.
func (d Document) AnnotationsForNode(nodeID string) []Annotation {
	nodeID = strings.TrimSpace(nodeID)
	out := []Annotation{}
	for _, a := range d.Annotations {
		if a.NodeID == nodeID {
			cp := a
			cp.Rect = cloneRect(a.Rect)
			out = append(out, cp)
		}
	}
	return out
}

func singleLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s))
}

func escapeLinkTitle(title string) string {
	cleaned := singleLine(title)
	var b strings.Builder
	b.Grow(len(cleaned))
	for i := 0; i < len(cleaned); i++ {
		switch cleaned[i] {
		case '\\', '[', ']':
			b.WriteByte('\\')
			b.WriteByte(cleaned[i])
		default:
			b.WriteByte(cleaned[i])
		}
	}
	return b.String()
}

func formatLinkURL(raw string) string {
	cleaned := singleLine(raw)
	if cleaned == "" {
		return ""
	}
	needsAngle := strings.ContainsAny(cleaned, " ()\t\\")
	if !needsAngle {
		return cleaned
	}
	if !strings.ContainsAny(cleaned, "<>") {
		return "<" + cleaned + ">"
	}
	// Fallback when URL contains angle brackets: escape parens and backslashes.
	var b strings.Builder
	b.Grow(len(cleaned))
	for i := 0; i < len(cleaned); i++ {
		switch cleaned[i] {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteByte(cleaned[i])
		case ' ':
			b.WriteString("%20")
		default:
			b.WriteByte(cleaned[i])
		}
	}
	return b.String()
}

// parseMarkdownLink parses `[escapedTitle](url)` or `[escapedTitle](<url>)`.
func parseMarkdownLink(input string) (title, url string, ok bool) {
	if !strings.HasPrefix(input, "[") {
		return "", "", false
	}
	var tb strings.Builder
	i := 1
	closed := false
	for i < len(input) {
		if input[i] == '\\' && i+1 < len(input) {
			tb.WriteByte(input[i+1])
			i += 2
			continue
		}
		if input[i] == ']' {
			closed = true
			i++
			break
		}
		tb.WriteByte(input[i])
		i++
	}
	if !closed || i >= len(input) || input[i] != '(' {
		return "", "", false
	}
	i++ // skip '('

	if i < len(input) && input[i] == '<' {
		i++ // skip '<'
		var ub strings.Builder
		angleClosed := false
		for i < len(input) {
			if input[i] == '\\' && i+1 < len(input) {
				ub.WriteByte(input[i+1])
				i += 2
				continue
			}
			if input[i] == '>' {
				angleClosed = true
				i++
				break
			}
			ub.WriteByte(input[i])
			i++
		}
		if !angleClosed || i >= len(input) || input[i] != ')' {
			return "", "", false
		}
		if strings.TrimSpace(input[i+1:]) != "" {
			return "", "", false
		}
		return tb.String(), ub.String(), true
	}

	var ub strings.Builder
	depth := 1
	for i < len(input) {
		if input[i] == '\\' && i+1 < len(input) {
			ub.WriteByte(input[i+1])
			i += 2
			continue
		}
		if input[i] == '(' {
			depth++
			ub.WriteByte(input[i])
			i++
			continue
		}
		if input[i] == ')' {
			depth--
			if depth == 0 {
				i++
				break
			}
			ub.WriteByte(input[i])
			i++
			continue
		}
		ub.WriteByte(input[i])
		i++
	}
	if depth != 0 || strings.TrimSpace(input[i:]) != "" {
		return "", "", false
	}
	return tb.String(), ub.String(), true
}
