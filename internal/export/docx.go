package export

import (
	"archive/zip"
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"edzet/internal/docmodel"
)

// The DOCX engine writes WordprocessingML by hand from a resolved docmodel
// document (both dialects). Every container whose children the schema orders
// (pPr, rPr, tblPr, trPr, tcPr, sectPr) is written through one ordered
// element set, so the sequence always follows ECMA-376 whatever order the
// code sets properties in. Units: twips = pt*20, font sizes in half-points,
// borders in eighths of a point, EMU = pt*12700, pct widths = percent*50.

const (
	wordNS         = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	relationshipNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRelNS   = "http://schemas.openxmlformats.org/package/2006/relationships"
	relBase        = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"

	// maxDOCXMedia bounds the images one DOCX embeds, as for PPTX.
	maxDOCXMedia = 64 << 20
)

// wordNamespaces is declared on every story part (document, headers,
// footers, notes and comments).
const wordNamespaces = `xmlns:w="` + wordNS + `" xmlns:r="` + relationshipNS + `"` +
	` xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"` +
	` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
	` xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"` +
	` xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"` +
	` xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office"` +
	` xmlns:w10="urn:schemas-microsoft-com:office:word"` +
	` xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"` +
	` xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" mc:Ignorable="w14"`

// elemSchema pre-indexes an ECMA-376 child sequence so elems uses a fixed
// stack array instead of a map per pPr/rPr/tblPr/trPr/tcPr/sectPr.
type elemSchema struct {
	order []string
	index map[string]int
}

func makeElemSchema(order ...string) *elemSchema {
	idx := make(map[string]int, len(order))
	for i, name := range order {
		idx[name] = i
	}
	return &elemSchema{order: order, index: idx}
}

// Schema sequences (ECMA-376 Part 1, transitional). Elements not listed
// here are never written.
var (
	pPrOrder = makeElemSchema("w:pStyle", "w:keepNext", "w:keepLines", "w:pageBreakBefore", "w:framePr", "w:widowControl",
		"w:numPr", "w:pBdr", "w:shd", "w:tabs", "w:bidi", "w:spacing", "w:ind", "w:contextualSpacing", "w:jc",
		"w:outlineLvl", "w:rPr", "w:sectPr")
	rPrOrder = makeElemSchema("w:rStyle", "w:rFonts", "w:b", "w:bCs", "w:i", "w:iCs", "w:caps", "w:smallCaps", "w:strike",
		"w:dstrike", "w:noProof", "w:vanish", "w:color", "w:spacing", "w:sz", "w:szCs", "w:highlight", "w:u",
		"w:shd", "w:fitText", "w:vertAlign", "w:rtl", "w:cs", "w:lang")
	tblPrOrder = makeElemSchema("w:tblStyle", "w:tblpPr", "w:tblOverlap", "w:bidiVisual", "w:tblW", "w:jc", "w:tblInd",
		"w:tblBorders", "w:shd", "w:tblLayout", "w:tblCellMar", "w:tblLook", "w:tblCaption", "w:tblDescription")
	trPrOrder = makeElemSchema("w:cantSplit", "w:trHeight", "w:tblHeader")
	tcPrOrder = makeElemSchema("w:tcW", "w:gridSpan", "w:vMerge", "w:tcBorders", "w:shd", "w:noWrap", "w:tcMar",
		"w:vAlign")
	sectPrOrder = makeElemSchema("w:headerReference", "w:footerReference", "w:footnotePr", "w:endnotePr", "w:type",
		"w:pgSz", "w:pgMar", "w:pgBorders", "w:lnNumType", "w:pgNumType", "w:cols", "w:vAlign", "w:titlePg",
		"w:bidi", "w:docGrid")
)

// elems collects child elements and writes them in schema order. Repeated
// elements (header references) keep the order they were added in.
type elems struct {
	schema *elemSchema
	single [24]string
	multi  map[int][]string
	count  int
}

func newElems(schema *elemSchema) elems { return elems{schema: schema} }

func (e *elems) set(name, markup string) {
	idx, ok := e.schema.index[name]
	if !ok {
		return
	}
	if e.multi != nil {
		if len(e.multi[idx]) > 0 {
			delete(e.multi, idx)
			if markup == "" {
				e.count--
			}
		} else if e.single[idx] == "" && markup != "" {
			e.count++
		} else if e.single[idx] != "" && markup == "" {
			e.count--
		}
	} else {
		if e.single[idx] == "" && markup != "" {
			e.count++
		} else if e.single[idx] != "" && markup == "" {
			e.count--
		}
	}
	e.single[idx] = markup
}

