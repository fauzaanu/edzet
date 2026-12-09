package export

import (
	"strconv"
	"strings"

	"edzet/internal/docmodel"
)

// wordStyleNames gives Edzet's built-in styles Word's own names, so Word
// treats them as its built-in styles (headings in the navigation pane and
// TOC fields, captions in lists of figures).
var wordStyleNames = map[string]string{
	"Normal": "Normal", "Title": "Title", "Subtitle": "Subtitle", "Quote": "Quote", "Caption": "caption",
	"Header": "header", "Footer": "footer", "FootnoteText": "footnote text", "ListParagraph": "List Paragraph",
	"Signature": "Signature", "Code": "HTML Preformatted",
}

func wordStyleName(id string) string {
	if name, ok := wordStyleNames[id]; ok {
		return name
	}
	if strings.HasPrefix(id, "Heading") && len(id) == 8 {
		return "heading " + id[7:]
	}
	if strings.HasPrefix(id, "TOC") && len(id) == 4 {
		return "toc " + id[3:]
	}
	return id
}

func (w *docxWriter) stylesXML() string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<w:styles xmlns:w="` + wordNS + `">`)
	normal := docmodel.Props{}
	for k, v := range w.res.Normal {
		normal[k] = v
	}
	if _, ok := normal["dvFont"]; !ok {
		normal["dvFont"] = "MV Faseyha"
	}
	out.WriteString(`<w:docDefaults><w:rPrDefault>`)
	out.WriteString(orEmpty(w.rPr(normal, normal, runOpts{}), `<w:rPr/>`))
	out.WriteString(`</w:rPrDefault><w:pPrDefault>`)
	out.WriteString(orEmpty(w.pPr(normal, false, paraOpts{}, ""), `<w:pPr/>`))
	out.WriteString(`</w:pPrDefault></w:docDefaults>`)
	out.WriteString(`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style>`)
	out.WriteString(`<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/>` +
		`<w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`)
	defined := map[string]bool{"Normal": true, "TableNormal": true}
	for _, name := range w.res.StyleOrder {
		s := w.res.Styles[name]
		if s == nil || defined[name] {
			continue
		}
		defined[name] = true
		typ := s.Type
		if typ == "" {
			typ = "paragraph"
		}
		out.WriteString(`<w:style w:type="` + typ + `" w:styleId="` + xs(name) + `">`)
		out.WriteString(`<w:name w:val="` + xs(wordStyleName(name)) + `"/>`)
		basedOn := s.BasedOn
		if basedOn == "" && typ == "paragraph" {
			basedOn = "Normal"
		}
		if basedOn != "" && basedOn != name && w.res.Styles[basedOn] != nil {
			out.WriteString(`<w:basedOn w:val="` + xs(basedOn) + `"/>`)
		}
		if s.Next != "" && w.res.Styles[s.Next] != nil && typ == "paragraph" {
			out.WriteString(`<w:next w:val="` + xs(s.Next) + `"/>`)
		}
		out.WriteString(`<w:qFormat/>`)
		rtl := false
		if d, ok := s.Own["dir"].(string); ok {
			rtl = d == "rtl"
		}
		switch typ {
		case "paragraph":
			out.WriteString(w.pPr(s.Own, rtl, paraOpts{}, ""))
			out.WriteString(w.styleRPr(s.Own))
		case "character":
			out.WriteString(w.styleRPr(s.Own))
		}
		out.WriteString(`</w:style>`)
	}
	extras := []struct{ id, xml string }{
		{"Hyperlink", `<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:uiPriority w:val="99"/><w:unhideWhenUsed/><w:rPr><w:color w:val="0563C1"/><w:u w:val="single"/></w:rPr></w:style>`},
		{"FootnoteReference", `<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"/><w:uiPriority w:val="99"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style>`},
		{"EndnoteReference", `<w:style w:type="character" w:styleId="EndnoteReference"><w:name w:val="endnote reference"/><w:uiPriority w:val="99"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style>`},
		{"EndnoteText", `<w:style w:type="paragraph" w:styleId="EndnoteText"><w:name w:val="endnote text"/><w:basedOn w:val="FootnoteText"/></w:style>`},
		{"CommentText", `<w:style w:type="paragraph" w:styleId="CommentText"><w:name w:val="annotation text"/><w:basedOn w:val="Normal"/><w:rPr><w:sz w:val="20"/><w:szCs w:val="20"/></w:rPr></w:style>`},
		{"CommentReference", `<w:style w:type="character" w:styleId="CommentReference"><w:name w:val="annotation reference"/><w:rPr><w:sz w:val="16"/><w:szCs w:val="16"/></w:rPr></w:style>`},
	}
	for _, extra := range extras {
		if !defined[extra.id] {
			if extra.id == "EndnoteText" && !defined["FootnoteText"] {
				continue
			}
			out.WriteString(extra.xml)
		}
	}
	out.WriteString(`</w:styles>`)
	return out.String()
}

// styleRPr writes a style's run properties without the per-run language,
// which docDefaults carries.
func (w *docxWriter) styleRPr(own docmodel.Props) string {
	r := w.rPr(own, own, runOpts{})
	r = strings.Replace(r, `<w:lang w:val="en-US" w:bidi="dv-MV"/>`, "", 1)
	if r == `<w:rPr></w:rPr>` {
		return ""
	}
	return r
}

func orEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// tabWidth is the default tab interval in twips.
func (w *docxWriter) tabWidth() int {
	if v, ok := twips(w.layout().Defaults["tabWidth"]); ok && v > 0 {
		return v
	}
	return 720
}

var _ = strconv.Itoa
