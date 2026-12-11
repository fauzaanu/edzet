package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/presentations"
	"edzet/internal/vault"
)

// deckKey is the frontmatter key holding a presentation's deck settings
// (theme, slide size, masters and transition defaults).
const deckKey = "deck"

// presentationBody rebuilds the stored body of a presentation file: the deck
// settings from its frontmatter joined with its Marp-style slides. A file
// without deck settings gets the defaults.
func presentationBody(file vault.File) (string, error) {
	settings := presentations.DefaultSettings(presentations.Size16x9)
	if _, err := file.Decode(deckKey, &settings); err != nil {
		return "", err
	}
	return presentations.JoinBody(settings, file.Body), nil
}

// setPresentation moves the deck settings of a stored body into the file's
// frontmatter so the vault file is plain Marp-style Markdown with YAML
// settings. Unknown frontmatter keys stay as they were.
func setPresentation(file *vault.File, body string) error {
	settings, slides, err := presentations.SplitBody(body)
	if err != nil {
		return invalid("%s", err.Error())
	}
	file.Body = slides
	return file.Set(deckKey, settings)
}

// GetPresentation reads a presentation document and its parsed deck.
func (w *Workspace) GetPresentation(ctx context.Context, id string) (model.Document, presentations.Deck, error) {
	document, err := w.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, presentations.Deck{}, err
	}
	if document.Kind != model.DocumentPresentation {
		return model.Document{}, presentations.Deck{}, invalid("document %s is not a presentation", id)
	}
	deck, err := presentations.Parse(document.Body)
	if err != nil {
		return model.Document{}, presentations.Deck{}, invalid("%s", err.Error())
	}
	return document, deck, nil
}

// CreatePresentation creates a presentation document holding the deck.
func (w *Workspace) CreatePresentation(ctx context.Context, projectID string, folderID *string, title string, deck presentations.Deck) (model.Document, error) {
	deck.Normalize()
	return w.CreateDocument(ctx, model.Document{ProjectID: projectID, FolderID: folderID, Kind: model.DocumentPresentation,
		Title: title, Body: presentations.Serialize(deck)})
}

// EditPresentation applies edit to the deck of a presentation saved at the
// expected version. A stale version fails with a conflict, so an AI or MCP
// edit never overwrites changes it has not read.
func (w *Workspace) EditPresentation(ctx context.Context, id string, version int, edit func(*presentations.Deck) error) (model.Document, presentations.Deck, error) {
	doc, deck, _, err := w.EditPresentationWithUpgrade(ctx, id, version, false, edit)
	return doc, deck, err
}

// presentationUpgradeLabel names the revision saved before a v1 presentation
// is upgraded to Design System v2 by a deliberate design action.
const presentationUpgradeLabel = "Before design upgrade"

// EditPresentationWithUpgrade applies edit to a presentation at the expected
// version. When upgradeToV2 is true and the existing deck is v1 (Design < 2),
// it saves a revision snapshot first and sets Design = 2.
func (w *Workspace) EditPresentationWithUpgrade(ctx context.Context, id string, version int, upgradeToV2 bool, edit func(*presentations.Deck) error) (model.Document, presentations.Deck, string, error) {
	document, deck, err := w.GetPresentation(ctx, id)
	if err != nil {
		return model.Document{}, presentations.Deck{}, "", err
	}
	if version != document.Version {
		return model.Document{}, presentations.Deck{}, "", &model.Error{Code: model.ErrConflict,
			Message: fmt.Sprintf("presentation changed: expected version %d, found %d; read it again before editing", version, document.Version)}
	}
	wasV1 := deck.Settings.Design < 2
	if err := edit(&deck); err != nil {
		var domain *model.Error
		if errors.As(err, &domain) {
			return model.Document{}, presentations.Deck{}, "", err
		}
		return model.Document{}, presentations.Deck{}, "", invalid("%s", err.Error())
	}
	var revisionID string
	if wasV1 && (upgradeToV2 || deck.Settings.Design >= 2) {
		rev, snapErr := w.CreateSnapshot(ctx, model.SnapshotRequest{
			VersionedID: model.VersionedID{ID: document.ID, Version: document.Version},
			Label:       presentationUpgradeLabel,
			Source:      model.RevisionUser,
		})
		if snapErr != nil {
			return model.Document{}, presentations.Deck{}, "", snapErr
		}
		revisionID = rev.ID
		deck.Settings.Design = 2
	}
	if deck.Settings.Design >= 2 {
		presentations.SyncThemeV1(&deck.Settings.Theme)
	}
	deck.Normalize()
	document.Body = presentations.Serialize(deck)
	document, err = w.UpdateDocument(ctx, document, version)
	return document, deck, revisionID, err
}

