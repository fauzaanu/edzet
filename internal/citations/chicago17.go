package citations

import "strings"

// --- Chicago 17th Author-Date ---

func formatChicagoAuthorGroup(ctx *formatContext, g CiteGroup, buf *richBuf) {
	if len(g.Items) == 1 && g.Items[0].Narrative {
		formatChicagoAuthorNarrative(ctx, g.Items[0], buf)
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
			formatChicagoAuthorNarrative(ctx, item, &nb)
			parts = append(parts, nb.text())
			continue
		}
		year := yearWithDisambig(ctx, ref, true)
		loc := formatLocator(item.Label, item.Locator, StyleChicago17Author)
		sep := commaForRef(ref)

		var seg strings.Builder
		if item.Prefix != "" {
			seg.WriteString(item.Prefix)
			seg.WriteByte(' ')
		}
		if item.SuppressAuthor {
			seg.WriteString(year)
		} else {
			// Chicago 17th Author-Date: NO comma between author and year, 4+ uses et al.
			seg.WriteString(formatInTextAuthors(ref, " and ", 4))
			seg.WriteByte(' ')
			seg.WriteString(year)
		}
		if loc != "" {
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

func formatChicagoAuthorNarrative(ctx *formatContext, item CiteItem, buf *richBuf) {
	ref, ok := ctx.refMap[item.Key]
	if !ok {
		buf.plain(missingPlaceholder(item.Key))
		return
	}
	author := formatInTextAuthors(ref, " and ", 4)
	year := yearWithDisambig(ctx, ref, true)
	loc := formatLocator(item.Label, item.Locator, StyleChicago17Author)
	sep := commaForRef(ref)

	var paren strings.Builder
	if item.Prefix != "" {
		paren.WriteString(item.Prefix)
		paren.WriteByte(' ')
	}
	paren.WriteString(year)
	if loc != "" {
		paren.WriteString(sep)
		paren.WriteString(loc)
	}
	if item.Suffix != "" {
		paren.WriteString(sep)
		paren.WriteString(item.Suffix)
	}
	buf.plain(author + " (" + paren.String() + ")")
}

func formatChicagoBibAuthors(authors []Name, thaana bool) string {
	if len(authors) == 0 {
		return ""
	}
	if thaana {
		names := make([]string, len(authors))
		for i, a := range authors {
			names[i] = displayFullName(a)
		}
		if len(names) == 1 {
			return names[0]
		}
		return strings.Join(names[:len(names)-1], "، ") + " އަދި " + names[len(names)-1]
	}
	if len(authors) == 1 {
		return displayInvertedName(authors[0])
	}
	if len(authors) == 2 {
		return displayInvertedName(authors[0]) + ", and " + displayFullName(authors[1])
	}
	parts := make([]string, len(authors))
	parts[0] = displayInvertedName(authors[0])
	for i := 1; i < len(authors); i++ {
		parts[i] = displayFullName(authors[i])
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
}

func formatChicagoNoteAuthors(authors []Name, thaana bool) string {
	if len(authors) == 0 {
		return ""
	}
	if thaana {
		if len(authors) == 1 {
			return displayFullName(authors[0])
		}
		if len(authors) == 2 {
			return displayFullName(authors[0]) + " އަދި " + displayFullName(authors[1])
		}
		if len(authors) >= 4 {
			return displayFullName(authors[0]) + " އަދި އެހެން ބޭފުޅުން"
		}
		return displayFullName(authors[0]) + "، " + displayFullName(authors[1]) + " އަދި " + displayFullName(authors[2])
	}
	if len(authors) == 1 {
		return displayFullName(authors[0])
	}
	if len(authors) == 2 {
		return displayFullName(authors[0]) + " and " + displayFullName(authors[1])
	}
	if len(authors) == 3 {
		return displayFullName(authors[0]) + ", " + displayFullName(authors[1]) + ", and " + displayFullName(authors[2])
	}
	return displayFullName(authors[0]) + " et al."
}

func formatChicagoAuthorBib(ctx *formatContext, ref Reference, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := yearWithDisambig(ctx, ref, true)

	if len(ref.Author) > 0 {
		buf.plain(ensureTrailingPeriod(formatChicagoBibAuthors(ref.Author, thaana)) + " ")
	}
	buf.plain(year + ". ")

	switch ref.Type {
	case TypeBook:
		buf.italic(ref.Title)
		buf.plain(".")
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		if pub != "" {
			buf.plain(" " + ensureTrailingPeriod(pub))
		}
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			if ref.Volume != "" {
				buf.plain(" " + ref.Volume)
				if ref.Issue != "" {
					buf.plain(" (" + ref.Issue + ")")
				}
			}
			if ref.Page != "" {
				buf.plain(": " + formatPages(ref.Page, true))
			}
			buf.plain(".")
		}
	case TypeChapter:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" In ")
			buf.italic(ref.ContainerTitle)
			if len(ref.Editor) > 0 {
				buf.plain(", edited by " + formatChicagoNoteAuthors(ref.Editor, thaana))
			}
			if ref.Page != "" {
				buf.plain(", " + formatPages(ref.Page, true))
			}
			buf.plain(".")
		}
		if pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher); pub != "" {
			buf.plain(" " + ensureTrailingPeriod(pub))
		}
	case TypeWebpage:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" " + ensureTrailingPeriod(ref.ContainerTitle))
		}
	default:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher); pub != "" {
			buf.plain(" " + ensureTrailingPeriod(pub))
		}
	}

	if doiURL := FormatDOI(ref.DOI); doiURL != "" {
		buf.plain(" ")
		buf.link(doiURL, doiURL)
		buf.plain(".")
	} else if ref.URL != "" {
		buf.plain(" ")
		buf.link(ref.URL, ref.URL)
		buf.plain(".")
	}
}

