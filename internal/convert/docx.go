package convert

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"

	"edzet/internal/model"
	"edzet/internal/vault"
	_ "golang.org/x/image/webp"
)

type wordNode struct {
	xml.StartElement
	children []*wordNode
	text     strings.Builder
}

func wordPart(entry *zip.File) (*wordNode, error) {
	part, err := openPart(entry)
	if err != nil {
		return nil, err
	}
	defer part.Close()
	// The XML is decoded straight from the archive entry, so the expanded
	// part is never held in memory beside its node tree. One byte past the
	// declared size is allowed through so an oversized entry is caught.
	stream := &countingReader{reader: part, limit: int64(entry.UncompressedSize64) + 1}
	decoder := xml.NewDecoder(stream)
	root := &wordNode{}
	stack := []*wordNode{root}
	count := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid OOXML: %w", err)
		}
		current := stack[len(stack)-1]
		switch t := token.(type) {
		case xml.StartElement:
			count++
			if count > maxMarkupNodes || len(stack) > maxMarkupDepth {
				return nil, fmt.Errorf("OOXML document is too complex")
			}
			node := &wordNode{StartElement: t}
			current.children = append(current.children, node)
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if current.Name.Local == "t" || current.Name.Local == "v" || current.Name.Local == "align" || current.Name.Local == "posOffset" {
				current.text.Write(t)
			} else if len(stack) == 1 && len(bytes.TrimSpace(t)) > 0 {
				return nil, fmt.Errorf("unexpected data outside OOXML root")
			}
		}
	}
	if uint64(stream.read) != entry.UncompressedSize64 {
		return nil, fmt.Errorf("invalid expanded document archive entry")
	}
	if len(root.children) != 1 {
		return nil, fmt.Errorf("expected one OOXML root element")
	}
	return root.children[0], nil
}

func (n *wordNode) child(name string) *wordNode {
	if n != nil {
		for _, child := range n.children {
			if child.Name.Local == name {
				return child
			}
		}
	}
	return nil
}

func (n *wordNode) attr(name string) string {
	if n != nil {
		for _, attr := range n.Attr {
			if attr.Name.Local == name {
				return attr.Value
			}
		}
	}
	return ""
}

func (n *wordNode) val(name string) string { return n.child(name).attr("val") }

func (n *wordNode) enabled() bool {
	if n == nil {
		return false
	}
	switch n.attr("val") {
	case "0", "false", "off":
		return false
	}
	return true
}

type numberingKey struct {
	id    string
	level int
}

type numberingLevel struct {
	format string
	start  int
	depth  int
}

func nonnegative(value string, fallback, maxValue int) int {
	number, err := strconv.Atoi(value)
	if err != nil || number < 0 || number > maxValue {
		return fallback
	}
	return number
}

func readNumbering(root *wordNode) map[string]map[int]numberingLevel {
	abstract := make(map[string]map[int]numberingLevel)
	for _, n := range root.children {
		if n.Name.Local != "abstractNum" {
			continue
		}
		id := n.attr("abstractNumId")
		levels := make(map[int]numberingLevel)
		for _, level := range n.children {
			index := nonnegative(level.attr("ilvl"), -1, 8)
			if level.Name.Local != "lvl" || index < 0 {
				continue
			}
			depth := index
			// Edzet exports nested lists as individual single-level sequences
			// with a right or left indent measured in 360-twip steps.
			if n.val("multiLevelType") == "singleLevel" {
				ind := level.child("pPr").child("ind")
				indent := nonnegative(ind.attr("right"), 0, 3240)
				if indent == 0 {
					indent = nonnegative(ind.attr("left"), 0, 3240)
				}
				if indent >= 360 && indent%360 == 0 {
					depth = indent/360 - 1
				}
			}
			levels[index] = numberingLevel{format: level.val("numFmt"), start: nonnegative(level.val("start"), 1, 999_999_999), depth: depth}
		}
		abstract[id] = levels
	}
	result := make(map[string]map[int]numberingLevel)
	for _, n := range root.children {
		if n.Name.Local != "num" {
			continue
		}
		id := n.attr("numId")
		levels := make(map[int]numberingLevel)
		for index, level := range abstract[n.val("abstractNumId")] {
			levels[index] = level
		}
		for _, override := range n.children {
			index := nonnegative(override.attr("ilvl"), -1, 8)
			if override.Name.Local != "lvlOverride" || index < 0 {
				continue
			}
			level, exists := levels[index]
			if !exists {
				level = numberingLevel{start: 1, depth: index}
			}
			if custom := override.child("lvl"); custom != nil {
				level.format = custom.val("numFmt")
				level.start = nonnegative(custom.val("start"), level.start, 999_999_999)
			}
			level.start = nonnegative(override.val("startOverride"), level.start, 999_999_999)
			levels[index] = level
		}
		result[id] = levels
	}
	return result
}