func (e *elems) add(name, markup string) {
	if markup == "" {
		return
	}
	idx, ok := e.schema.index[name]
	if !ok {
		return
	}
	if e.single[idx] == "" && (e.multi == nil || len(e.multi[idx]) == 0) {
		e.single[idx] = markup
		e.count++
		return
	}
	if e.multi == nil {
		e.multi = make(map[int][]string, 2)
	}
	if e.single[idx] != "" {
		e.multi[idx] = append(e.multi[idx], e.single[idx])
		e.single[idx] = ""
	}
	e.multi[idx] = append(e.multi[idx], markup)
}

func (e *elems) has(name string) bool {
	idx, ok := e.schema.index[name]
	if !ok {
		return false
	}
	if e.single[idx] != "" {
		return true
	}
	return e.multi != nil && len(e.multi[idx]) > 0
}

func (e *elems) innerLen() int {
	total := 0
	n := len(e.schema.order)
	for i := 0; i < n; i++ {
		if s := e.single[i]; s != "" {
			total += len(s)
		} else if e.multi != nil {
			for _, item := range e.multi[i] {
				total += len(item)
			}
		}
	}
	return total
}

func (e *elems) writeInner(out *strings.Builder) {
	n := len(e.schema.order)
	for i := 0; i < n; i++ {
		if s := e.single[i]; s != "" {
			out.WriteString(s)
		} else if e.multi != nil {
			for _, item := range e.multi[i] {
				out.WriteString(item)
			}
		}
	}
}

func (e *elems) inner() string {
	if e.count == 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(e.innerLen())
	e.writeInner(&out)
	return out.String()
}

// wrap writes <tag>children</tag>, or "" when there are none and empty is false.
func (e *elems) wrap(tag string, empty bool) string {
	if e.count == 0 {
		if !empty {
			return ""
		}
		return "<" + tag + "></" + tag + ">"
	}
	var out strings.Builder
	out.Grow(len(tag)*2 + 5 + e.innerLen())
	out.WriteByte('<')
	out.WriteString(tag)
	out.WriteByte('>')
	e.writeInner(&out)
	out.WriteString("</")
	out.WriteString(tag)
	out.WriteByte('>')
	return out.String()
}

// xs escapes text for XML content and attribute values, dropping characters
// XML 1.0 cannot carry in a single pass with zero allocations for clean strings.
func xs(s string) string {
	needsSlow := false
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c < 0x20 || c == '&' || c == '<' || c == '>' || c == '"' || c == '\'' {
				needsSlow = true
				break
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || r == 0xFFFE || r == 0xFFFF {
			needsSlow = true
			break
		}
		i += size
	}
	if !needsSlow {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	last := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			var esc string
			switch c {
			case '"':
				esc = "&#34;"
			case '\'':
				esc = "&#39;"
			case '&':
				esc = "&amp;"
			case '<':
				esc = "&lt;"
			case '>':
				esc = "&gt;"
			case '\t':
				esc = "&#x9;"
			case '\n':
				esc = "&#xA;"
			case '\r':
				esc = "&#xD;"
			default:
				if c < 0x20 {
					b.WriteString(s[last:i])
					i++
					last = i
					continue
				}
				i++
				continue
			}
			b.WriteString(s[last:i])
			b.WriteString(esc)
			i++
			last = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString(s[last:i])
			b.WriteString("\uFFFD")
			i += size
			last = i
			continue
		}
		if r == 0xFFFE || r == 0xFFFF {
			b.WriteString(s[last:i])
			i += size
			last = i
			continue
		}
		i += size
	}
	b.WriteString(s[last:])
	return b.String()
}

// relSet holds the relationships of one part.
type relSet struct {
	rels  []rel
	index map[relKey]string
}

type relKey struct {
	kind, target string
	external     bool
}

type rel struct{ id, kind, target, mode string }

func (s *relSet) add(kind, target string, external bool) string {
	key := relKey{kind: kind, target: target, external: external}
	if s.index != nil {
		if id, ok := s.index[key]; ok {
			return id
		}
	} else {
		s.index = make(map[relKey]string, 8)
	}
	id := "rId" + strconv.Itoa(len(s.rels)+1)
	mode := ""
	if external {
		mode = "External"
	}
	s.rels = append(s.rels, rel{id: id, kind: kind, target: target, mode: mode})
	s.index[key] = id
	return id
}

