package citations

import "strings"

func formatAPA7Group(ctx *formatContext, g CiteGroup, buf *richBuf) {
	if len(g.Items) == 1 && g.Items[0].Narrative {
		formatAPA7Narrative(ctx, g.Items[0], buf)
		return
	}
	parts := make([]string, 0, len(g.Items))
	for _, item := range g.Items {
		ref, ok := ctx.refMap[item.Key]
		if !ok {
			parts = append(parts, missingPlaceholder(item.Key))
			continue
		}
		if item.Narrative {
			var nb richBuf
			formatAPA7Narrative(ctx, item, &nb)
			parts = append(parts, nb.text())
			continue
		}
		sep := commaForRef(ref)
		year := yearWithDisambig(ctx, ref, true)
		var seg strings.Builder
		if item.Prefix != "" {
			seg.WriteString(item.Prefix)
			seg.WriteByte(' ')
		}
		if item.SuppressAuthor {
			seg.WriteString(year)
		} else {
			seg.WriteString(formatInTextAuthors(ref, " & ", 3))
			seg.WriteString(sep)
			seg.WriteString(year)
		}
		if loc := formatLocator(item.Label, item.Locator, StyleAPA7); loc != "" {
			seg.WriteString(sep)
			seg.WriteString(loc)
		}
		if item.Suffix != "" {
			seg.WriteString(sep)
			seg.WriteString(item.Suffix)
		}
		parts = append(parts, seg.String())
	}
	buf.plain("(" + strings.Join(parts, "; ") + ")")
}

func formatAPA7Narrative(ctx *formatContext, item CiteItem, buf *richBuf) {
	ref, ok := ctx.refMap[item.Key]
	if !ok {
		buf.plain(missingPlaceholder(item.Key))
		return
	}
	sep := commaForRef(ref)
	author := formatInTextAuthors(ref, " and ", 3)
	year := yearWithDisambig(ctx, ref, true)

	var paren strings.Builder
	if item.Prefix != "" {
		paren.WriteString(item.Prefix)
		paren.WriteByte(' ')
	}
	paren.WriteString(year)
	if loc := formatLocator(item.Label, item.Locator, StyleAPA7); loc != "" {
		paren.WriteString(sep)
		paren.WriteString(loc)
	}
	if item.Suffix != "" {
		paren.WriteString(sep)
		paren.WriteString(item.Suffix)
	}
	buf.plain(author + " (" + paren.String() + ")")
}

func formatAPA7AuthorName(n Name, thaana bool) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	if thaana || ContainsThaana(n.Family) || ContainsThaana(n.Given) {
		return displayFullName(n)
	}
	fam := displayFamily(n)
	init := formatInitials(n.Given, true, true)
	if init == "" {
		return fam
	}
	res := fam + ", " + init
	if n.Suffix != "" {
		res += ", " + strings.TrimSpace(n.Suffix)
	}
	return res
}

func formatAPA7EditorName(n Name, thaana bool) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	if thaana || ContainsThaana(n.Family) || ContainsThaana(n.Given) {
		return displayFullName(n)
	}
	fam := displayFamily(n)
	init := formatInitials(n.Given, true, true)
	if init == "" {
		return fam
	}
	return init + " " + fam
}

func formatAPA7AuthorsList(authors []Name, thaana bool) string {
	if len(authors) == 0 {
		return ""
	}
	formatted := make([]string, len(authors))
	for i, a := range authors {
		formatted[i] = formatAPA7AuthorName(a, thaana)
	}
	if thaana {
		if len(formatted) == 1 {
			return formatted[0]
		}
		if len(formatted) == 2 {
			return formatted[0] + " އަދި " + formatted[1]
		}
		return strings.Join(formatted[:len(formatted)-1], "، ") + " އަދި " + formatted[len(formatted)-1]
	}
	if len(formatted) == 1 {
		return formatted[0]
	}
	if len(formatted) <= 20 {
		return strings.Join(formatted[:len(formatted)-1], ", ") + ", & " + formatted[len(formatted)-1]
	}
	return strings.Join(formatted[:19], ", ") + ", ... " + formatted[len(formatted)-1]
}

func formatAPA7EditorsList(editors []Name, thaana bool) string {
	if len(editors) == 0 {
		return ""
	}
	formatted := make([]string, len(editors))
	for i, e := range editors {
		formatted[i] = formatAPA7EditorName(e, thaana)
	}
	if thaana {
		if len(formatted) == 1 {
			return formatted[0]
		}
		return strings.Join(formatted[:len(formatted)-1], "، ") + " އަދި " + formatted[len(formatted)-1]
	}
	if len(formatted) == 1 {
		return formatted[0] + " (Ed.)"
	}
	return strings.Join(formatted[:len(formatted)-1], ", ") + " & " + formatted[len(formatted)-1] + " (Eds.)"
}