type docxRenderer struct {
	parts   map[string]*zip.File
	rels    map[string]*wordNode
	levels  map[string]map[int]numberingLevel
	numbers map[numberingKey]int
	saved   map[string]string
	save    AssetSaver
	counts  vault.ScriptCounts
	title   string
	section *wordNode
}

func docx(data []byte, save AssetSaver) (Result, error) {
	parts, err := archiveParts(data)
	if err != nil {
		return Result{}, err
	}
	root, err := wordPart(parts["word/document.xml"])
	if err != nil {
		return Result{}, err
	}
	body := root.child("body")
	if root.Name.Local != "document" || body == nil ||
		(root.Name.Space != "http://schemas.openxmlformats.org/wordprocessingml/2006/main" &&
			root.Name.Space != "http://purl.oclc.org/ooxml/wordprocessingml/main") {
		return Result{}, fmt.Errorf("DOCX is missing its document body")
	}
	r := docxRenderer{parts: parts, rels: make(map[string]*wordNode), numbers: make(map[numberingKey]int), saved: make(map[string]string), save: save}
	if part := parts["word/_rels/document.xml.rels"]; part != nil {
		rels, err := wordPart(part)
		if err != nil {
			return Result{}, err
		}
		for _, node := range rels.children {
			if node.Name.Local == "Relationship" {
				r.rels[node.attr("Id")] = node
			}
		}
	}
	if part := parts["word/numbering.xml"]; part != nil {
		nums, err := wordPart(part)
		if err != nil {
			return Result{}, err
		}
		r.levels = readNumbering(nums)
	}
	r.section = body.child("sectPr")
	content, err := r.blocks(body)
	if err != nil {
		return Result{}, err
	}
	file := vault.File{Body: content}
	section := r.section
	_, dir := r.counts.Language()
	if section.child("bidi").enabled() {
		dir = "rtl"
	}
	if err := file.SetDirection(model.DocumentDirection(dir)); err != nil {
		return Result{}, err
	}
	if r.title != "" {
		if err := file.Set("title", r.title); err != nil {
			return Result{}, err
		}
	}
	layout := map[string]any{"dialect": 2}
	if page := wordPage(section, dir == "rtl"); len(page) != 0 {
		layout["page"] = page
	}
	if err := file.Set(vault.LayoutKey, layout); err != nil {
		return Result{}, err
	}
	return Result{File: file, Scripts: &r.counts}, nil
}

func (r *docxRenderer) blocks(parent *wordNode) (string, error) {
	var out strings.Builder
	var widths [9]int
	inList := false
	for _, n := range parent.children {
		var value string
		var err error
		switch n.Name.Local {
		case "tbl":
			value, err = r.table(n)
		case "p":
			var figures strings.Builder
			value, err = r.inline(n, &figures)
			if n.child("pPr").child("pageBreakBefore").enabled() {
				out.WriteString(block(":::pagebreak"))
			}
			out.WriteString(figures.String())
		case "sdt", "sdtContent", "customXml", "ins":
			value, err = r.blocks(n)
		default:
			continue
		}
		if err != nil {
			return "", err
		}
		value = strings.TrimSpace(value)
		properties := n.child("pPr")
		num := properties.child("numPr")
		if id := num.val("numId"); id != "" && id != "0" {
			index := nonnegative(num.val("ilvl"), 0, 8)
			key := numberingKey{id, index}
			level, exists := r.levels[id][index]
			if !exists {
				level = numberingLevel{format: "bullet", depth: index, start: 1}
			}
			marker := "- "
			if level.format != "bullet" && level.format != "none" {
				number, exists := r.numbers[key]
				if !exists {
					number = level.start
				}
				marker = strconv.Itoa(number) + ". "
				r.numbers[key] = min(number+1, 999_999_999)
			}
			for i := index + 1; i <= 8; i++ {
				delete(r.numbers, numberingKey{id, i})
			}
			if !inList {
				out.WriteString("\n\n")
			}
			depth := level.depth
			indent := 0
			for _, width := range widths[:depth] {
				indent += max(2, width)
			}
			widths[depth] = len(marker)
			out.WriteString(prefixLines(listLine(value, marker), strings.Repeat(" ", indent)))
			out.WriteByte('\n')
			inList = true
		} else {
			if inList {
				out.WriteByte('\n')
				inList = false
				widths = [9]int{}
			}
			if depth := heading(properties); depth > 0 && value != "" {
				if depth == 1 && r.title == "" {
					r.title = wordTitle(n)
				}
				value = strings.Repeat("#", depth) + " " + value
			}
			if n.Name.Local == "p" && value != "" && parent.Name.Local != "tc" {
				if attrs := wordParagraph(properties); attrs != "" {
					value = attrs + "\n" + value
				}
			}
			out.WriteString(block(value))
		}
		if out.Len() > MaxSourceBytes {
			return "", fmt.Errorf("converted DOCX exceeds 16 MiB")
		}
	}
	return strings.TrimSpace(out.String()) + "\n", nil
}

