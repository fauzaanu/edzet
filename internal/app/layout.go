package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"edzet/internal/docmodel"
	"edzet/internal/fonts"
	"edzet/internal/model"
	"edzet/internal/store"
)

// upgradeLabel names the revision saved before a dialect-1 document is
// upgraded to dialect 2 by a layout or block edit.
const upgradeLabel = "Before format upgrade"

const (
	defaultBlockLimit = 200
	maxBlockLimit     = 500
)

// DocumentBlocks is one page of a document's blocks for block editing.
type DocumentBlocks struct {
	DocumentID string `json:"documentId"`
	Version    int    `json:"version"`
	Dialect    int    `json:"dialect"`
	// Upgraded reports that the document is dialect 1 and the blocks and
	// refs are those of its dialect-2 upgrade, which the first layout or
	// block edit saves.
	Upgraded bool                    `json:"upgraded,omitempty"`
	Total    int                     `json:"total"`
	From     int                     `json:"from"`
	Blocks   []docmodel.BlockSummary `json:"blocks"`
	Warnings []docmodel.Warning      `json:"warnings,omitempty"`
	Changes  []docmodel.Change       `json:"changes,omitempty"`
	Profile  any                     `json:"profile"`
	Layout   map[string]any          `json:"layout,omitempty"`
	Styles   []string                `json:"styles,omitempty"`
}

// DocumentEdit is the result of a layout or block edit.
type DocumentEdit struct {
	Document model.Document     `json:"document"`
	Warnings []docmodel.Warning `json:"warnings,omitempty"`
	// RevisionID is the revision saved before a dialect upgrade.
	RevisionID string `json:"revisionId,omitempty"`
	// Changes lists what the dialect upgrade escaped in the body.
	Changes []docmodel.Change `json:"changes,omitempty"`
}

// DocumentReport is a document's formatting report at one version.
type DocumentReport struct {
	DocumentID string `json:"documentId"`
	Version    int    `json:"version"`
	docmodel.DocumentReport
}

// newDocumentLayout returns the layout and direction of a new document: the
// preset's layout (or dialect 2) with the given layout merged over it.
func newDocumentLayout(item model.Document, preset string) (map[string]any, model.DocumentDirection, error) {
	if !hasLayout(item.Kind) {
		if preset != "" || len(item.Layout) > 0 {
			return nil, "", invalid("presentations, spreadsheets, browser workspaces, and canvases have no document layout")
		}
		return nil, item.Direction, nil
	}
	base := json.RawMessage(`{"dialect":2}`)
	direction := item.Direction
	if preset != "" {
		layout, presetDirection, ok := docmodel.Preset(preset)
		if !ok {
			return nil, "", invalid("unknown layout preset %q", preset)
		}
		merged, err := docmodel.PatchLayout(base, layout)
		if err != nil {
			return nil, "", layoutFailure(err)
		}
		base = merged
		if presetDirection != "" && (direction == "" || direction == model.DirectionAuto) {
			direction = model.DocumentDirection(presetDirection)
		}
	}
	if len(item.Layout) > 0 {
		merged, err := docmodel.PatchLayout(base, model.LayoutJSON(item.Layout))
		if err != nil {
			return nil, "", layoutFailure(err)
		}
		base = merged
	}
	return layoutMap(base), direction, nil
}

// hasLayout reports whether documents of kind keep a docmodel layout.
func hasLayout(kind model.DocumentKind) bool {
	return kind != model.DocumentPresentation && kind != model.DocumentSpreadsheet && kind != model.DocumentBrowser && kind != model.DocumentCanvas && kind != model.DocumentDesign
}

func layoutFailure(err error) error {
	var problems docmodel.Problems
	if errors.As(err, &problems) {
		return &model.Error{Code: model.ErrValidation, Message: problems.Error()}
	}
	return &model.Error{Code: model.ErrValidation, Message: err.Error()}
}

// layoutMap decodes layout JSON for a document; anything but an object is
// no layout.
func layoutMap(raw json.RawMessage) map[string]any {
	layout, err := model.LayoutFromJSON(raw)
	if err != nil {
		return nil
	}
	return layout
}

// upgraded returns the body and layout of document as dialect 2. A document
// that already is dialect 2 is returned as it is.
func upgraded(document model.Document) (body string, layout json.RawMessage, changes []docmodel.Change, upgrade bool, err error) {
	stored := model.LayoutJSON(document.Layout)
	if docmodel.Dialect(stored) == 2 {
		return document.Body, stored, nil, false, nil
	}
	body, changes = docmodel.Upgrade(document.Body)
	layout, err = docmodel.PatchLayout(stored, json.RawMessage(`{"dialect":2}`))
	if err != nil {
		// A stored layout that fails validation is still upgraded: keep it
		// and set the dialect.
		value := map[string]any{}
		for key, item := range document.Layout {
			value[key] = item
		}
		value["dialect"] = 2
		if layout, err = json.Marshal(value); err != nil {
			return "", nil, nil, false, err
		}
	}
	return body, layout, changes, true, nil
}

