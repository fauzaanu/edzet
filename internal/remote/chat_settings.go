package remote

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type chatModel struct {
	Pinned      bool     `json:"pinned,omitempty"`
	Saved       bool     `json:"saved,omitempty"`
	SavedEffort string   `json:"savedEffort,omitempty"`
	Picks       []string `json:"picks,omitempty"`
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Efforts     []string `json:"efforts"`
	BaseID      string   `json:"baseId,omitempty"`
	Variant     string   `json:"variant,omitempty"`
	Dhivehi     bool     `json:"dhivehi,omitempty"`
	Rank        string   `json:"rank,omitempty"`
}

// Keep the suffix and language-fit rules aligned with parseVariantId and
// dhivehiFit in the desktop picker. Only provider-listed IDs are selectable.
var (
	chatVariant = regexp.MustCompile(`(?i)^(.+)[-_](low|medium|high|extra|xhigh|max)$`)
	chatGemini  = regexp.MustCompile(`\bgemini\b`)
	chatClaude  = regexp.MustCompile(`\bclaude\b`)
)

func (m *chatModel) describe(harness string) {
	if parts := chatVariant.FindStringSubmatch(m.ID); parts != nil {
		m.BaseID, m.Variant = parts[1], strings.ToLower(parts[2])
		if m.Variant == "xhigh" {
			m.Variant = "extra"
		}
	}
	text := strings.ToLower(cmp.Or(m.BaseID, m.ID) + " " + m.Label)
	gemini, claude := chatGemini.MatchString(text), harness == "claude" || chatClaude.MatchString(text)
	m.Dhivehi = gemini || claude
	if gemini && strings.Contains(text, "hydrogen") {
		m.Rank = "best"
	} else if claude && strings.Contains(text, "haiku") {
		m.Rank = "cheapest"
	}
}

func (a *access) chatHarness(id string) (ai.Harness, bool) {
	for _, h := range a.ai.ListHarnesses() {
		if (id == "" || id == h.ID) && h.Available && chat.ValidHarness(h.ID) {
			return h, true
		}
	}
	return ai.Harness{}, false
}

// Use the same discovery and effort ordering as the desktop picker. Keep
// explicit model variants as their actual provider IDs.
func (a *access) chatModels(ctx context.Context, h ai.Harness, only string) []chatModel {
	models := []chatModel{{Label: "Default", Efforts: []string{}}}
	seen := map[string]bool{}
	redact := ai.TextRedactor()
	list := []ai.Model(nil)
	if refresher, ok := a.ai.(interface {
		RefreshModels(context.Context, string) []ai.Model
	}); ok {
		list = refresher.RefreshModels(ctx, h.ID)
	} else {
		list = a.ai.ListModels(ctx, h.ID)
	}
	for _, m := range list {
		// Sends still revalidate against a fresh listing, but only need
		// metadata for the selected ID, not every label and variant.
		if only != "" && m.ID != only {
			continue
		}
		if m.ImageOnly || seen[m.ID] || redact(m.ID) != m.ID || !ai.ValidModelID(m.ID, h.Source == "plugin") {
			continue
		}
		seen[m.ID] = true
		choice := chatModel{ID: m.ID, Label: phoneText(redact(cmp.Or(m.Label, m.ID)), 512), Efforts: []string{}}
		choice.describe(h.ID)
		if choice.Variant != "" {
			models = append(models, choice)
			continue
		}
		for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
			if slices.Contains(m.Efforts, level) {
				choice.Efforts = append(choice.Efforts, level)
			}
		}
		models = append(models, choice)
	}
	return models
}

// Resolve only on the local thread copy. CreateThread or StartChat persists
// the selection after scope, consent and busy checks.
func (a *access) selectChatSettings(ctx context.Context, t *chat.Thread, q command) bool {
	h, ok := a.chatHarness(cmp.Or(q.Harness, t.Harness))
	if !ok {
		return false
	}
	if h.ID != t.Harness {
		t.Harness, t.Model, t.Effort = h.ID, "", ""
	}
	if q.Model != nil && *q.Model != t.Model {
		t.Model, t.Effort = *q.Model, ""
	}
	if q.Effort != nil {
		t.Effort = *q.Effort
	}
	if t.Model == "" {
		return t.Effort == ""
	}
	for _, m := range a.chatModels(ctx, h, t.Model) {
		if m.ID != t.Model {
			continue
		}
		if t.Effort == "" {
			if len(m.Efforts) > 0 {
				t.Effort = m.Efforts[0]
			}
			return true
		}
		return slices.Contains(m.Efforts, t.Effort)
	}
	return false
}