func (s *relSet) xml() string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<Relationships xmlns="` + packageRelNS + `">`)
	for _, r := range s.rels {
		out.WriteString(`<Relationship Id="` + r.id + `" Type="` + relBase + r.kind + `" Target="` + xs(r.target) + `"`)
		if r.mode != "" {
			out.WriteString(` TargetMode="` + r.mode + `"`)
		}
		out.WriteString(`/>`)
	}
	out.WriteString(`</Relationships>`)
	return out.String()
}

type docxPart struct {
	name, contentType, content string
	rels                       *relSet
}

// DOCX renders a Word document.
func DOCX(d Document) ([]byte, error) {
	data, _, err := DOCXWithWarnings(d)
	return data, err
}

// DOCXWithWarnings renders a Word document and reports what Word cannot
// show exactly (list formats without a Word equivalent, images that could
// not be embedded, formulas kept as TeX).
func DOCXWithWarnings(d Document) ([]byte, []docmodel.Warning, error) {
	m := d.model()
	return docxFromModel(d, m, nil)
}

func docxFromModel(d Document, m *richModel, sectionWatermarks map[string]string) ([]byte, []docmodel.Warning, error) {
	return docxFromModelWithMedia(d, m, sectionWatermarks, nil)
}

func docxFromModelWithMedia(d Document, m *richModel, sectionWatermarks map[string]string, sharedMedia *docxMediaShared) ([]byte, []docmodel.Warning, error) {
	w := newDocxWriter(d, m)
	if sharedMedia != nil {
		w.media = newDocxMediaWithShared(d, sharedMedia)
	}
	w.sectionWatermarks = sectionWatermarks
	w.render()
	parts := w.packageParts()

	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	write := func(name string, data []byte) error {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.Modified = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		writer, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = writer.Write(data)
		return err
	}
	if err := write("[Content_Types].xml", []byte(w.contentTypes(parts))); err != nil {
		return nil, nil, err
	}
	if err := write("_rels/.rels", []byte(w.packageRels())); err != nil {
		return nil, nil, err
	}
	for _, part := range parts {
		if err := write(part.name, []byte(part.content)); err != nil {
			return nil, nil, err
		}
		if part.rels != nil && len(part.rels.rels) > 0 {
			dir, file := splitPartName(part.name)
			if err := write(dir+"_rels/"+file+".rels", []byte(part.rels.xml())); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, media := range w.media.files {
		if err := write("word/"+media.name, media.data); err != nil {
			return nil, nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, nil, err
	}
	warnings := append(append([]docmodel.Warning{}, m.warnings...), w.warnings...)
	return out.Bytes(), warnings, nil
}

func splitPartName(name string) (string, string) {
	i := strings.LastIndex(name, "/")
	return name[:i+1], name[i+1:]
}

const (
	ctMain      = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
	ctStyles    = "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"
	ctSettings  = "application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"
	ctFontTable = "application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml"
	ctNumbering = "application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"
	ctHeader    = "application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"
	ctFooter    = "application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"
	ctFootnotes = "application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"
	ctEndnotes  = "application/vnd.openxmlformats-officedocument.wordprocessingml.endnotes+xml"
	ctComments  = "application/vnd.openxmlformats-officedocument.wordprocessingml.comments+xml"
	ctCore      = "application/vnd.openxmlformats-package.core-properties+xml"
	ctApp       = "application/vnd.openxmlformats-officedocument.extended-properties+xml"
)

func (w *docxWriter) contentTypes(parts []docxPart) string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	out.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	out.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	exts := map[string]string{}
	for _, media := range w.media.files {
		exts[media.ext] = media.contentType
	}
	keys := make([]string, 0, len(exts))
	for k := range exts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, ext := range keys {
		out.WriteString(`<Default Extension="` + ext + `" ContentType="` + exts[ext] + `"/>`)
	}
	out.WriteString(`<Override PartName="/docProps/core.xml" ContentType="` + ctCore + `"/>`)
	out.WriteString(`<Override PartName="/docProps/app.xml" ContentType="` + ctApp + `"/>`)
	for _, part := range parts {
		if part.contentType != "" {
			out.WriteString(`<Override PartName="/` + part.name + `" ContentType="` + part.contentType + `"/>`)
		}
	}
	out.WriteString(`</Types>`)
	return out.String()
}

func (w *docxWriter) packageRels() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<Relationships xmlns="` + packageRelNS + `">` +
		`<Relationship Id="rId1" Type="` + relBase + `officeDocument" Target="word/document.xml"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
		`<Relationship Id="rId3" Type="` + relBase + `extended-properties" Target="docProps/app.xml"/>` +
		`</Relationships>`
}

func (w *docxWriter) packageParts() []docxPart {
	docRels := w.rels
	parts := []docxPart{}
	docRels.add("styles", "styles.xml", false)
	docRels.add("settings", "settings.xml", false)
	docRels.add("fontTable", "fontTable.xml", false)
	parts = append(parts,
		docxPart{name: "word/styles.xml", contentType: ctStyles, content: w.stylesXML()},
		docxPart{name: "word/settings.xml", contentType: ctSettings, content: w.settingsXML()},
		docxPart{name: "word/fontTable.xml", contentType: ctFontTable, content: w.fontTableXML()},
	)
	if w.num.used() {
		docRels.add("numbering", "numbering.xml", false)
		parts = append(parts, docxPart{name: "word/numbering.xml", contentType: ctNumbering, content: w.num.xml()})
	}
	if len(w.footnotes) > 0 {
		docRels.add("footnotes", "footnotes.xml", false)
		parts = append(parts, docxPart{name: "word/footnotes.xml", contentType: ctFootnotes, content: w.notesXML(false), rels: w.footRels})
	}
	if len(w.endnotes) > 0 {
		docRels.add("endnotes", "endnotes.xml", false)
		parts = append(parts, docxPart{name: "word/endnotes.xml", contentType: ctEndnotes, content: w.notesXML(true), rels: w.endRels})
	}
	if len(w.comments) > 0 {
		docRels.add("comments", "comments.xml", false)
		parts = append(parts, docxPart{name: "word/comments.xml", contentType: ctComments, content: w.commentsXML()})
	}
	for _, band := range w.bandParts {
		ct := ctHeader
		if band.footer {
			ct = ctFooter
		}
		parts = append(parts, docxPart{name: "word/" + band.file, contentType: ct, content: band.content, rels: band.rels})
	}
	parts = append(parts,
		docxPart{name: "docProps/core.xml", content: w.coreXML()},
		docxPart{name: "docProps/app.xml", content: w.appXML()},
	)
	// document.xml last, once every relationship is known.
	parts = append([]docxPart{{name: "word/document.xml", contentType: ctMain, content: w.documentXML(), rels: docRels}}, parts...)
	return parts
}

func (w *docxWriter) documentXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<w:document ` + wordNamespaces + `><w:body>` + w.body.String() + w.finalSectPr + `</w:body></w:document>`
}