func heading(properties *wordNode) int {
	style := strings.ToLower(strings.ReplaceAll(properties.val("pStyle"), " ", ""))
	if style == "title" {
		return 1
	}
	if level, ok := strings.CutPrefix(style, "heading"); ok {
		return nonnegative(level, 0, 6)
	}
	if outside := nonnegative(properties.val("outlineLvl"), -1, 5); outside >= 0 {
		return outside + 1
	}
	return 0
}

func (r *docxRenderer) table(n *wordNode) (string, error) {
	var rows [][]string
	columns, count := 0, 0
	for _, tr := range n.children {
		if tr.Name.Local != "tr" {
			continue
		}
		var row []string
		for _, cell := range tr.children {
			if cell.Name.Local != "tc" {
				continue
			}
			value, err := r.blocks(cell)
			if err != nil {
				return "", err
			}
			props := cell.child("tcPr")
			span := max(1, nonnegative(props.val("gridSpan"), 1, 128))
			count += span
			if count > maxMarkupNodes {
				return "", fmt.Errorf("DOCX table is too complex")
			}
			value = strings.Join(strings.FieldsFunc(value, func(c rune) bool { return c == '\n' }), "{br}")
			merge := props.child("vMerge")
			if merge != nil && merge.attr("val") != "restart" && value == "" && len(rows) > 0 {
				for range span {
					row = append(row, "^")
				}
			} else {
				if color := props.child("shd").attr("fill"); len(color) == 6 && strings.Trim(color, "0123456789abcdefABCDEF") == "" {
					value = "{bg=#" + color + "} " + value
				}
				row = append(row, value)
				for i := 1; i < span; i++ {
					row = append(row, "<")
				}
			}
		}
		columns = max(columns, len(row))
		rows = append(rows, row)
	}
	if columns == 0 {
		return "", nil
	}
	// The pipe table parser pads short rows, so bound the rectangle too.
	if columns > maxMarkupNodes/len(rows) {
		return "", fmt.Errorf("DOCX table is too complex")
	}
	return ":::table" + wordTableAttrs(n, columns) + "\n" + strings.TrimSpace(markdownTable(rows)) + "\n:::", nil
}

