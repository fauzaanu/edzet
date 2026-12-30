package citations

import "strings"

func formatHarvardGroup(ctx *formatContext, g CiteGroup, buf *richBuf) {
	if len(g.Items) == 1 && g.Items[0].Narrative {
		formatHarvardNarrative(ctx, g.Items[0], buf)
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
			formatHarvardNarrative(ctx, item, &nb)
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
			seg.WriteString(formatInTextAuthors(ref, " and ", 3))
			seg.WriteString(sep)
			seg.WriteString(year)
		}
		if loc := formatLocator(item.Label, item.Locator, StyleHarvard); loc != "" {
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

func formatHarvardNarrative(ctx *formatContext, item CiteItem, buf *richBuf) {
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
	if loc := formatLocator(item.Label, item.Locator, StyleHarvard); loc != "" {
		paren.WriteString(sep)
		paren.WriteString(loc)
	}
	if item.Suffix != "" {
		paren.WriteString(sep)
		paren.WriteString(item.Suffix)
	}
	buf.plain(author + " (" + paren.String() + ")")
}

func formatHarvardAuthorName(n Name, thaana bool) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	if thaana || ContainsThaana(n.Family) || ContainsThaana(n.Given) {
		return displayFullName(n)
	}
	fam := displayFamily(n)
	init := formatInitials(n.Given, true, false)
	if init == "" {
		return fam
	}
	return fam + ", " + init
}

func formatHarvardAuthors(authors []Name, thaana bool) string {
	if len(authors) == 0 {
		return ""
	}
	formatted := make([]string, len(authors))
	for i, a := range authors {
		formatted[i] = formatHarvardAuthorName(a, thaana)
	}
	if thaana {
		if len(formatted) == 1 {
			return formatted[0]
		}
		return strings.Join(formatted[:len(formatted)-1], "، ") + " އަދި " + formatted[len(formatted)-1]
	}
	if len(formatted) == 1 {
		return formatted[0]
	}
	return strings.Join(formatted[:len(formatted)-1], ", ") + " and " + formatted[len(formatted)-1]
}

func formatHarvardBib(ctx *formatContext, ref Reference, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := yearWithDisambig(ctx, ref, true)

	if len(ref.Author) > 0 {
		buf.plain(formatHarvardAuthors(ref.Author, thaana) + " (" + year + ") ")
	} else {
		buf.plain("(" + year + ") ")
	}

	switch ref.Type {
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain("'" + ref.Title + "'")
		if ref.ContainerTitle != "" {
			buf.plain(", ")
			buf.italic(ref.ContainerTitle)
			if ref.Volume != "" {
				buf.plain(", " + ref.Volume)
				if ref.Issue != "" {
					buf.plain("(" + ref.Issue + ")")
				}
			}
			if ref.Page != "" {
				pPrefix := "p. "
				if strings.ContainsAny(ref.Page, "-–,") {
					pPrefix = "pp. "
				}
				buf.plain(", " + pPrefix + formatPages(ref.Page, true))
			}
		}
		buf.plain(".")
	case TypeBook:
		buf.italic(ref.Title)
		if ref.Edition != "" {
			buf.plain(". " + ref.Edition + " edn")
		}
		buf.plain(".")
		if pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher); pub != "" {
			buf.plain(" " + ensureTrailingPeriod(pub))
		}
	case TypeChapter:
		buf.plain("'" + ref.Title + "', in ")
		if len(ref.Editor) > 0 {
			edLabel := "(ed.)"
			if len(ref.Editor) > 1 {
				edLabel = "(eds)"
			}
			buf.plain(formatHarvardAuthors(ref.Editor, thaana) + " " + edLabel + " ")
		}
		buf.italic(ref.ContainerTitle)
		buf.plain(".")
		if pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher); pub != "" {
			buf.plain(" " + pub)
		}
		if ref.Page != "" {
			buf.plain(", pp. " + formatPages(ref.Page, true))
		}
		buf.plain(".")
	case TypeWebpage:
		buf.italic(ref.Title)
		buf.plain(".")
	default:
		buf.plain("'" + ref.Title + "'.")
		if pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher); pub != "" {
			buf.plain(" " + ensureTrailingPeriod(pub))
		}
	}

	if ref.URL != "" {
		buf.plain(" Available at: ")
		buf.link(ref.URL, ref.URL)
		if acc := formatLongDate(ref.Accessed); acc != "" {
			buf.plain(" (Accessed: " + acc + ")")
		}
		buf.plain(".")
	} else if doiURL := FormatDOI(ref.DOI); doiURL != "" {
		buf.plain(" Available at: ")
		buf.link(doiURL, doiURL)
		if acc := formatLongDate(ref.Accessed); acc != "" {
			buf.plain(" (Accessed: " + acc + ")")
		}
		buf.plain(".")
	}
}