func (w *docxWriter) coreXML() string {
	title := w.resolvedTitle()
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:dcmitype="http://purl.org/dc/dcmitype/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:title>` + xs(title) + `</dc:title><dc:creator>Edzet</dc:creator><dc:language>` + xs(w.language()) + `</dc:language></cp:coreProperties>`
}

func (w *docxWriter) language() string {
	if w.rtl {
		return "dv-MV"
	}
	return "en-US"
}

func (w *docxWriter) appXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties" xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes"><Application>Edzet</Application><DocSecurity>0</DocSecurity></Properties>`
}

func (w *docxWriter) settingsXML() string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<w:settings xmlns:w="` + wordNS + `" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math">`)
	out.WriteString(`<w:zoom w:percent="100"/>`)
	if w.layout().Page.MirrorMargins {
		out.WriteString(`<w:mirrorMargins/>`)
	}
	fmt.Fprintf(&out, `<w:defaultTabStop w:val="%d"/>`, w.tabWidth())
	if w.hasBand("even") {
		out.WriteString(`<w:evenAndOddHeaders/>`)
	}
	out.WriteString(`<w:characterSpacingControl w:val="doNotCompress"/>`)
	notes := w.layout().Notes
	out.WriteString(`<w:footnotePr>`)
	if f := wordNumFmt(notes.FootnoteFormat); f != "" && notes.FootnoteFormat != "" {
		out.WriteString(`<w:numFmt w:val="` + f + `"/>`)
	}
	if r := noteRestart(notes.Restart); r != "" {
		out.WriteString(`<w:numRestart w:val="` + r + `"/>`)
	}
	out.WriteString(`<w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr>`)
	out.WriteString(`<w:endnotePr>`)
	if f := wordNumFmt(notes.EndnoteFormat); f != "" && notes.EndnoteFormat != "" {
		out.WriteString(`<w:numFmt w:val="` + f + `"/>`)
	}
	out.WriteString(`<w:endnote w:id="-1"/><w:endnote w:id="0"/></w:endnotePr>`)
	out.WriteString(`<w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat>`)
	out.WriteString(`<m:mathPr><m:mathFont m:val="Cambria Math"/></m:mathPr>`)
	out.WriteString(`<w:themeFontLang w:val="en-US" w:bidi="dv-MV"/>`)
	out.WriteString(`</w:settings>`)
	return out.String()
}

func noteRestart(restart string) string {
	switch restart {
	case "page":
		return "eachPage"
	case "section":
		return "eachSect"
	}
	return ""
}

func (w *docxWriter) fontTableXML() string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<w:fonts xmlns:w="` + wordNS + `">`)
	names := make([]string, 0, len(w.fonts))
	for name := range w.fonts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		out.WriteString(`<w:font w:name="` + xs(name) + `"><w:charset w:val="00"/><w:family w:val="auto"/><w:pitch w:val="variable"/></w:font>`)
	}
	out.WriteString(`</w:fonts>`)
	return out.String()
}
