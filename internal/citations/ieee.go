package citations

import (
	"sort"
	"strconv"
	"strings"
)

func formatIEEEGroup(ctx *formatContext, g CiteGroup, buf *richBuf) {
	if len(g.Items) == 1 && g.Items[0].Narrative {
		item := g.Items[0]
		ref, ok := ctx.refMap[item.Key]
		if !ok {
			buf.plain(missingPlaceholder(item.Key))
			return
		}
		num := ctx.citeNum[item.Key]
		author := formatInTextAuthors(ref, " and ", 3)
		bracket := formatSingleIEEEBracket(num, item)
		buf.plain(author + " " + bracket)
		return
	}

	// Check if all items are plain numeric citations eligible for range compression.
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
		buf.plain(compressIEEENumbers(nums))
		return
	}

	parts := make([]string, 0, len(g.Items))
	for _, item := range g.Items {
		num, ok := ctx.citeNum[item.Key]
		if !ok {
			parts = append(parts, missingPlaceholder(item.Key))
			continue
		}
		parts = append(parts, formatSingleIEEEBracket(num, item))
	}
	buf.plain(strings.Join(parts, ", "))
}

func formatSingleIEEEBracket(num int, item CiteItem) string {
	var seg strings.Builder
	if item.Prefix != "" {
		seg.WriteString(item.Prefix)
		seg.WriteByte(' ')
	}
	seg.WriteString(strconv.Itoa(num))
	if loc := formatLocator(item.Label, item.Locator, StyleIEEE); loc != "" {
		seg.WriteString(", ")
		seg.WriteString(loc)
	}
	if item.Suffix != "" {
		seg.WriteString(", ")
		seg.WriteString(item.Suffix)
	}
	return "[" + seg.String() + "]"
}

// compressIEEENumbers formats sorted unique citation numbers with IEEE range syntax:
// [1], [1], [2], [1]–[3], [1]–[3], [5].
func compressIEEENumbers(nums []int) string {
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
			parts = append(parts, "["+strconv.Itoa(start)+"]–["+strconv.Itoa(end)+"]")
		} else if end-start == 1 {
			parts = append(parts, "["+strconv.Itoa(start)+"]", "["+strconv.Itoa(end)+"]")
		} else {
			parts = append(parts, "["+strconv.Itoa(start)+"]")
		}
		i++
	}
	return strings.Join(parts, ", ")
}

func uniqueSortedInts(nums []int) []int {
	if len(nums) == 0 {
		return nil
	}
	cp := make([]int, len(nums))
	copy(cp, nums)
	sort.Ints(cp)
	out := cp[:0]
	for _, n := range cp {
		if len(out) == 0 || out[len(out)-1] != n {
			out = append(out, n)
		}
	}
	return out
}

func formatIEEEAuthorName(n Name, thaana bool) string {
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

func formatIEEEAuthors(authors []Name, thaana bool) string {
	if len(authors) == 0 {
		return ""
	}
	if thaana {
		if len(authors) == 1 {
			return displayFullName(authors[0])
		}
		if len(authors) > 6 {
			return displayFullName(authors[0]) + " އަދި އެހެން ބޭފުޅުން"
		}
		names := make([]string, len(authors))
		for i, a := range authors {
			names[i] = displayFullName(a)
		}
		return strings.Join(names[:len(names)-1], "، ") + " އަދި " + names[len(names)-1]
	}
	if len(authors) > 6 {
		return formatIEEEAuthorName(authors[0], false) + " et al."
	}
	formatted := make([]string, len(authors))
	for i, a := range authors {
		formatted[i] = formatIEEEAuthorName(a, false)
	}
	if len(formatted) == 1 {
		return formatted[0]
	}
	if len(formatted) == 2 {
		return formatted[0] + " and " + formatted[1]
	}
	return strings.Join(formatted[:len(formatted)-1], ", ") + ", and " + formatted[len(formatted)-1]
}

func formatIEEEBib(ctx *formatContext, ref Reference, num int, buf *richBuf) {
	thaana := IsThaanaRef(ref)
	year := ref.Issued.YearString()

	buf.plain("[" + strconv.Itoa(num) + "] ")
	if len(ref.Author) > 0 {
		buf.plain(formatIEEEAuthors(ref.Author, thaana) + ", ")
	}

	switch ref.Type {
	case TypeArticleJournal, TypeArticleNewspaper:
		buf.plain(`"` + ref.Title + `,"`)
		if ref.ContainerTitle != "" {
			buf.plain(" ")
			buf.italic(ref.ContainerTitle)
		}
		if ref.Volume != "" {
			buf.plain(", vol. " + ref.Volume)
		}
		if ref.Issue != "" {
			buf.plain(", no. " + ref.Issue)
		}
		if ref.Page != "" {
			pPrefix := "p. "
			if strings.ContainsAny(ref.Page, "-–,") {
				pPrefix = "pp. "
			}
			buf.plain(", " + pPrefix + formatPages(ref.Page, true))
		}
		if year != "" {
			buf.plain(", " + year)
		}
		buf.plain(".")
	case TypeBook:
		buf.italic(ref.Title)
		buf.plain(".")
		pub := formatPlacePublisher(ref.PublisherPlace, ref.Publisher)
		if pub != "" {
			buf.plain(" " + pub)
			if year != "" {
				buf.plain(", " + year)
			}
			buf.plain(".")
		} else if year != "" {
			buf.plain(" " + year + ".")
		}
	case TypePaperConference, TypeChapter:
		buf.plain(`"` + ref.Title + `,"`)
		if ref.ContainerTitle != "" {
			buf.plain(" in ")
			buf.italic(ref.ContainerTitle)
		}
		if year != "" {
			buf.plain(", " + year)
		}
		if ref.Page != "" {
			buf.plain(", pp. " + formatPages(ref.Page, true))
		}
		buf.plain(".")
	case TypeWebpage:
		buf.plain(`"` + ref.Title + `,"`)
		if ref.ContainerTitle != "" {
			buf.plain(" " + ref.ContainerTitle)
		}
		if year != "" {
			buf.plain(", " + year)
		}
		buf.plain(".")
		if ref.URL != "" {
			buf.plain(" [Online]. Available: ")
			buf.link(ref.URL, ref.URL)
			return
		}
	default:
		buf.plain(`"` + ref.Title + `,"`)
		if year != "" {
			buf.plain(" " + year)
		}
		buf.plain(".")
	}

	if cleanDOI := CleanDOI(ref.DOI); cleanDOI != "" {
		buf.plain(" doi: ")
		buf.link(cleanDOI, FormatDOI(cleanDOI))
		buf.plain(".")
	} else if ref.URL != "" {
		buf.plain(" [Online]. Available: ")
		buf.link(ref.URL, ref.URL)
	}
}
