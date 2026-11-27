package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"unicode"
)

const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

func DOCX(d Document) ([]byte, error) {
	var document bytes.Buffer
	fmt.Fprintf(&document, `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="%s"><w:body>`, wordNS)
	wordParagraph(&document, d.Title, 1)
	for _, field := range d.Metadata {
		wordParagraph(&document, field.Label+"\n"+field.Text, 0)
	}
	for _, block := range d.Blocks {
		wordParagraph(&document, block.Text, block.Heading)
	}
	document.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="900" w:right="900" w:bottom="900" w:left="900" w:header="450" w:footer="450" w:gutter="0"/><w:bidi/></w:sectPr></w:body></w:document>`)

	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	files := []struct{ name, content string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", document.String()},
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

func wordParagraph(out *bytes.Buffer, text string, heading int) {
	if text == "" {
		return
	}
	out.WriteString(`<w:p><w:pPr>`)
	if heading > 0 {
		out.WriteString(`<w:keepNext/>`)
	}
	out.WriteString(`<w:bidi/><w:spacing w:after="180" w:line="360" w:lineRule="auto"/><w:jc w:val="right"/>`)
	if heading > 0 {
		fmt.Fprintf(out, `<w:outlineLvl w:val="%d"/>`, heading-1)
	}
	out.WriteString(`</w:pPr>`)
	// Set direction per run so English text, numbers and punctuation retain bidi order.
	for index, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if index > 0 {
			out.WriteString(`<w:r><w:br/></w:r>`)
		}
		writeWordRuns(out, line, heading)
	}
	out.WriteString(`</w:p>`)
}

func writeWordRuns(out *bytes.Buffer, line string, heading int) {
	start := 0
	rtl := true
	hasStrong := false
	for index, r := range line {
		nextRTL := r >= '\u0780' && r <= '\u07bf' || unicode.In(r, unicode.Arabic, unicode.Hebrew)
		if !nextRTL && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if hasStrong && nextRTL != rtl {
			wordRun(out, line[start:index], heading, rtl)
			start = index
		}
		rtl, hasStrong = nextRTL, true
	}
	if start < len(line) {
		wordRun(out, line[start:], heading, rtl)
	}
}

func wordRun(out *bytes.Buffer, text string, heading int, rtl bool) {
	out.WriteString(`<w:r><w:rPr><w:rFonts w:ascii="MV Faseyha" w:hAnsi="MV Faseyha" w:cs="MV Faseyha"/>`)
	if heading > 0 {
		out.WriteString(`<w:b/><w:bCs/>`)
		size := 28
		if heading == 1 {
			size = 36
		}
		fmt.Fprintf(out, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, size, size)
	}
	if rtl {
		out.WriteString(`<w:rtl/>`)
	}
	out.WriteString(`<w:lang w:val="en" w:bidi="dv-MV"/></w:rPr><w:t xml:space="preserve">`)
	// bytes.Buffer never returns a write error.
	_ = xml.EscapeText(out, []byte(text))
	out.WriteString(`</w:t></w:r>`)
}
