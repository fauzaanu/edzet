package export

import (
	"bytes"
	"fmt"
	"strings"

	"edzet/internal/docmodel"
)

// noteRef writes a footnote or endnote reference. The first reference to a
// note creates it; later references repeat its label as superscript text.
func (w *docxWriter) noteRef(n *docmodel.Inline, c inlineCtx) {
	note := w.doc.Footnotes[n.Arg]
	if note == nil {
		w.textRuns("["+n.Arg+"]", docmodel.Props{}, c.base, c)
		return
	}
	w.writeFootnote(n.Arg, note, c)
}

func (w *docxWriter) writeFootnote(key string, note *docmodel.Footnote, c inlineCtx) {
	if _, seen := w.noteIDs[key]; seen {
		cc := c
		cc.extra = docmodel.Props{"sup": true}
		direct, full := w.runProps(cc)
		w.textRuns(note.Label, direct, full, cc)
		return
	}
	endnote := note.Endnote
	list := &w.footnotes
	rels := w.footRels
	tag, refTag, style := "w:footnote", "w:footnoteRef", "FootnoteReference"
	if endnote {
		list, rels = &w.endnotes, w.endRels
		tag, refTag, style = "w:endnote", "w:endnoteRef", "EndnoteReference"
	}
	id := len(*list) + 1
	w.noteIDs[key] = id
	fmt.Fprintf(w.out, `<w:r><w:rPr><w:rStyle w:val="%s"/></w:rPr><%sReference w:id="%d"/></w:r>`, style, tag, id)

	// Render the note's body into its own story.
	saveOut, saveRels, saveMarks := w.out, w.cur, w.pendingMarks
	var buf bytes.Buffer
	w.out, w.cur, w.pendingMarks = &buf, rels, nil
	fmt.Fprintf(&buf, `<%s w:id="%d">`, tag, id)
	ctx := blockCtx{width: w.sect.textWidth(), nested: true, style: "FootnoteText"}
	if endnote && w.styleID("EndnoteText") != "" {
		ctx.style = "EndnoteText"
	}
	ref := `<w:r><w:rPr><w:rStyle w:val="` + style + `"/></w:rPr><` + refTag + `/></w:r><w:r><w:t xml:space="preserve"> </w:t></w:r>`
	if len(note.Blocks) == 0 {
		buf.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + ctx.style + `"/></w:pPr>` + ref + `</w:p>`)
	}
	for i, b := range note.Blocks {
		if i == 0 && b.Kind == docmodel.KindParagraph {
			w.paragraph(b, ctx, paraOpts{before: ref}, b.Inlines)
			continue
		}
		if i == 0 {
			buf.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + ctx.style + `"/></w:pPr>` + ref + `</w:p>`)
		}
		w.block(b, ctx)
	}
	if endsWithTable(buf.Bytes()) {
		buf.WriteString(`<w:p/>`)
	}
	fmt.Fprintf(&buf, `</%s>`, tag)
	*list = append(*list, buf.String())
	w.out, w.cur, w.pendingMarks = saveOut, saveRels, saveMarks
}

// notesXML writes footnotes.xml or endnotes.xml, starting with the
// separator (id -1) and continuation separator (id 0) Word requires.
func (w *docxWriter) notesXML(endnotes bool) string {
	root, tag, notes := "w:footnotes", "w:footnote", w.footnotes
	if endnotes {
		root, tag, notes = "w:endnotes", "w:endnote", w.endnotes
	}
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	out.WriteString(`<` + root + ` ` + wordNamespaces + `>`)
	out.WriteString(`<` + tag + ` w:type="separator" w:id="-1"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:r><w:separator/></w:r></w:p></` + tag + `>`)
	out.WriteString(`<` + tag + ` w:type="continuationSeparator" w:id="0"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:r><w:continuationSeparator/></w:r></w:p></` + tag + `>`)
	for _, note := range notes {
		out.WriteString(note)
	}
	out.WriteString(`</` + root + `>`)
	return out.String()
}

// comment returns the w:id of a comment body from edzet_layout.comments,
// adding it to comments.xml the first time, or -1 when it is not defined.
func (w *docxWriter) comment(id string) int {
	if n, ok := w.commentIDs[id]; ok {
		return n
	}
	note := w.layout().Comments[id]
	if note == nil {
		w.warn(docmodel.WarnMissingAnchor, "comment "+id+" has no body in edzet_layout.comments")
		w.commentIDs[id] = -1
		return -1
	}
	n := len(w.comments)
	w.commentIDs[id] = n
	author := note.Author
	if author == "" {
		author = "Edzet"
	}
	initials := ""
	for _, word := range strings.Fields(author) {
		initials += string([]rune(word)[:1])
	}
	date := ""
	if _, d := revision("x|" + note.Date); d != "" {
		date = ` w:date="` + d + `"`
	}
	rtl := docmodel.DetectDirection(note.Text) == "rtl"
	ppr := `<w:pPr><w:pStyle w:val="CommentText"/>`
	rpr := ""
	if rtl {
		ppr += `<w:bidi/>`
		rpr = `<w:rPr><w:rtl/></w:rPr>`
	}
	ppr += `</w:pPr>`
	w.comments = append(w.comments, fmt.Sprintf(`<w:comment w:id="%d" w:author="%s"%s w:initials="%s"><w:p>%s`+
		`<w:r><w:rPr><w:rStyle w:val="CommentReference"/></w:rPr><w:annotationRef/></w:r><w:r>%s<w:t xml:space="preserve">%s</w:t></w:r></w:p></w:comment>`,
		n, xs(author), date, xs(initials), ppr, rpr, xs(note.Text)))
	return n
}

func (w *docxWriter) commentsXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<w:comments ` + wordNamespaces + `>` + strings.Join(w.comments, "") + `</w:comments>`
}