func (r *docxRenderer) inline(parent *wordNode, figures *strings.Builder) (string, error) {
	var out strings.Builder
	for _, node := range parent.children {
		var value string
		var err error
		switch node.Name.Local {
		case "t":
			r.counts.Add(node.text.String())
			value = richText(node.text.String())
		case "tab":
			value = "{tab}"
		case "br", "cr":
			switch node.attr("type") {
			case "page":
				value = block(":::pagebreak")
			case "column":
				value = block(":::colbreak")
			default:
				value = "{br}"
			}
		case "drawing", "pict":
			value, err = r.image(node)
			if value != "" {
				value += wordImageAttrs(node, r.section)
				if node.child("anchor") != nil {
					figures.WriteString(block(value))
					if figures.Len() > MaxSourceBytes {
						return "", fmt.Errorf("converted DOCX exceeds 16 MiB")
					}
					value = ""
				}
			}
		case "r", "hyperlink", "smartTag", "sdt", "sdtContent", "ins", "AlternateContent", "Choice":
			value, err = r.inline(node, figures)
			if node.Name.Local == "hyperlink" {
				rel := r.rels[node.attr("id")]
				if strings.HasSuffix(rel.attr("Type"), "/hyperlink") {
					value = markdownLink(value, rel.attr("Target"))
				}
			}
			if properties := node.child("rPr"); properties != nil && value != "" && !strings.Contains(value, "\n") && node.child("drawing") == nil {
				if properties.child("b").enabled() || properties.child("bCs").enabled() {
					value = wrap(value, "**")
				}
				if properties.child("i").enabled() || properties.child("iCs").enabled() {
					value = wrap(value, "*")
				}
				if properties.child("strike").enabled() || properties.child("dstrike").enabled() {
					value = wrap(value, "~~")
				}
				if highlight := properties.val("highlight"); highlight != "" && highlight != "none" {
					value = wrap(value, "==")
				}
				if attrs := wordRun(properties); attrs != "" {
					value = "[" + value + "]" + attrs
				}
			}
		}
		if err != nil {
			return "", err
		}
		out.WriteString(value)
		if out.Len() > MaxSourceBytes {
			return "", fmt.Errorf("converted DOCX exceeds 16 MiB")
		}
	}
	return out.String(), nil
}

func (r *docxRenderer) image(n *wordNode) (string, error) {
	if r.save == nil {
		return "", nil
	}
	var id, alt string
	var visit func(*wordNode)
	visit = func(node *wordNode) {
		switch node.Name.Local {
		case "docPr", "cNvPr":
			if alt == "" {
				alt = node.attr("descr")
			}
		case "blip":
			if id == "" {
				id = node.attr("embed")
			}
		case "imagedata":
			if id == "" {
				id = node.attr("id")
			}
		}
		for _, child := range node.children {
			visit(child)
		}
	}
	visit(n)
	rel := r.rels[id]
	if !strings.HasSuffix(rel.attr("Type"), "/image") || strings.EqualFold(rel.attr("TargetMode"), "External") {
		return "", nil
	}
	target, err := url.PathUnescape(rel.attr("Target"))
	if err != nil || strings.ContainsAny(target, "\\:\x00?#") {
		return "", fmt.Errorf("invalid DOCX image path")
	}
	if !strings.HasPrefix(target, "/") {
		target = "word/" + target
	}
	target = strings.TrimPrefix(target, "/")
	if !strings.HasPrefix(target, "word/media/") || path.Clean(target) != target {
		return "", fmt.Errorf("invalid DOCX image path")
	}
	if alt == "" {
		alt = strings.TrimSuffix(path.Base(target), path.Ext(target))
	}
	destination, err := saveRaster(r.parts, r.saved, r.save, target)
	if err != nil {
		return "", err
	}
	if destination == "" {
		return "", nil
	}
	return richImage(alt, destination), nil
}

func richImage(alt, destination string) string {
	escaped := (&url.URL{Path: destination}).EscapedPath()
	escaped = strings.NewReplacer("(", "%28", ")", "%29", "|", "%7C").Replace(escaped)
	return "![" + richText(strings.Join(strings.Fields(alt), " ")) + "](" + escaped + ")"
}

func saveRaster(parts map[string]*zip.File, saved map[string]string, save AssetSaver, target string) (string, error) {
	destination, cached := saved[target]
	if !cached {
		entry := parts[target]
		if entry == nil {
			return "", nil
		}
		switch strings.ToLower(path.Ext(target)) {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		default:
			return "", nil
		}
		data, err := partBytes(entry)
		if err != nil {
			return "", err
		}
		format := rasterFormat(data)
		if format == "" {
			return "", fmt.Errorf("invalid or oversized Office raster image")
		}
		ext := "." + format
		if format == "jpeg" {
			ext = ".jpg"
		}
		destination, err = save(strings.TrimSuffix(path.Base(target), path.Ext(target))+ext, data)
		if err != nil {
			return "", err
		}
		saved[target] = destination
	}
	return destination, nil
}

func rasterFormat(data []byte) string {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 40_000_000/config.Height {
		return ""
	}
	switch format {
	case "jpeg", "gif", "png", "webp":
		return format
	}
	return ""
}
