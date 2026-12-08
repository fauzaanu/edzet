package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"unicode"
)

const (
	wordNS         = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	relationshipNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	wordBreak      = `<w:r><w:br/></w:r>`
)

func DOCX(d Document) ([]byte, error) {
	docRTL := d.Direction == "rtl"
	var document bytes.Buffer
	fmt.Fprintf(&document, `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="%s" xmlns:r="%s"><w:body>`, wordNS, relationshipNS)
	markdown := wordMarkdown{out: &document, vaultMedia: d.Media != nil, docRTL: docRTL, typography: d.Typography}
	wordParagraph(&document, d.Title, 1, docRTL, d.Typography)
	for _, field := range d.Metadata {
		wordParagraph(&document, field.Label+"\n"+field.Text, 0, docRTL, d.Typography)
	}
	for _, block := range d.Blocks {
		if block.Heading > 0 || block.Closing {
			wordParagraph(&document, block.Text, block.Heading, docRTL, d.Typography)
		} else {
			markdown.write(block.Text)
		}
	}
	document.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="900" w:right="900" w:bottom="900" w:left="900" w:header="450" w:footer="450" w:gutter="0"/>`)
	if docRTL {
		document.WriteString(`<w:bidi/>`)
	}
	document.WriteString(`</w:sectPr></w:body></w:document>`)

	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	contentTypes := `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>`
	if len(markdown.lists) > 0 {
		contentTypes += `<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>`
	}
	type part struct{ name, content string }
	files := []part{
		{"[Content_Types].xml", contentTypes + "</Types>"},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", document.String()},
	}
	if len(markdown.lists) > 0 || len(markdown.links) > 0 {
		files = append(files, part{"word/_rels/document.xml.rels", markdown.relationships()})
	}
	if len(markdown.lists) > 0 {
		files = append(files, part{"word/numbering.xml", markdown.numbering()})
	}
	for _, file := range files {
		writer, err := archive.Create(file.name)
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write([]byte(file.content)); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func wordParagraph(out *bytes.Buffer, text string, heading int, docRTL bool, typography Typography) {
	if text == "" {
		return
	}
	style := wordRunStyle{heading: heading, typography: typography}
	startWordParagraph(out, wordBlockStyle{wordRunStyle: style, docRTL: docRTL})
	writeWordLines(out, text, style, docRTL)
	out.WriteString(`</w:p>`)
}

func startWordParagraph(out *bytes.Buffer, style wordBlockStyle) {
	out.WriteString(`<w:p><w:pPr>`)
	if style.heading > 0 {
		out.WriteString(`<w:keepNext/>`)
	}
	if style.numberID > 0 {
		fmt.Fprintf(out, `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="%d"/></w:numPr>`, style.numberID)
	}
	if style.quoteDepth > 0 || style.rule {
		out.WriteString(`<w:pBdr>`)
		if style.rule {
			out.WriteString(`<w:bottom w:val="single" w:sz="4" w:space="4" w:color="AAAAAA"/>`)
		}
		if style.quoteDepth > 0 {
			if style.docRTL {
				out.WriteString(`<w:right w:val="single" w:sz="12" w:space="8" w:color="AAAAAA"/>`)
			} else {
				out.WriteString(`<w:left w:val="single" w:sz="12" w:space="8" w:color="AAAAAA"/>`)
			}
		}
		out.WriteString(`</w:pBdr>`)
	}
	align := style.alignment
	if style.code {
		align = "left"
		out.WriteString(`<w:shd w:val="clear" w:fill="F5F5F5"/><w:bidi w:val="0"/>`)
	} else if style.docRTL {
		out.WriteString(`<w:bidi/>`)
	}
	out.WriteString(`<w:spacing w:after="180" w:line="360" w:lineRule="auto"/>`)
	if style.quoteDepth > 0 || (style.listDepth > 0 && style.numberID == 0) {
		if style.docRTL {
			fmt.Fprintf(out, `<w:ind w:right="%d"/>`, 360*(style.quoteDepth+style.listDepth))
		} else {
			fmt.Fprintf(out, `<w:ind w:left="%d"/>`, 360*(style.quoteDepth+style.listDepth))
		}
	}
	switch align {
	case "left", "center", "right":
	default:
		if style.docRTL {
			align = "right"
		} else {
			align = "left"
		}
	}
	fmt.Fprintf(out, `<w:jc w:val="%s"/>`, align)
	if style.heading > 0 {
		fmt.Fprintf(out, `<w:outlineLvl w:val="%d"/>`, style.heading-1)
	}
	out.WriteString(`</w:pPr>`)
}

func writeWordLines(out *bytes.Buffer, text string, style wordRunStyle, defaultRTL bool) {
	for index, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if index > 0 {
			out.WriteString(wordBreak)
		}
		writeWordRuns(out, line, style, defaultRTL)
	}
}

func writeWordRuns(out *bytes.Buffer, line string, style wordRunStyle, defaultRTL bool) {
	start := 0
	rtl := defaultRTL
	hasStrong := false
	for index, r := range line {
		nextRTL := r >= '\u0780' && r <= '\u07bf' || unicode.In(r, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Nko)
		if !nextRTL && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if hasStrong && nextRTL != rtl {
			wordRun(out, line[start:index], style, rtl)
			start = index
		}
		rtl, hasStrong = nextRTL, true
	}
	if start < len(line) {
		wordRun(out, line[start:], style, rtl)
	}
}

func wordRun(out *bytes.Buffer, text string, style wordRunStyle, rtl bool) {
	out.WriteString(`<w:r><w:rPr>`)
	if style.code {
		out.WriteString(`<w:rFonts w:ascii="Menlo" w:hAnsi="Menlo" w:cs="MV Faseyha"/>`)
	} else {
		dhivehi := strings.TrimSpace(style.typography.Dhivehi)
		if dhivehi == "" {
			dhivehi = "MV Faseyha"
		}
		english := strings.TrimSpace(style.typography.English)
		out.WriteString(`<w:rFonts`)
		if english != "" {
			out.WriteString(` w:ascii="`)
			_ = xml.EscapeText(out, []byte(english))
			out.WriteString(`" w:hAnsi="`)
			_ = xml.EscapeText(out, []byte(english))
			out.WriteByte('"')
		}
		out.WriteString(` w:cs="`)
		_ = xml.EscapeText(out, []byte(dhivehi))
		out.WriteString(`"/>`)
	}
	if style.heading > 0 || style.bold {
		out.WriteString(`<w:b/><w:bCs/>`)
	}
	if style.italic {
		out.WriteString(`<w:i/><w:iCs/>`)
	}
	if style.strike {
		out.WriteString(`<w:strike/>`)
	}
	if style.link {
		out.WriteString(`<w:color w:val="176AB7"/>`)
	}
	if style.heading > 0 {
		size := [...]int{36, 30, 27, 24, 22, 20}[min(style.heading, 6)-1]
		fmt.Fprintf(out, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, size, size)
	}
	if style.highlight {
		out.WriteString(`<w:highlight w:val="yellow"/>`)
	}
	if style.link {
		out.WriteString(`<w:u w:val="single"/>`)
	}
	if rtl {
		out.WriteString(`<w:rtl/>`)
	} else if style.code {
		out.WriteString(`<w:rtl w:val="0"/>`)
	}
	out.WriteString(`<w:lang w:val="en" w:bidi="dv-MV"/></w:rPr>`)
	for index, segment := range strings.Split(text, "\t") {
		if index > 0 {
			out.WriteString(`<w:tab/>`)
		}
		out.WriteString(`<w:t xml:space="preserve">`)
		_ = xml.EscapeText(out, []byte(segment))
		out.WriteString(`</w:t>`)
	}
	out.WriteString(`</w:r>`)
}
