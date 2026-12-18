package presentations

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"edzet/internal/model"
)

// BuildPreview returns a structured, UI-friendly summary of deck for revision
// preview.
func BuildPreview(deck Deck) *model.DeckPreview {
	slides := make([]model.SlidePreviewItem, 0, len(deck.Slides))
	for i, slide := range deck.Slides {
		title, text := SlideSummaryText(slide)
		slides = append(slides, model.SlidePreviewItem{
			Index:   i,
			ID:      slide.ID,
			Layout:  slide.Layout,
			Title:   title,
			Text:    text,
			Notes:   strings.TrimSpace(slide.Notes),
			Hidden:  slide.Hidden,
			Section: slide.Section,
		})
	}
	return &model.DeckPreview{
		Design:     deck.Settings.Design,
		ThemeName:  themeLabel(deck.Settings),
		Size:       deck.Settings.Size,
		SlideCount: len(deck.Slides),
		Slides:     slides,
	}
}

// Diff compares two parsed decks and returns theme metadata plus per-slide
// status entries (added, removed, modified, reordered, unchanged).
func Diff(fromDeck, toDeck Deck) *model.DeckDiff {
	fromThemeJSON, _ := json.Marshal(fromDeck.Settings.Theme)
	toThemeJSON, _ := json.Marshal(toDeck.Settings.Theme)
	themeChanged := string(fromThemeJSON) != string(toThemeJSON) || fromDeck.Settings.Design != toDeck.Settings.Design

	diff := &model.DeckDiff{
		ThemeChanged:   themeChanged,
		FromTheme:      themeLabel(fromDeck.Settings),
		ToTheme:        themeLabel(toDeck.Settings),
		FromSlideCount: len(fromDeck.Slides),
		ToSlideCount:   len(toDeck.Slides),
		Slides:         []model.SlideDiffItem{},
	}

	// Build ID-based lookup when slide IDs are unique and non-empty.
	fromByID := make(map[string]int, len(fromDeck.Slides))
	fromIDCounts := make(map[string]int, len(fromDeck.Slides))
	for _, s := range fromDeck.Slides {
		if s.ID != "" {
			fromIDCounts[s.ID]++
		}
	}
	for i, s := range fromDeck.Slides {
		if s.ID != "" && fromIDCounts[s.ID] == 1 {
			fromByID[s.ID] = i
		}
	}

	toIDCounts := make(map[string]int, len(toDeck.Slides))
	for _, s := range toDeck.Slides {
		if s.ID != "" {
			toIDCounts[s.ID]++
		}
	}

	matchedFrom := make(map[int]bool, len(fromDeck.Slides))
	toMatches := make([]int, len(toDeck.Slides))
	for j, s := range toDeck.Slides {
		toMatches[j] = -1
		if s.ID != "" && toIDCounts[s.ID] == 1 {
			if i, ok := fromByID[s.ID]; ok {
				toMatches[j] = i
				matchedFrom[i] = true
			}
		}
	}
	// Positional fallback for slides without unique IDs.
	for j := range toDeck.Slides {
		if toMatches[j] != -1 {
			continue
		}
		if j < len(fromDeck.Slides) && !matchedFrom[j] && fromDeck.Slides[j].ID == "" && toDeck.Slides[j].ID == "" {
			toMatches[j] = j
			matchedFrom[j] = true
		}
	}

	// Emit removed slides first (in original order) where they do not exist in toDeck,
	// interleaved cleanly by emitting all toDeck slides in order and appending
	// removed slides at their original position anchor.
	type entry struct {
		sortKey int
		subKey  int
		item    model.SlideDiffItem
	}
	var entries []entry

	for j, toSlide := range toDeck.Slides {
		fromIdx := toMatches[j]
		toTitle, toText := SlideSummaryText(toSlide)
		if fromIdx == -1 {
			diff.AddedCount++
			entries = append(entries, entry{
				sortKey: j,
				subKey:  1,
				item: model.SlideDiffItem{
					Status:    "added",
					SlideID:   toSlide.ID,
					FromIndex: -1,
					ToIndex:   j,
					Title:     toTitle,
					ToLayout:  toSlide.Layout,
					ToText:    toText,
					ToNotes:   strings.TrimSpace(toSlide.Notes),
				},
			})
			continue
		}
		fromSlide := fromDeck.Slides[fromIdx]
		fromTitle, fromText := SlideSummaryText(fromSlide)
		title := toTitle
		if title == "" {
			title = fromTitle
		}
		fromNotes := strings.TrimSpace(fromSlide.Notes)
		toNotes := strings.TrimSpace(toSlide.Notes)
		notesChanged := fromNotes != toNotes
		contentChanged := !slideContentEqual(fromSlide, toSlide)

		status := "unchanged"
		switch {
		case contentChanged:
			status = "modified"
			diff.ModifiedCount++
		case fromIdx != j:
			status = "reordered"
			diff.ReorderedCount++
		default:
			diff.UnchangedCount++
		}
		entries = append(entries, entry{
			sortKey: j,
			subKey:  1,
			item: model.SlideDiffItem{
				Status:       status,
				SlideID:      toSlide.ID,
				FromIndex:    fromIdx,
				ToIndex:      j,
				Title:        title,
				FromLayout:   fromSlide.Layout,
				ToLayout:     toSlide.Layout,
				FromText:     fromText,
				ToText:       toText,
				NotesChanged: notesChanged,
				FromNotes:    fromNotes,
				ToNotes:      toNotes,
			},
		})
	}

	for i, fromSlide := range fromDeck.Slides {
		if matchedFrom[i] {
			continue
		}
		diff.RemovedCount++
		fromTitle, fromText := SlideSummaryText(fromSlide)
		entries = append(entries, entry{
			sortKey: i,
			subKey:  0,
			item: model.SlideDiffItem{
				Status:     "removed",
				SlideID:    fromSlide.ID,
				FromIndex:  i,
				ToIndex:    -1,
				Title:      fromTitle,
				FromLayout: fromSlide.Layout,
				FromText:   fromText,
				FromNotes:  strings.TrimSpace(fromSlide.Notes),
			},
		})
	}

	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.sortKey != b.sortKey {
			if a.sortKey < b.sortKey {
				return -1
			}
			return 1
		}
		if a.subKey != b.subKey {
			if a.subKey < b.subKey {
				return -1
			}
			return 1
		}
		return 0
	})
	for _, e := range entries {
		diff.Slides = append(diff.Slides, e.item)
	}
	return diff
}