func formatAPA7Bib(ctx *formatContext, ref Reference, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := yearWithDisambig(ctx, ref, true)
	title := SentenceCase(ref.Title)

	authors := ref.Author
	isEditorAsAuthor := false
	if len(authors) == 0 && len(ref.Editor) > 0 {
		authors = ref.Editor
		isEditorAsAuthor = true
	}

	if len(authors) > 0 {
		aStr := formatAPA7AuthorsList(authors, thaana)
		if isEditorAsAuthor && !thaana {
			if len(authors) == 1 {
				aStr += " (Ed.)."
			} else {
				aStr += " (Eds.)."
			}
		} else if !thaana {
			aStr = ensureTrailingPeriod(aStr)
		}
		buf.plain(aStr)
		buf.plain(" (" + year + "). ")
	} else {
		// Title in author position when no author/editor.
		if ref.Type == TypeBook || ref.Type == TypeReport || ref.Type == TypeThesis || ref.Type == TypeWebpage {
			buf.italic(title)
			buf.plain(". (" + year + "). ")
		} else {
			buf.plain(ensureTrailingPeriod(title) + " (" + year + "). ")
		}
	}

	hasAuthorPos := len(authors) > 0

	switch ref.Type {
	case TypeArticleJournal, TypeArticleNewspaper:
		if hasAuthorPos {
			buf.plain(ensureTrailingPeriod(title) + " ")
		}
		if ref.ContainerTitle != "" {
			buf.italic(ref.ContainerTitle)
			if ref.Volume != "" {
				buf.plain(", ")
				buf.italic(ref.Volume)
				if ref.Issue != "" {
					buf.plain("(" + ref.Issue + ")")
				}
			}
			if ref.Page != "" {
				buf.plain(", " + formatPages(ref.Page, true))
			}
			buf.plain(".")
		}
	case TypeBook:
		if hasAuthorPos {
			buf.italic(title)
			if ref.Edition != "" {
				buf.plain(" (" + ref.Edition + " ed.)")
			}
			buf.plain(".")
		}
		if ref.Publisher != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.Publisher))
		}
	case TypeChapter:
		if hasAuthorPos {
			buf.plain(ensureTrailingPeriod(title) + " ")
		}
		buf.plain("In ")
		if len(ref.Editor) > 0 {
			buf.plain(formatAPA7EditorsList(ref.Editor, thaana) + ", ")
		}
		if ref.ContainerTitle != "" {
			buf.italic(SentenceCase(ref.ContainerTitle))
		}
		if ref.Page != "" {
			buf.plain(" (pp. " + formatPages(ref.Page, true) + ")")
		}
		buf.plain(".")
		if ref.Publisher != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.Publisher))
		}
	case TypePaperConference:
		if hasAuthorPos {
			buf.plain(ensureTrailingPeriod(title) + " ")
		}
		if ref.ContainerTitle != "" {
			buf.plain("In ")
			buf.italic(ref.ContainerTitle)
			if ref.Page != "" {
				buf.plain(" (pp. " + formatPages(ref.Page, true) + ")")
			}
			buf.plain(".")
		}
		if ref.Publisher != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.Publisher))
		}
	case TypeWebpage:
		if hasAuthorPos {
			buf.italic(title)
			buf.plain(".")
		}
		if ref.ContainerTitle != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.ContainerTitle))
		} else if ref.Publisher != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.Publisher))
		}
	case TypeThesis:
		if hasAuthorPos {
			buf.italic(title)
			buf.plain(" [Doctoral dissertation")
			if ref.Publisher != "" {
				buf.plain(", " + ref.Publisher)
			}
			buf.plain("].")
		}
	case TypeReport, TypeDataset:
		if hasAuthorPos {
			buf.italic(title)
			buf.plain(".")
		}
		if ref.Publisher != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.Publisher))
		}
	default:
		if hasAuthorPos {
			buf.plain(ensureTrailingPeriod(title))
		}
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			buf.plain(".")
		} else if ref.Publisher != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.Publisher))
		}
	}

	if doiURL := FormatDOI(ref.DOI); doiURL != "" {
		buf.plain(" ")
		buf.link(doiURL, doiURL)
	} else if ref.URL != "" {
		buf.plain(" ")
		buf.link(ref.URL, ref.URL)
	}
}