// ValidateSlideSlots validates slots against the target layout (built-in,
// pack-provided, or deck-custom). Legacy master layouts with no slot schema
// pass without error.
func (w *Workspace) ValidateSlideSlots(ctx context.Context, pm *plugins.Manager, deck presentations.Deck, layoutID string, slots map[string]any) error {
	if len(slots) == 0 {
		return nil
	}
	allLayouts := w.MergedLayouts(ctx, pm, deck)
	def, ok := allLayouts[layoutID]
	if !ok {
		return nil
	}
	if errs := presentations.ValidateSlots(def, slots); len(errs) > 0 {
		return invalid("%s", strings.Join(errs, "; "))
	}
	return nil
}

// DesignSummaryFor computes the compact DesignSummary for slideIndex in deck.
func (w *Workspace) DesignSummaryFor(ctx context.Context, pm *plugins.Manager, deck presentations.Deck, slideIndex int) presentations.DesignSummary {
	extra := w.MergedLayouts(ctx, pm, deck)
	return presentations.SummarizeSlideDesign(deck, slideIndex, extra)
}

// CheckPresentation runs deterministic design checks on a saved presentation.
func (w *Workspace) CheckPresentation(ctx context.Context, pm *plugins.Manager, id string) (presentations.CheckReport, error) {
	_, deck, err := w.GetPresentation(ctx, id)
	if err != nil {
		return presentations.CheckReport{}, err
	}
	extra := w.MergedLayouts(ctx, pm, deck)
	return presentations.CheckDeck(deck, extra), nil
}

// SetPresentationSections updates a deck's ordered sections and optional
// per-slide section assignments (slideId -> sectionId), upgrading v1 decks
// after a revision snapshot.
func (w *Workspace) SetPresentationSections(ctx context.Context, pm *plugins.Manager, id string, version int, sections []presentations.Section, slideSections map[string]string) (model.Document, presentations.Deck, presentations.DesignSummary, error) {
	doc, deck, _, err := w.EditPresentationWithUpgrade(ctx, id, version, true, func(d *presentations.Deck) error {
		d.Settings.Sections = sections
		if len(slideSections) > 0 {
			for i := range d.Slides {
				if secID, ok := slideSections[d.Slides[i].ID]; ok {
					d.Slides[i].Section = secID
				}
			}
		}
		return nil
	})
	if err != nil {
		return model.Document{}, presentations.Deck{}, presentations.DesignSummary{}, err
	}
	summary := w.DesignSummaryFor(ctx, pm, deck, 0)
	return doc, deck, summary, nil
}

// MergeThemePatch applies an RFC 7386 JSON merge patch over base Theme and
// keeps v1 color/font fields in sync.
func MergeThemePatch(base presentations.Theme, patch json.RawMessage) (presentations.Theme, error) {
	if len(patch) == 0 {
		return base, nil
	}
	baseBytes, err := json.Marshal(base)
	if err != nil {
		return presentations.Theme{}, invalid("could not encode base theme")
	}
	var baseMap map[string]any
	if err := json.Unmarshal(baseBytes, &baseMap); err != nil {
		return presentations.Theme{}, invalid("could not decode base theme")
	}
	var patchMap map[string]any
	if err := json.Unmarshal(patch, &patchMap); err != nil {
		return presentations.Theme{}, invalid("theme patch must be a JSON object")
	}
	mergedMap := mergeJSONObjects(baseMap, patchMap)
	mergedBytes, err := json.Marshal(mergedMap)
	if err != nil {
		return presentations.Theme{}, invalid("could not encode merged theme")
	}
	var out presentations.Theme
	if err := json.Unmarshal(mergedBytes, &out); err != nil {
		return presentations.Theme{}, invalid("merged theme is invalid: %s", err.Error())
	}
	// If the patch explicitly updated v1 color fields without overriding roles,
	// keep roles in sync so SyncThemeV1 does not revert the patched colors.
	if out.Roles != nil {
		if _, hasRoles := patchMap["roles"]; !hasRoles {
			if v, ok := patchMap["background"].(string); ok && v != "" {
				out.Roles.Surface = v
			}
			if v, ok := patchMap["text"].(string); ok && v != "" {
				out.Roles.OnSurface = v
			}
			if v, ok := patchMap["accent"].(string); ok && v != "" {
				out.Roles.Primary = v
			}
			if v, ok := patchMap["accent2"].(string); ok && v != "" {
				out.Roles.Secondary = v
			}
		}
	}
	presentations.SyncThemeV1(&out)
	return out, nil
}

func mergeJSONObjects(target, patch map[string]any) map[string]any {
	if target == nil {
		target = map[string]any{}
	}
	out := make(map[string]any, len(target))
	for k, v := range target {
		out[k] = v
	}
	for k, v := range patch {
		if v == nil {
			delete(out, k)
			continue
		}
		patchObj, isPatchObj := v.(map[string]any)
		if isPatchObj {
			if existingObj, isExistingObj := out[k].(map[string]any); isExistingObj {
				out[k] = mergeJSONObjects(existingObj, patchObj)
				continue
			}
		}
		out[k] = v
	}
	return out
}
