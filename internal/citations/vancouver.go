package citations

import (
	"strconv"
	"strings"
)

func formatVancouverGroup(ctx *formatContext, g CiteGroup, buf *richBuf) {
	if len(g.Items) == 1 && g.Items[0].Narrative {
		item := g.Items[0]
		ref, ok := ctx.refMap[item.Key]
		if !ok {
			buf.plain(missingPlaceholder(item.Key))
			return
		}
		num := ctx.citeNum[item.Key]
		author := formatInTextAuthors(ref, " and ", 3)
		buf.plain(author + " " + formatSingleVancouverParen(num, item))
		return
	}

	allPlain := len(g.Items) > 0
	nums := make([]int, 0, len(g.Items))
	for _, item := range g.Items {
		num, ok := ctx.citeNum[item.Key]
		if !ok || item.Prefix != "" || item.Suffix != "" || item.Locator != "" || item.Narrative {
			allPlain = false
			break
		}
		nums = append(nums, num)
	}

	if allPlain {
		buf.plain(compressVancouverNumbers(nums))
		return
	}

	parts := make([]string, 0, len(g.Items))
	for _, item := range g.Items {
		num, ok := ctx.citeNum[item.Key]
		if !ok {
			parts = append(parts, missingPlaceholder(item.Key))
			continue
		}
		var seg strings.Builder
		if item.Prefix != "" {
			seg.WriteString(item.Prefix)
			seg.WriteByte(' ')
		}
		seg.WriteString(strconv.Itoa(num))
		if loc := formatLocator(item.Label, item.Locator, StyleVancouver); loc != "" {
			seg.WriteString(", ")
			seg.WriteString(loc)
		}
		if item.Suffix != "" {
			seg.WriteString(", ")
			seg.WriteString(item.Suffix)
		}
		parts = append(parts, seg.String())
	}
	buf.plain("(" + strings.Join(parts, "; ") + ")")
}

func formatSingleVancouverParen(num int, item CiteItem) string {
	var seg strings.Builder
	if item.Prefix != "" {
		seg.WriteString(item.Prefix)
		seg.WriteByte(' ')
	}
	seg.WriteString(strconv.Itoa(num))
	if loc := formatLocator(item.Label, item.Locator, StyleVancouver); loc != "" {
		seg.WriteString(", ")
		seg.WriteString(loc)
	}
	if item.Suffix != "" {
		seg.WriteString(", ")
		seg.WriteString(item.Suffix)
	}
	return "(" + seg.String() + ")"
}

// compressVancouverNumbers formats sorted unique numbers in a single parenthesis:
// (1), (1, 2), (1–3), (1–3, 5).
func compressVancouverNumbers(nums []int) string {
	sorted := uniqueSortedInts(nums)
	if len(sorted) == 0 {
		return ""
	}
	var parts []string
	i := 0
	for i < len(sorted) {
		start := sorted[i]
		end := start
		for i+1 < len(sorted) && sorted[i+1] == end+1 {
			i++
			end = sorted[i]
		}
		if end-start >= 2 {
			parts = append(parts, strconv.Itoa(start)+"–"+strconv.Itoa(end))
		} else if end-start == 1 {
			parts = append(parts, strconv.Itoa(start), strconv.Itoa(end))
		} else {
			parts = append(parts, strconv.Itoa(start))
		}
		i++
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func formatVancouverAuthorName(n Name, thaana bool) string {
	if n.Literal != "" {
		return strings.TrimSpace(n.Literal)
	}
	if thaana || ContainsThaana(n.Family) || ContainsThaana(n.Given) {
		return displayFullName(n)
	}
	fam := displayFamily(n)
	init := formatInitials(n.Given, false, false)
	if init == "" {
		return fam
	}
	return fam + " " + init
}

func formatVancouverAuthors(authors []Name, thaana bool) string {
	if len(authors) == 0 {
		return ""
	}
	limit := len(authors)
	truncated := false
	if limit > 6 {
		limit = 6
		truncated = true
	}
	formatted := make([]string, limit)
	for i := 0; i < limit; i++ {
		formatted[i] = formatVancouverAuthorName(authors[i], thaana)
	}
	res := strings.Join(formatted, ", ")
	if truncated {
		if thaana {
			res += "، އަދި އެހެން ބޭފުޅުން"
		} else {
			res += ", et al."
		}
	}
	return res
}

func formatVancouverBib(ctx *formatContext, ref Reference, num int, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := ref.Issued.YearString()
	title := SentenceCase(ref.Title)

	buf.plain(strconv.Itoa(num) + ". ")
	if len(ref.Author) > 0 {
		buf.plain(ensureTrailingPeriod(formatVancouverAuthors(ref.Author, thaana)) + " ")
	}

	switch ref.Type {
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain(ensureTrailingPeriod(title) + " ")
		if ref.ContainerTitle != "" {
			buf.plain(ensureTrailingPeriod(ref.ContainerTitle) + " ")
		}
		var detail strings.Builder
		if year != "" {
			detail.WriteString(year)
		}
		if ref.Volume != "" {
			if detail.Len() > 0 {
				detail.WriteByte(';')
			}
			detail.WriteString(ref.Volume)
			if ref.Issue != "" {
				detail.WriteString("(" + ref.Issue + ")")
			}
		}
		if ref.Page != "" {
			detail.WriteString(":" + formatPages(ref.Page, false))
		}
		if detail.Len() > 0 {
			buf.plain(detail.String() + ".")
		}
	case TypeBook:
		buf.plain(ensureTrailingPeriod(title))
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		if pub != "" || year != "" {
			buf.plain(" ")
			if pub != "" {
				buf.plain(pub)
				if year != "" {
					buf.plain("; " + year)
				}
			} else {
				buf.plain(year)
			}
			buf.plain(".")
		}
	case TypeWebpage:
		buf.plain(title + " [Internet].")
		if ref.ContainerTitle != "" {
			buf.plain(" " + ref.ContainerTitle)
			if year != "" {
				buf.plain("; " + year)
			}
			buf.plain(".")
		} else if year != "" {
			buf.plain(" " + year + ".")
		}
		if acc := formatLongDate(ref.Accessed); acc != "" {
			buf.plain(" [cited " + acc + "].")
		}
		if ref.URL != "" {
			buf.plain(" Available from: ")
			buf.link(ref.URL, ref.URL)
			return
		}
	default:
		buf.plain(ensureTrailingPeriod(title))
		if year != "" {
			buf.plain(" " + year + ".")
		}
	}

	if cleanDOI := CleanDOI(ref.DOI); cleanDOI != "" {
		buf.plain(" doi:")
		buf.link(cleanDOI, FormatDOI(cleanDOI))
	} else if ref.URL != "" {
		buf.plain(" Available from: ")
		buf.link(ref.URL, ref.URL)
	}
}
