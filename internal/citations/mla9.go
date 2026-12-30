package citations

import "strings"

func formatMLA9Group(ctx *formatContext, g CiteGroup, buf *richBuf) {
	if len(g.Items) == 1 && g.Items[0].Narrative {
		formatMLA9Narrative(ctx, g.Items[0], buf)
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
			formatMLA9Narrative(ctx, item, &nb)
			parts = append(parts, nb.text())
			continue
		}
		loc := formatLocator(item.Label, item.Locator, StyleMLA9)
		isNonPageLabel := item.Locator != "" && item.Label != "" && item.Label != "p." && item.Label != "pp."

		var seg strings.Builder
		if item.Prefix != "" {
			seg.WriteString(item.Prefix)
			seg.WriteByte(' ')
		}
		if item.SuppressAuthor {
			if loc != "" {
				seg.WriteString(loc)
			} else {
				seg.WriteString(shortTitleText(ref))
			}
		} else {
			seg.WriteString(formatInTextAuthors(ref, " and ", 3))
			if loc != "" {
				if isNonPageLabel {
					seg.WriteString(commaForRef(ref))
				} else {
					seg.WriteByte(' ')
				}
				seg.WriteString(loc)
			}
		}
		if item.Suffix != "" {
			seg.WriteString(commaForRef(ref))
			seg.WriteString(item.Suffix)
		}
		parts = append(parts, seg.String())
	}
	buf.plain("(" + strings.Join(parts, "; ") + ")")
}

func formatMLA9Narrative(ctx *formatContext, item CiteItem, buf *richBuf) {
	ref, ok := ctx.refMap[item.Key]
	if !ok {
		buf.plain(missingPlaceholder(item.Key))
		return
	}
	author := formatInTextAuthors(ref, " and ", 3)
	loc := formatLocator(item.Label, item.Locator, StyleMLA9)
	if loc == "" && item.Suffix == "" && item.Prefix == "" {
		buf.plain(author)
		return
	}
	var paren strings.Builder
	if item.Prefix != "" {
		paren.WriteString(item.Prefix)
		if loc != "" {
			paren.WriteByte(' ')
		}
	}
	paren.WriteString(loc)
	if item.Suffix != "" {
		if paren.Len() > 0 {
			paren.WriteString(commaForRef(ref))
		}
		paren.WriteString(item.Suffix)
	}
	buf.plain(author + " (" + paren.String() + ")")
}

func formatMLA9Authors(authors []Name, thaana bool) string {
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
		return displayFullName(authors[0]) + " އަދި އެހެން ބޭފުޅުން"
	}
	if len(authors) == 1 {
		return displayInvertedName(authors[0])
	}
	if len(authors) == 2 {
		return displayInvertedName(authors[0]) + ", and " + displayFullName(authors[1])
	}
	return displayInvertedName(authors[0]) + ", et al."
}

func formatMLA9Bib(ctx *formatContext, ref Reference, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := ref.Issued.YearString()

	authors := ref.Author
	if len(authors) > 0 {
		buf.plain(ensureTrailingPeriod(formatMLA9Authors(authors, thaana)) + " ")
	}

	switch ref.Type {
	case TypeBook:
		buf.italic(ref.Title)
		buf.plain(".")
		var pubParts []string
		if ref.Edition != "" {
			pubParts = append(pubParts, ref.Edition+" ed.")
		}
		if ref.Publisher != "" {
			pubParts = append(pubParts, ref.Publisher)
		}
		if year != "" {
			pubParts = append(pubParts, year)
		}
		if len(pubParts) > 0 {
			buf.plain(" " + strings.Join(pubParts, ", ") + ".")
		}
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			var meta []string
			if ref.Volume != "" {
				meta = append(meta, "vol. "+ref.Volume)
			}
			if ref.Issue != "" {
				meta = append(meta, "no. "+ref.Issue)
			}
			if year != "" {
				meta = append(meta, year)
			}
			if ref.Page != "" {
				pPrefix := "p. "
				if strings.ContainsAny(ref.Page, "-–,") {
					pPrefix = "pp. "
				}
				meta = append(meta, pPrefix+formatPages(ref.Page, true))
			}
			if len(meta) > 0 {
				buf.plain(", " + strings.Join(meta, ", "))
			}
			buf.plain(".")
		} else if year != "" {
			buf.plain(" " + year + ".")
		}
	case TypeChapter, TypePaperConference:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			var meta []string
			if len(ref.Editor) > 0 {
				edNames := make([]string, len(ref.Editor))
				for i, e := range ref.Editor {
					edNames[i] = displayFullName(e)
				}
				meta = append(meta, "edited by "+strings.Join(edNames, " and "))
			}
			if ref.Publisher != "" {
				meta = append(meta, ref.Publisher)
			}
			if year != "" {
				meta = append(meta, year)
			}
			if ref.Page != "" {
				meta = append(meta, "pp. "+formatPages(ref.Page, true))
			}
			if len(meta) > 0 {
				buf.plain(", " + strings.Join(meta, ", "))
			}
			buf.plain(".")
		}
	case TypeWebpage:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
			if year != "" {
				buf.plain(", " + year)
			}
			if ref.URL != "" {
				buf.plain(", ")
				buf.link(ref.URL, ref.URL)
			}
			buf.plain(".")
			return
		}
		if year != "" {
			buf.plain(" " + year + ".")
		}
	default:
		buf.plain(`"` + ensureTrailingPeriod(ref.Title) + `"`)
		var meta []string
		if ref.Publisher != "" {
			meta = append(meta, ref.Publisher)
		}
		if year != "" {
			meta = append(meta, year)
		}
		if len(meta) > 0 {
			buf.plain(" " + strings.Join(meta, ", ") + ".")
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