// SlideSummaryText extracts a display title and readable text summary from a slide.
func SlideSummaryText(slide Slide) (string, string) {
	var title string
	var parts []string

	if len(slide.Slots) > 0 {
		if t, ok := slide.Slots["title"].(string); ok && strings.TrimSpace(t) != "" {
			title = firstLine(t)
		}
		keys := make([]string, 0, len(slide.Slots))
		for k := range slide.Slots {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if s := stringifySlot(slide.Slots[k]); s != "" {
				parts = append(parts, s)
			}
		}
	}

	for _, el := range slide.Elements {
		switch el.Type {
		case ElementText:
			txt := strings.TrimSpace(el.Text)
			if txt == "" {
				continue
			}
			if title == "" && (el.Placeholder == "title" || strings.HasPrefix(txt, "#")) {
				title = firstLine(txt)
			}
			parts = append(parts, txt)
		case ElementTable:
			if len(el.Table) > 0 {
				var rows []string
				for _, row := range el.Table {
					rows = append(rows, strings.Join(row, " | "))
				}
				parts = append(parts, strings.Join(rows, "\n"))
			}
		case ElementChart:
			if el.Chart != nil && strings.TrimSpace(el.Chart.Title) != "" {
				parts = append(parts, strings.TrimSpace(el.Chart.Title))
			}
		case ElementImage:
			if strings.TrimSpace(el.Alt) != "" {
				parts = append(parts, "[Image: "+strings.TrimSpace(el.Alt)+"]")
			}
		}
	}

	body := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if title == "" && body != "" {
		title = firstLine(body)
	}
	return title, body
}

func stringifySlot(val any) string {
	switch v := val.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var out []string
		for _, item := range v {
			if s := stringifySlot(item); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, "\n")
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var out []string
		for _, k := range keys {
			if s := stringifySlot(v[k]); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, " — ")
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func slideContentEqual(a, b Slide) bool {
	if a.Layout != b.Layout || a.Variant != b.Variant || a.Section != b.Section ||
		a.Background != b.Background || a.Hidden != b.Hidden || a.Notes != b.Notes ||
		len(a.Elements) != len(b.Elements) || len(a.Slots) != len(b.Slots) || len(a.Extra) != len(b.Extra) ||
		(a.BackgroundFill == nil) != (b.BackgroundFill == nil) ||
		(a.Transition == nil) != (b.Transition == nil) {
		return false
	}
	// Normalize IDs out of the content equality check so content changes are
	// compared independent of ID.
	a.ID = ""
	b.ID = ""
	rawA, errA := json.Marshal(a)
	rawB, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(rawA) == string(rawB)
}

func themeLabel(settings Settings) string {
	if name := strings.TrimSpace(settings.Theme.Name); name != "" {
		return name
	}
	if settings.Design >= 2 {
		return "Design v2"
	}
	return "Default"
}