// editable reads a document for a layout or block edit at version.
func editable(ctx context.Context, tx *store.Store, id string, version int) (model.Document, error) {
	current, err := tx.GetDocument(ctx, id)
	if err != nil {
		return model.Document{}, err
	}
	if current.Version != version {
		return model.Document{}, &model.Error{Code: model.ErrConflict, Message: "document changed; read it again"}
	}
	if !hasLayout(current.Kind) {
		return model.Document{}, invalid("presentations, spreadsheets, browser workspaces, and canvases have no document layout")
	}
	return current, nil
}

// save writes body and layout over current, saving a revision first when the
// edit upgrades a dialect-1 document.
func (w *Workspace) save(ctx context.Context, tx *store.Store, event *changeSet, current model.Document, body string, layout json.RawMessage, upgrade bool, result *DocumentEdit) (autoSnapshotPlan, error) {
	if upgrade {
		revision, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, model.RevisionMeta{
			Label:     upgradeLabel,
			Source:    actorSourceOrUser(ctx),
			Kind:      model.RevisionKindUpgrade,
			CreatedAt: w.nowTimestamp(),
		})
		if err != nil {
			return autoSnapshotPlan{}, err
		}
		result.RevisionID = revision.ID
		event.entity(revision.ID, 0)
	}
	next := current
	next.Body = body
	next.Layout = layoutMap(layout)
	if next.Layout == nil {
		next.Layout = map[string]any{} // removes the layout
	}
	plan, err := w.beforeDocumentMutation(ctx, tx, event, current, effectiveUpdatedDocument(current, next), upgrade)
	if err != nil {
		return plan, err
	}
	updated, err := tx.UpdateDocument(ctx, next, current.Version)
	if err != nil {
		return plan, err
	}
	if err := w.afterDocumentMutation(ctx, tx, event, updated, plan); err != nil {
		return plan, err
	}
	event.document(updated)
	result.Document = updated
	return plan, nil
}

// UpdateDocumentLayout applies a JSON merge patch (RFC 7386) to a document's
// layout. The patch is validated strictly. A dialect-1 document is saved as a
// revision and upgraded to dialect 2 first, unless the patch sets dialect 1.
func (w *Workspace) UpdateDocumentLayout(ctx context.Context, id string, version int, patch map[string]any) (DocumentEdit, error) {
	if patch == nil {
		return DocumentEdit{}, invalid("layout patch must be a JSON object")
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return DocumentEdit{}, invalid("layout patch must be JSON")
	}
	var result DocumentEdit
	var plan autoSnapshotPlan
	err = w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
		current, err := editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		body, layout, upgrade := current.Body, model.LayoutJSON(current.Layout), false
		if dialect, set := patch["dialect"]; !set || !isOne(dialect) {
			if body, layout, result.Changes, upgrade, err = upgraded(current); err != nil {
				return err
			}
		}
		merged, err := docmodel.PatchLayout(layout, raw)
		if err != nil {
			return layoutFailure(err)
		}
		plan, err = w.save(ctx, tx, event, current, body, merged, upgrade, &result)
		if err != nil {
			return err
		}
		result.Warnings = parseWarnings(result.Document)
		return nil
	})
	if err != nil {
		plan.rollback()
	}
	return result, err
}

// isOne reports whether a decoded JSON or Go number is 1.
func isOne(value any) bool {
	switch v := value.(type) {
	case float64:
		return v == 1
	case int:
		return v == 1
	case json.Number:
		return v.String() == "1"
	}
	return false
}

// EditDocumentBlocks applies block operations addressed by the refs of
// GetDocumentBlocks at version. A dialect-1 document is saved as a revision
// and upgraded to dialect 2 first; GetDocumentBlocks already reports the refs
// of the upgraded body.
func (w *Workspace) EditDocumentBlocks(ctx context.Context, id string, version int, ops []docmodel.EditOp) (DocumentEdit, error) {
	var result DocumentEdit
	var plan autoSnapshotPlan
	err := w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
		current, err := editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		body, layout, changes, upgrade, err := upgraded(current)
		if err != nil {
			return err
		}
		parsed, _ := docmodel.ParseLayoutJSON(layout)
		edited, warnings, err := docmodel.EditBlocks(body, parsed, ops)
		if err != nil {
			return layoutFailure(err)
		}
		result.Changes, result.Warnings = changes, warnings
		plan, err = w.save(ctx, tx, event, current, edited, layout, upgrade, &result)
		return err
	})
	if err != nil {
		plan.rollback()
	}
	return result, err
}