// --- Chicago 17th Notes & Bibliography ---

func formatChicagoNotesGroup(ctx *formatContext, g CiteGroup, buf *richBuf) {
	for i, item := range g.Items {
		if i > 0 {
			buf.plain("; ")
		}
		ref, ok := ctx.refMap[item.Key]
		if !ok {
			buf.plain(missingPlaceholder(item.Key))
			continue
		}
		if item.Prefix != "" {
			buf.plain(item.Prefix + " ")
		}
		if ctx.seenInNote[item.Key] {
			formatChicagoShortNote(ref, item, buf)
		} else {
			ctx.seenInNote[item.Key] = true
			formatChicagoFullNote(ref, item, buf)
		}
		if item.Suffix != "" {
			buf.plain(", " + item.Suffix)
		}
	}
	// End footnote with period unless it already ends with terminal punctuation.
	txt := buf.text()
	if txt != "" && !strings.HasSuffix(txt, ".") && !strings.HasSuffix(txt, "?") && !strings.HasSuffix(txt, "!") {
		buf.plain(".")
	}
}

func formatChicagoFullNote(ref Reference, item CiteItem, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := ref.Issued.YearString()
	loc := formatLocator(item.Label, item.Locator, StyleChicago17Notes)

	if len(ref.Author) > 0 && !item.SuppressAuthor {
		buf.plain(formatChicagoNoteAuthors(ref.Author, thaana) + ", ")
	}

	switch ref.Type {
	case TypeBook:
		buf.italic(ref.Title)
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		var parenParts []string
		if pub != "" {
			parenParts = append(parenParts, pub)
		}
		if year != "" {
			parenParts = append(parenParts, year)
		}
		if len(parenParts) > 0 {
			buf.plain(" (" + strings.Join(parenParts, ", ") + ")")
		}
		if loc != "" {
			buf.plain(", " + loc)
		}
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain(`"` + ref.Title + `,"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			if ref.Volume != "" {
				buf.plain(" " + ref.Volume)
				if ref.Issue != "" {
					buf.plain(", no. " + ref.Issue)
				}
			}
			if year != "" {
				buf.plain(" (" + year + ")")
			}
		}
		if loc != "" {
			buf.plain(": " + loc)
		} else if ref.Page != "" {
			buf.plain(": " + formatPages(ref.Page, true))
		}
		if doiURL := FormatDOI(ref.DOI); doiURL != "" {
			buf.plain(", ")
			buf.link(doiURL, doiURL)
		}
	case TypeChapter:
		buf.plain(`"` + ref.Title + `," in `)
		buf.italic(ref.ContainerTitle)
		if len(ref.Editor) > 0 {
			buf.plain(", ed. " + formatChicagoNoteAuthors(ref.Editor, thaana))
		}
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		var parenParts []string
		if pub != "" {
			parenParts = append(parenParts, pub)
		}
		if year != "" {
			parenParts = append(parenParts, year)
		}
		if len(parenParts) > 0 {
			buf.plain(" (" + strings.Join(parenParts, ", ") + ")")
		}
		if loc != "" {
			buf.plain(", " + loc)
		} else if ref.Page != "" {
			buf.plain(", " + formatPages(ref.Page, true))
		}
	case TypeWebpage:
		buf.plain(`"` + ref.Title + `,"`)
		if ref.ContainerTitle != "" {
			buf.plain(" " + ref.ContainerTitle)
		}
		if year != "" {
			buf.plain(", " + year)
		}
		if ref.URL != "" {
			buf.plain(", ")
			buf.link(ref.URL, ref.URL)
		}
	default:
		buf.italic(ref.Title)
		if year != "" {
			buf.plain(" (" + year + ")")
		}
		if loc != "" {
			buf.plain(", " + loc)
		}
	}
}

func formatChicagoShortNote(ref Reference, item CiteItem, buf *richBuf) {
	loc := formatLocator(item.Label, item.Locator, StyleChicago17Notes)
	shortT := shortTitleText(ref)

	if len(ref.Author) > 0 && !item.SuppressAuthor {
		buf.plain(formatInTextAuthors(ref, " and ", 4) + ", ")
	}
	if ref.Type == TypeBook || ref.Type == TypeReport || ref.Type == TypeThesis {
		buf.italic(shortT)
		if loc != "" {
			buf.plain(", " + loc)
		}
	} else {
		if loc != "" {
			buf.plain(`"` + shortT + `," ` + loc)
		} else {
			buf.plain(`"` + shortT + `."`)
		}
	}
}

func formatChicagoNotesBib(ctx *formatContext, ref Reference, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := ref.Issued.YearString()

	if len(ref.Author) > 0 {
		buf.plain(ensureTrailingPeriod(formatChicagoBibAuthors(ref.Author, thaana)) + " ")
	}

	switch ref.Type {
	case TypeBook:
		buf.italic(ref.Title)
		buf.plain(".")
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		var parts []string
		if pub != "" {
			parts = append(parts, pub)
		}
		if year != "" {
			parts = append(parts, year)
		}
		if len(parts) > 0 {
			buf.plain(" " + strings.Join(parts, ", ") + ".")
		}
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			if ref.Volume != "" {
				buf.plain(" " + ref.Volume)
				if ref.Issue != "" {
					buf.plain(", no. " + ref.Issue)
				}
			}
			if year != "" {
				buf.plain(" (" + year + ")")
			}
			if ref.Page != "" {
				buf.plain(": " + formatPages(ref.Page, true))
			}
			buf.plain(".")
		}
	case TypeChapter:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" In ")
			buf.italic(ref.ContainerTitle)
			if len(ref.Editor) > 0 {
				buf.plain(", edited by " + formatChicagoNoteAuthors(ref.Editor, thaana))
			}
			if ref.Page != "" {
				buf.plain(", " + formatPages(ref.Page, true))
			}
			buf.plain(".")
		}
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		var parts []string
		if pub != "" {
			parts = append(parts, pub)
		}
		if year != "" {
			parts = append(parts, year)
		}
		if len(parts) > 0 {
			buf.plain(" " + strings.Join(parts, ", ") + ".")
		}
	case TypeWebpage:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		var parts []string
		if ref.ContainerTitle != "" {
			parts = append(parts, ref.ContainerTitle)
		}
		if year != "" {
			parts = append(parts, year)
		}
		if len(parts) > 0 {
			buf.plain(" " + strings.Join(parts, ", ") + ".")
		}
	default:
		buf.italic(ref.Title)
		buf.plain(".")
		if year != "" {
			buf.plain(" " + year + ".")
		}
	}

	if doiURL := FormatDOI(ref.DOI); doiURL != "" {
		buf.plain(" ")
		buf.link(doiURL, doiURL)
		buf.plain(".")
	} else if ref.URL != "" {
		buf.plain(" ")
		buf.link(ref.URL, ref.URL)
		buf.plain(".")
	}
}

func formatPlacePublisher(place, publisher string) string {
	place = strings.TrimSpace(place)
	publisher = strings.TrimSpace(publisher)
	if place != "" && publisher != "" {
		return place + ": " + publisher
	}
	if publisher != "" {
		return publisher
	}
	return place
}
