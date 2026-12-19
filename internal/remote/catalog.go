package remote

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/docmodel"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

// Plugin document kinds are portable Markdown subtypes. Workspace tabs and
// plugin data paths are not document kinds.
func pluginKind(kind model.DocumentKind) bool {
	return model.IsValidDocumentKind(string(kind)) && !slices.Contains(model.BuiltinDocumentKinds, kind)
}

func markdownKind(kind model.DocumentKind) bool {
	switch kind {
	case model.DocumentNote, model.DocumentLetter, model.DocumentStory, model.DocumentArticle, model.DocumentEssay, model.DocumentKindCustom:
		return true
	}
	return pluginKind(kind)
}

var (
	catalogComment   = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)
	catalogLink      = regexp.MustCompile(`\]\((?:[^()\n]|\([^()\n]*\))*\)`)
	catalogReference = regexp.MustCompile(`(?m)^ {0,3}\[[^^\]\n][^\]\n]*\]:[ \t]*\S+[^\n]*`)
	catalogURL       = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.\-]*://|//|www\.|mailto:|data:|file:|javascript:|plugin:|[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}\b)[^\s<>"']*`)
)

func catalogText(text string) string {
	return catalogURL.ReplaceAllString(text, "")
}

func catalogMarkdown(body string) string {
	body = catalogComment.ReplaceAllString(body, "")
	body = catalogReference.ReplaceAllString(body, "")
	body = catalogLink.ReplaceAllString(body, "]()")
	return catalogText(body)
}

func markdownSource(d model.Document) []byte {
	if !markdownKind(d.Kind) || d.DeletedAt != nil {
		return failure("denied")
	}
	if len(d.Body) > 1<<20 {
		return failure("too_large")
	}
	// Keep the source layout shape for the local reader, but only include
	// validated text styles. Never forward the open-ended frontmatter map.
	layout, _ := docmodel.ParseLayout(d.Layout)
	settings := map[string]any{"dialect": layout.Dialect}
	if len(layout.Defaults) > 0 {
		settings["defaults"] = layout.Defaults
	}
	if len(layout.Styles) > 0 {
		styles := make(map[string]docmodel.Props, len(layout.Styles))
		for name, style := range layout.Styles {
			props := style.Props
			if props == nil {
				props = docmodel.Props{}
			}
			if style.BasedOn != "" {
				props["basedOn"] = style.BasedOn
			}
			styles[name] = props
		}
		settings["styles"] = styles
	}
	raw, err := json.Marshal(settings)
	if err != nil || catalogURL.Match(raw) {
		return failure("unsupported")
	}
	return encode(map[string]any{"ok": true, "version": d.Version, "body": catalogMarkdown(d.Body), "layout": string(raw)})
}

// Search the visible snapshot supplied by Handle. Searching stored bodies
// directly would make hidden data observable even through match IDs alone.
func (s *Session) searchFiles(ctx context.Context, ap activeProject, docs []model.Document, query string) []byte {
	query = strings.TrimSpace(query)
	if query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 200 {
		return failure("invalid")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	needle := strings.ToLower(query)
	snippets := map[string]string{}
	for _, d := range docs {
		if ctx.Err() != nil {
			return failure("denied")
		}
		if d.ProjectID != ap.project.ID || d.ID == "" || d.DeletedAt != nil || !supported(d.Kind) {
			continue
		}
		if title := catalogSnippet(d.Title, needle); title != "" {
			snippets[d.ID] = title
		} else if body := catalogBody(ctx, d, needle); body != "" {
			snippets[d.ID] = body
		}
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	return encode(map[string]any{"ok": true, "snippets": snippets})
}

func catalogSnippet(text, needle string) string {
	text = catalogText(text)
	folded := strings.ToLower(text)
	at := strings.Index(folded, needle)
	if at < 0 {
		return ""
	}
	hit := utf8.RuneCountInString(folded[:at])
	start := max(0, hit-50)
	end := max(start+160, hit+utf8.RuneCountInString(needle))
	runes := []rune(text)
	return strings.Join(strings.Fields(string(runes[start:min(end, len(runes))])), " ")
}

func catalogBody(ctx context.Context, d model.Document, needle string) string {
	switch d.Kind {
	case model.DocumentBrowser:
		return ""
	case model.DocumentDesign:
		return catalogSnippet(design.ExtractSearchText(d.Body), needle)
	case model.DocumentCanvas:
		if len(d.Body) > 4<<20 {
			return ""
		}
		return catalogSnippet(canvas.ExtractSearchText(d.Body), needle)
	case model.DocumentPresentation:
		if len(d.Body) > 2<<20 {
			return ""
		}
		deck, err := presentations.Parse(d.Body)
		if err != nil {
			return ""
		}
		for _, slide := range deck.Slides {
			if ctx.Err() != nil {
				return ""
			}
			for _, e := range deck.Resolved(slide) {
				if e.Type == presentations.ElementText {
					for _, p := range presentations.Paragraphs(e.Text) {
						if match := catalogSnippet(p.Plain(), needle); match != "" {
							return match
						}
					}
				}
			}
		}
	case model.DocumentSpreadsheet:
		if len(d.Body) > 4<<20 {
			return ""
		}
		wb := spreadsheets.FromStored(d.Body)
		if wb.Validate() != nil {
			return ""
		}
		for _, sheet := range wb.Sheets {
			if name := catalogSnippet(sheet.Name, needle); name != "" {
				return name
			}
			for _, ref := range spreadsheets.SortedRefs(sheet.Cells) {
				value := sheet.Cells[ref]
				if ctx.Err() != nil {
					return ""
				}
				if !spreadsheets.IsFormula(value) {
					if match := catalogSnippet(value, needle); match != "" {
						return match
					}
				}
			}
		}
	default:
		if markdownKind(d.Kind) && strings.Contains(strings.ToLower(d.Body), needle) {
			layout, _ := docmodel.ParseLayout(d.Layout)
			doc := docmodel.Parse(catalogMarkdown(d.Body), layout, docmodel.Options{})
			return catalogSnippet(docmodel.RenderedText(doc), needle)
		}
	}
	return ""
}