// GetDocumentBlocks lists limit blocks of a document from block index from,
// with their refs for EditDocumentBlocks.
func (w *Workspace) GetDocumentBlocks(ctx context.Context, id string, from, limit int) (DocumentBlocks, error) {
	if from < 0 {
		return DocumentBlocks{}, invalid("from must not be negative")
	}
	if limit <= 0 {
		limit = defaultBlockLimit
	}
	limit = min(limit, maxBlockLimit)
	document, err := w.store.GetDocument(ctx, id)
	if err != nil {
		return DocumentBlocks{}, err
	}
	if !hasLayout(document.Kind) {
		return DocumentBlocks{}, invalid("presentations, spreadsheets, browser workspaces, and canvases have no document blocks")
	}
	body, layout, changes, upgrade, err := upgraded(document)
	if err != nil {
		return DocumentBlocks{}, err
	}
	parsed, layoutWarnings := docmodel.ParseLayoutJSON(layout)
	doc := docmodel.Parse(body, parsed, docmodel.Options{Direction: string(document.Direction)})
	all := docmodel.Summaries(doc)
	start := min(from, len(all))
	end := min(start+limit, len(all))
	styles := make([]string, 0, len(parsed.Styles))
	for name := range parsed.Styles {
		styles = append(styles, name)
	}
	slices.Sort(styles)
	return DocumentBlocks{
		DocumentID: document.ID, Version: document.Version, Dialect: 2, Upgraded: upgrade,
		Total: len(all), From: start, Blocks: append([]docmodel.BlockSummary{}, all[start:end]...),
		Warnings: append(layoutWarnings, doc.Warnings...), Changes: changes, Profile: doc.Layout.Profile, Layout: layoutMap(layout), Styles: styles,
	}, nil
}

// GetDocumentReport reports a document's formatting problems, missing
// fonts, outline and style suggestions against the app's font settings and
// the installed fonts.
func (w *Workspace) GetDocumentReport(ctx context.Context, id string) (DocumentReport, error) {
	document, err := w.store.GetDocument(ctx, id)
	if err != nil {
		return DocumentReport{}, err
	}
	if !hasLayout(document.Kind) {
		return DocumentReport{}, invalid("presentations, spreadsheets, browser workspaces, and canvases have no document report")
	}
	layout, layoutWarnings := docmodel.ParseLayoutJSON(model.LayoutJSON(document.Layout))
	doc := docmodel.Parse(document.Body, layout, docmodel.Options{Direction: string(document.Direction)})
	doc.Warnings = append(layoutWarnings, doc.Warnings...)
	base := w.resolveBase(ctx)
	report := docmodel.Report(doc, base, base.Fonts)
	return DocumentReport{DocumentID: document.ID, Version: document.Version, DocumentReport: report}, nil
}

// resolveBase is the cascade below a document: the font and line height
// settings and the installed fonts. Fonts that cannot be listed leave
// Fonts nil, which skips the missing-font check.
func (w *Workspace) resolveBase(ctx context.Context) docmodel.ResolveBase {
	var base docmodel.ResolveBase
	if settings, err := w.GetSettings(ctx); err == nil {
		for _, setting := range settings {
			switch setting.Key {
			case model.SettingDhivehiFontFamily:
				_ = json.Unmarshal(setting.Value, &base.DhivehiFont)
			case model.SettingEnglishFontFamily:
				_ = json.Unmarshal(setting.Value, &base.EnglishFont)
			case model.SettingLineHeight:
				_ = json.Unmarshal(setting.Value, &base.LineHeight)
			}
		}
	}
	if installed, err := fonts.List(ctx, false); err == nil && len(installed) > 0 {
		base.Fonts = make(map[string]docmodel.FontCoverage, len(installed))
		for _, font := range installed {
			base.Fonts[font.Family] = docmodel.FontCoverage{Thaana: font.Thaana, Latin: font.Latin}
		}
	}
	return base
}

// parseWarnings parses a saved document and returns its warnings.
func parseWarnings(document model.Document) []docmodel.Warning {
	layout, warnings := docmodel.ParseLayoutJSON(model.LayoutJSON(document.Layout))
	doc := docmodel.Parse(document.Body, layout, docmodel.Options{Direction: string(document.Direction)})
	return append(warnings, doc.Warnings...)
}
