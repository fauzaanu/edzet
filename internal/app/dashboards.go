package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

type DashboardListRequest struct {
	ChartTarget
}

type DashboardList struct {
	ID         string                       `json:"id"`
	Sheet      string                       `json:"sheet"`
	Version    int                          `json:"version"`
	Dashboards []spreadsheets.DashboardSpec `json:"dashboards"`
	Stories    []spreadsheets.StorySpec     `json:"stories"`
}

type DashboardEvalRequest struct {
	ChartTarget
	Version     int                         `json:"version,omitempty" jsonschema:"Optional expected spreadsheet version"`
	DashboardID string                      `json:"dashboardId" jsonschema:"Saved dashboard ID on the target sheet"`
	Selection   spreadsheets.SelectionState `json:"selection,omitempty" jsonschema:"Typed session selection overrides (slicers, timelines, ranges, measures, brushes, sort) or reset=true"`
}

type DashboardEvalResponse struct {
	ID         string                            `json:"id"`
	Sheet      string                            `json:"sheet"`
	Version    int                               `json:"version"`
	Evaluation *spreadsheets.DashboardEvaluation `json:"evaluation"`
}

type DashboardChange struct {
	Op          string                           `json:"op" jsonschema:"create, replace, patch or delete"`
	DashboardID string                           `json:"dashboardId" jsonschema:"Target dashboard ID"`
	Spec        *spreadsheets.DashboardSpec      `json:"spec,omitempty" jsonschema:"Full dashboard specification for create or replace"`
	Title       *string                          `json:"title,omitempty"`
	Description *string                          `json:"description,omitempty"`
	Panels      *[]spreadsheets.DashboardPanel   `json:"panels,omitempty"`
	Controls    *[]spreadsheets.DashboardControl `json:"controls,omitempty"`
	Links       *[]spreadsheets.CrossFilterLink  `json:"links,omitempty"`
	Defaults    *spreadsheets.SelectionState     `json:"defaults,omitempty"`
}

type StoryChange struct {
	Op          string                    `json:"op" jsonschema:"create, replace, patch or delete"`
	StoryID     string                    `json:"storyId" jsonschema:"Target story ID"`
	Spec        *spreadsheets.StorySpec   `json:"spec,omitempty" jsonschema:"Full story specification for create or replace"`
	Title       *string                   `json:"title,omitempty"`
	Description *string                   `json:"description,omitempty"`
	Steps       *[]spreadsheets.StoryStep `json:"steps,omitempty"`
}

type DashboardPreviewRequest struct {
	ChartTarget
	Version    int               `json:"version" jsonschema:"Expected spreadsheet document version"`
	Dashboards []DashboardChange `json:"dashboards,omitempty" jsonschema:"Dashboard changes in order (create, replace, patch, delete)"`
	Stories    []StoryChange     `json:"stories,omitempty" jsonschema:"Story changes in order (create, replace, patch, delete)"`
}

type DashboardApplyRequest struct {
	DashboardPreviewRequest
	PreviewHash    string `json:"previewHash" jsonschema:"From preview_dashboard for these exact changes"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"Unique request key. Reuse only for an identical retry"`
}

type DashboardDelta struct {
	Op          string                      `json:"op"`
	DashboardID string                      `json:"dashboardId"`
	Before      *spreadsheets.DashboardSpec `json:"before,omitempty"`
	After       *spreadsheets.DashboardSpec `json:"after,omitempty"`
}

type StoryDelta struct {
	Op      string                  `json:"op"`
	StoryID string                  `json:"storyId"`
	Before  *spreadsheets.StorySpec `json:"before,omitempty"`
	After   *spreadsheets.StorySpec `json:"after,omitempty"`
}

type DashboardPlan struct {
	ID          string           `json:"id"`
	Sheet       string           `json:"sheet"`
	Version     int              `json:"version"`
	Dashboards  []DashboardDelta `json:"dashboards,omitempty"`
	Stories     []StoryDelta     `json:"stories,omitempty"`
	PreviewHash string           `json:"previewHash"`
}

type DashboardEditSummary struct {
	Op          string   `json:"op"`
	DashboardID string   `json:"dashboardId,omitempty"`
	StoryID     string   `json:"storyId,omitempty"`
	Fields      []string `json:"fields,omitempty"`
}

type DashboardApplied struct {
	ID         string                 `json:"id"`
	Version    int                    `json:"version"`
	Sheet      string                 `json:"sheet"`
	RevisionID string                 `json:"revisionId"`
	ChangedIDs []string               `json:"changedIds"`
	Changes    []DashboardEditSummary `json:"changes"`
	Warnings   []string               `json:"warnings,omitempty"`
}

type StoryExportRequest struct {
	ChartTarget
	StoryID string `json:"storyId" jsonschema:"Saved story ID on the target sheet"`
	Format  string `json:"format,omitempty" jsonschema:"svg (default) or html (self-contained offline static bundle)"`
}

type StoryExportResult struct {
	Export    model.ExportResult           `json:"export"`
	DataAudit spreadsheets.ExportDataAudit `json:"dataAudit"`
}

type dashboardReceipt struct {
	Key     string
	Request string
	Result  DashboardApplied
}

func dashboardIndex(sheet *spreadsheets.Sheet, id string) int {
	return slices.IndexFunc(sheet.Dashboards, func(d spreadsheets.DashboardSpec) bool { return d.ID == id })
}

func storyIndex(sheet *spreadsheets.Sheet, id string) int {
	return slices.IndexFunc(sheet.Stories, func(s spreadsheets.StorySpec) bool { return s.ID == id })
}

func (w *Workspace) ListDashboards(ctx context.Context, req DashboardListRequest) (DashboardList, error) {
	doc, _, sheet, err := w.chartSource(ctx, req.ChartTarget)
	if err != nil {
		return DashboardList{}, err
	}
	out := DashboardList{
		ID:         doc.ID,
		Sheet:      sheet.Name,
		Version:    doc.Version,
		Dashboards: slices.Clone(sheet.Dashboards),
		Stories:    slices.Clone(sheet.Stories),
	}
	if out.Dashboards == nil {
		out.Dashboards = []spreadsheets.DashboardSpec{}
	}
	if out.Stories == nil {
		out.Stories = []spreadsheets.StorySpec{}
	}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxChartResponse {
		return DashboardList{}, invalid("dashboard metadata is too large to list")
	}
	return out, nil
}

func (w *Workspace) EvaluateDashboard(ctx context.Context, req DashboardEvalRequest) (DashboardEvalResponse, error) {
	doc, wb, sheet, err := w.chartSource(ctx, req.ChartTarget)
	if err != nil {
		return DashboardEvalResponse{}, err
	}
	if req.Version != 0 && req.Version != doc.Version {
		return DashboardEvalResponse{}, chartConflict()
	}
	idx := dashboardIndex(sheet, req.DashboardID)
	if idx < 0 {
		return DashboardEvalResponse{}, invalid("dashboardId %q was not found in this sheet", req.DashboardID)
	}
	evalRes, err := spreadsheets.EvaluateDashboard(w.withMapAssetLoader(ctx, doc.ProjectID), wb, sheet, sheet.Dashboards[idx], req.Selection)
	if err != nil {
		if ctx.Err() != nil {
			return DashboardEvalResponse{}, ctx.Err()
		}
		return DashboardEvalResponse{}, invalid("%s", err)
	}
	out := DashboardEvalResponse{
		ID:         doc.ID,
		Sheet:      sheet.Name,
		Version:    doc.Version,
		Evaluation: evalRes,
	}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxChartResponse {
		return DashboardEvalResponse{}, invalid("dashboard evaluation exceeds response page limit")
	}
	return out, nil
}

func planDashboardChanges(ctx context.Context, doc model.Document, wb *spreadsheets.Workbook, sheet *spreadsheets.Sheet, in DashboardPreviewRequest) (DashboardPlan, error) {
	if in.Version != doc.Version {
		return DashboardPlan{}, chartConflict()
	}
	if n := len(in.Dashboards) + len(in.Stories); n < 1 || n > 16 {
		return DashboardPlan{}, invalid("provide 1 to 16 dashboard or story changes")
	}
	if err := wb.CheckDashboardVersions(); err != nil {
		return DashboardPlan{}, invalid("%s", err)
	}

	initialDashboards := make([]spreadsheets.DashboardSpec, len(sheet.Dashboards))
	for i, d := range sheet.Dashboards {
		initialDashboards[i] = d.Clone()
	}
	initialStories := make([]spreadsheets.StorySpec, len(sheet.Stories))
	for i, s := range sheet.Stories {
		initialStories[i] = s.Clone()
	}

	out := DashboardPlan{
		ID:      doc.ID,
		Sheet:   sheet.Name,
		Version: doc.Version,
	}

	for i, ch := range in.Dashboards {
		if err := ctx.Err(); err != nil {
			return DashboardPlan{}, err
		}
		delta, err := ch.apply(sheet)
		if err != nil {
			return DashboardPlan{}, invalid("dashboards[%d]: %s", i, err)
		}
		out.Dashboards = append(out.Dashboards, delta)
	}

	for i, ch := range in.Stories {
		if err := ctx.Err(); err != nil {
			return DashboardPlan{}, err
		}
		delta, err := ch.apply(sheet)
		if err != nil {
			return DashboardPlan{}, invalid("stories[%d]: %s", i, err)
		}
		out.Stories = append(out.Stories, delta)
	}

	if err := wb.Validate(); err != nil {
		return DashboardPlan{}, invalid("%s", err)
	}

	// Verify that every created/updated dashboard evaluates cleanly with its defaults.
	for i, d := range out.Dashboards {
		if d.After == nil {
			continue
		}
		if _, err := spreadsheets.EvaluateDashboard(ctx, wb, sheet, *d.After, spreadsheets.SelectionState{}); err != nil {
			return DashboardPlan{}, invalid("dashboards[%d]: %s", i, err)
		}
	}
	for i, st := range out.Stories {
		if st.After == nil {
			continue
		}
		if _, err := spreadsheets.EvaluateStory(ctx, wb, sheet, *st.After); err != nil {
			return DashboardPlan{}, invalid("stories[%d]: %s", i, err)
		}
	}

	if reflect.DeepEqual(initialDashboards, sheet.Dashboards) && reflect.DeepEqual(initialStories, sheet.Stories) {
		return DashboardPlan{}, invalid("the batch makes no dashboard or story changes")
	}

	rawOut, err := json.Marshal(out)
	if err != nil || len(rawOut) > maxChartResponse {
		return DashboardPlan{}, invalid("dashboard preview is too large, reduce the batch size")
	}

	hashInput, err := json.Marshal(struct {
		Plan       DashboardPlan
		Dashboards []DashboardChange `json:"dashboards,omitempty"`
		Stories    []StoryChange     `json:"stories,omitempty"`
	}{out, in.Dashboards, in.Stories})
	if err != nil {
		return DashboardPlan{}, err
	}
	out.PreviewHash = fmt.Sprintf("%x", sha256.Sum256(hashInput))
	return out, nil
}

func (ch DashboardChange) apply(sheet *spreadsheets.Sheet) (DashboardDelta, error) {
	delta := DashboardDelta{Op: ch.Op, DashboardID: ch.DashboardID}
	idx := dashboardIndex(sheet, ch.DashboardID)
	switch ch.Op {
	case "create":
		if idx >= 0 {
			return delta, fmt.Errorf("dashboardId %q already exists", ch.DashboardID)
		}
		if ch.Spec == nil {
			return delta, fmt.Errorf("create requires spec")
		}
		spec := ch.Spec.Clone()
		if spec.Schema == 0 {
			spec.Schema = spreadsheets.DashboardSchema
		}
		if ch.DashboardID != "" {
			spec.ID = ch.DashboardID
		}
		delta.DashboardID = spec.ID
		if err := spreadsheets.ValidateDashboard(spec, sheet); err != nil {
			return delta, err
		}
		sheet.Dashboards = append(sheet.Dashboards, spec)
		after := spec.Clone()
		delta.After = &after
		return delta, nil
	case "replace":
		if idx < 0 {
			return delta, fmt.Errorf("dashboardId %q was not found", ch.DashboardID)
		}
		if ch.Spec == nil {
			return delta, fmt.Errorf("replace requires spec")
		}
		before := sheet.Dashboards[idx].Clone()
		delta.Before = &before
		spec := ch.Spec.Clone()
		if spec.Schema == 0 {
			spec.Schema = spreadsheets.DashboardSchema
		}
		spec.ID = ch.DashboardID
		if err := spreadsheets.ValidateDashboard(spec, sheet); err != nil {
			return delta, err
		}
		sheet.Dashboards[idx] = spec
		after := spec.Clone()
		delta.After = &after
		return delta, nil
	case "patch":
		if idx < 0 {
			return delta, fmt.Errorf("dashboardId %q was not found", ch.DashboardID)
		}
		if ch.Spec != nil {
			return delta, fmt.Errorf("patch uses typed fields instead of spec")
		}
		before := sheet.Dashboards[idx].Clone()
		delta.Before = &before
		spec := before.Clone()
		if ch.Title != nil {
			spec.Title = *ch.Title
		}
		if ch.Description != nil {
			spec.Description = *ch.Description
		}
		if ch.Panels != nil {
			spec.Panels = slices.Clone(*ch.Panels)
		}
		if ch.Controls != nil {
			spec.Controls = slices.Clone(*ch.Controls)
		}
		if ch.Links != nil {
			spec.Links = slices.Clone(*ch.Links)
		}
		if ch.Defaults != nil {
			spec.Defaults = ch.Defaults.Clone()
		}
		if err := spreadsheets.ValidateDashboard(spec, sheet); err != nil {
			return delta, err
		}
		sheet.Dashboards[idx] = spec
		after := spec.Clone()
		delta.After = &after
		return delta, nil
	case "delete":
		if idx < 0 {
			return delta, fmt.Errorf("dashboardId %q was not found", ch.DashboardID)
		}
		if ch.Spec != nil || ch.Title != nil || ch.Description != nil || ch.Panels != nil || ch.Controls != nil || ch.Links != nil || ch.Defaults != nil {
			return delta, fmt.Errorf("delete accepts only op and dashboardId")
		}
		before := sheet.Dashboards[idx].Clone()
		delta.Before = &before
		sheet.Dashboards = slices.Delete(sheet.Dashboards, idx, idx+1)
		return delta, nil
	default:
		return delta, fmt.Errorf("unsupported op %q (use create, replace, patch or delete)", ch.Op)
	}
}

func (ch StoryChange) apply(sheet *spreadsheets.Sheet) (StoryDelta, error) {
	delta := StoryDelta{Op: ch.Op, StoryID: ch.StoryID}
	idx := storyIndex(sheet, ch.StoryID)
	switch ch.Op {
	case "create":
		if idx >= 0 {
			return delta, fmt.Errorf("storyId %q already exists", ch.StoryID)
		}
		if ch.Spec == nil {
			return delta, fmt.Errorf("create requires spec")
		}
		spec := ch.Spec.Clone()
		if spec.Schema == 0 {
			spec.Schema = spreadsheets.StorySchema
		}
		if ch.StoryID != "" {
			spec.ID = ch.StoryID
		}
		delta.StoryID = spec.ID
		if err := spreadsheets.ValidateStory(spec, sheet); err != nil {
			return delta, err
		}
		sheet.Stories = append(sheet.Stories, spec)
		after := spec.Clone()
		delta.After = &after
		return delta, nil
	case "replace":
		if idx < 0 {
			return delta, fmt.Errorf("storyId %q was not found", ch.StoryID)
		}
		if ch.Spec == nil {
			return delta, fmt.Errorf("replace requires spec")
		}
		before := sheet.Stories[idx].Clone()
		delta.Before = &before
		spec := ch.Spec.Clone()
		if spec.Schema == 0 {
			spec.Schema = spreadsheets.StorySchema
		}
		spec.ID = ch.StoryID
		if err := spreadsheets.ValidateStory(spec, sheet); err != nil {
			return delta, err
		}
		sheet.Stories[idx] = spec
		after := spec.Clone()
		delta.After = &after
		return delta, nil
	case "patch":
		if idx < 0 {
			return delta, fmt.Errorf("storyId %q was not found", ch.StoryID)
		}
		if ch.Spec != nil {
			return delta, fmt.Errorf("patch uses typed fields instead of spec")
		}
		before := sheet.Stories[idx].Clone()
		delta.Before = &before
		spec := before.Clone()
		if ch.Title != nil {
			spec.Title = *ch.Title
		}
		if ch.Description != nil {
			spec.Description = *ch.Description
		}
		if ch.Steps != nil {
			spec.Steps = slices.Clone(*ch.Steps)
		}
		if err := spreadsheets.ValidateStory(spec, sheet); err != nil {
			return delta, err
		}
		sheet.Stories[idx] = spec
		after := spec.Clone()
		delta.After = &after
		return delta, nil
	case "delete":
		if idx < 0 {
			return delta, fmt.Errorf("storyId %q was not found", ch.StoryID)
		}
		if ch.Spec != nil || ch.Title != nil || ch.Description != nil || ch.Steps != nil {
			return delta, fmt.Errorf("delete accepts only op and storyId")
		}
		before := sheet.Stories[idx].Clone()
		delta.Before = &before
		sheet.Stories = slices.Delete(sheet.Stories, idx, idx+1)
		return delta, nil
	default:
		return delta, fmt.Errorf("unsupported op %q (use create, replace, patch or delete)", ch.Op)
	}
}

func dashboardResult(plan DashboardPlan) DashboardApplied {
	out := DashboardApplied{ID: plan.ID, Sheet: plan.Sheet}
	for _, d := range plan.Dashboards {
		if !slices.Contains(out.ChangedIDs, d.DashboardID) {
			out.ChangedIDs = append(out.ChangedIDs, d.DashboardID)
		}
		item := DashboardEditSummary{Op: d.Op, DashboardID: d.DashboardID}
		if d.After != nil {
			a, b := d.After, d.Before
			if b == nil || a.Title != b.Title {
				item.Fields = append(item.Fields, "title")
			}
			if b == nil || a.Description != b.Description {
				item.Fields = append(item.Fields, "description")
			}
			if b == nil || !reflect.DeepEqual(a.Panels, b.Panels) {
				item.Fields = append(item.Fields, "panels")
			}
			if b == nil && len(a.Controls) > 0 || b != nil && !reflect.DeepEqual(a.Controls, b.Controls) {
				item.Fields = append(item.Fields, "controls")
			}
			if b == nil && len(a.Links) > 0 || b != nil && !reflect.DeepEqual(a.Links, b.Links) {
				item.Fields = append(item.Fields, "links")
			}
			if b == nil || !reflect.DeepEqual(a.Defaults, b.Defaults) {
				item.Fields = append(item.Fields, "defaults")
			}
		}
		out.Changes = append(out.Changes, item)
	}
	for _, s := range plan.Stories {
		if !slices.Contains(out.ChangedIDs, s.StoryID) {
			out.ChangedIDs = append(out.ChangedIDs, s.StoryID)
		}
		item := DashboardEditSummary{Op: s.Op, StoryID: s.StoryID}
		if s.After != nil {
			a, b := s.After, s.Before
			if b == nil || a.Title != b.Title {
				item.Fields = append(item.Fields, "title")
			}
			if b == nil || a.Description != b.Description {
				item.Fields = append(item.Fields, "description")
			}
			if b == nil || !reflect.DeepEqual(a.Steps, b.Steps) {
				item.Fields = append(item.Fields, "steps")
			}
		}
		out.Changes = append(out.Changes, item)
	}
	return out
}

func (w *Workspace) PreviewDashboard(ctx context.Context, req DashboardPreviewRequest) (DashboardPlan, error) {
	doc, wb, sheet, err := w.chartSource(ctx, req.ChartTarget)
	if err != nil {
		return DashboardPlan{}, err
	}
	return planDashboardChanges(w.withMapAssetLoader(ctx, doc.ProjectID), doc, wb, sheet, req)
}

var errReplayedDashboard = errors.New("dashboard change already applied")

func (w *Workspace) ApplyDashboardChanges(ctx context.Context, in DashboardApplyRequest) (DashboardApplied, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" || len(in.IdempotencyKey) > 256 || len(in.PreviewHash) != 64 {
		return DashboardApplied{}, invalid("provide a previewHash and an idempotencyKey of 1 to 256 bytes")
	}
	doc, wb, sheet, err := w.chartSource(ctx, in.ChartTarget)
	if err != nil {
		return DashboardApplied{}, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return DashboardApplied{}, err
	}
	receipt := dashboardReceipt{
		Key:     fmt.Sprintf("%x", sha256.Sum256([]byte(doc.ID+"\x00"+in.IdempotencyKey))),
		Request: fmt.Sprintf("%x", sha256.Sum256(raw)),
	}
	var body string
	if in.Version == doc.Version {
		plan, err := planDashboardChanges(w.withMapAssetLoader(ctx, doc.ProjectID), doc, wb, sheet, in.DashboardPreviewRequest)
		if err != nil {
			return DashboardApplied{}, err
		}
		if plan.PreviewHash != in.PreviewHash {
			return DashboardApplied{}, chartConflict()
		}
		receipt.Result = dashboardResult(plan)
		body, err = storedWorkbook(wb)
		if err != nil {
			return DashboardApplied{}, err
		}
	}

	var rollback func()
	err = w.mutate(ctx, "update_document", func(tx *store.Store, event *changeSet) error {
		current, err := tx.GetDocument(ctx, in.ID)
		if err != nil {
			return err
		}
		if current.ProjectID != doc.ProjectID || current.Kind != model.DocumentSpreadsheet {
			return chartConflict()
		}
		if w.activeProject != current.ProjectID {
			roots, err := tx.VaultRoots(ctx)
			if err != nil {
				return err
			}
			cards, err := readVaultSetting[[]string](ctx, tx, openVaultsKey)
			if err != nil {
				return err
			}
			if (len(roots) > 0 || len(cards) > 0) && !slices.Contains(cards, roots[current.ProjectID]) {
				return invalid("project is no longer open in the sidebar")
			}
		}
		receipts, err := readVaultSetting[[]dashboardReceipt](ctx, tx, "dashboardReceipts")
		if err != nil {
			return err
		}
		for _, prior := range receipts {
			if prior.Key != receipt.Key {
				continue
			}
			if prior.Request != receipt.Request {
				return &model.Error{Code: model.ErrConflict, Message: "idempotencyKey was already used for another dashboard request"}
			}
			receipt.Result = prior.Result
			return errReplayedDashboard
		}
		if in.Version != doc.Version || current.Version != doc.Version || current.Body != doc.Body {
			return chartConflict()
		}
		actor := mutationActor(ctx)
		if actor.Source == model.RevisionAI && actor.RunID != "" {
			rollback, err = w.ensureRunBeforeCheckpoint(ctx, tx, event, current, actor)
			if err != nil {
				return err
			}
			h := w.ensureHistory()
			h.mu.Lock()
			if cp := h.runCheckpoints[actor.RunID][current.ID]; cp != nil {
				receipt.Result.RevisionID = cp.beforeRevID
			}
			h.mu.Unlock()
			if receipt.Result.RevisionID == "" {
				return chartConflict()
			}
		} else {
			label := "Before dashboard changes"
			if len(in.Stories) > 0 {
				label = "Before story changes"
				if len(in.Dashboards) > 0 {
					label = "Before dashboard and story changes"
				}
			}
			meta := model.RevisionMeta{Label: label, Source: actor.Source, Kind: model.RevisionKindAutoHuman, CreatedAt: w.nowTimestamp()}
			if actor.Source == model.RevisionMCP {
				meta.Kind = model.RevisionKindMCPBefore
				meta.Tools = []string{"edzet_apply_dashboard_changes"}
			}
			rev, err := tx.CreateSnapshotWithMeta(ctx, current.ID, current.Version, meta)
			if err != nil {
				return err
			}
			receipt.Result.RevisionID = rev.ID
			event.entity(rev.ID, 0)
		}
		current.Body = body
		updated, err := tx.UpdateDocument(ctx, current, current.Version)
		if err != nil {
			return err
		}
		event.document(updated)
		receipt.Result.Version = updated.Version

		receipts = append(receipts, receipt)
		receipts = receipts[max(0, len(receipts)-32):]
		data, err := json.Marshal(receipts)
		for err == nil && len(data) > 1<<20 && len(receipts) > 1 {
			receipts = receipts[1:]
			data, err = json.Marshal(receipts)
		}
		if err != nil {
			return err
		}
		return tx.SaveDashboardReceipts(ctx, data)
	})
	if errors.Is(err, errReplayedDashboard) {
		return receipt.Result, nil
	}
	if err != nil {
		if rollback != nil {
			rollback()
		}
		return DashboardApplied{}, err
	}
	return receipt.Result, nil
}

func (w *Workspace) RenderStoryFile(ctx context.Context, req StoryExportRequest) (SpreadsheetFile, spreadsheets.ExportDataAudit, error) {
	format := req.Format
	if format == "" {
		format = "svg"
	}
	if format != "svg" && format != "html" {
		return SpreadsheetFile{}, spreadsheets.ExportDataAudit{}, invalid("story export format must be svg or html")
	}
	doc, wb, sheet, err := w.chartSource(ctx, req.ChartTarget)
	if err != nil {
		return SpreadsheetFile{}, spreadsheets.ExportDataAudit{}, err
	}
	idx := storyIndex(sheet, req.StoryID)
	if idx < 0 {
		return SpreadsheetFile{}, spreadsheets.ExportDataAudit{}, invalid("storyId %q was not found in this sheet", req.StoryID)
	}
	bundle, err := spreadsheets.RenderStorySequence(w.withMapAssetLoader(ctx, doc.ProjectID), wb, sheet, sheet.Stories[idx])
	if err != nil {
		return SpreadsheetFile{}, spreadsheets.ExportDataAudit{}, invalid("%s", err)
	}
	if format == "html" {
		return SpreadsheetFile{
			Filename:  suggestedName(doc.Title) + " - story.html",
			MediaType: "text/html; charset=utf-8",
			Data:      []byte(bundle.HTML),
		}, bundle.DataAudit, nil
	}
	return SpreadsheetFile{
		Filename:  suggestedName(doc.Title) + " - story.svg",
		MediaType: "image/svg+xml",
		Data:      []byte(bundle.SVG),
	}, bundle.DataAudit, nil
}

func (s *Exports) ExportStory(ctx context.Context, req StoryExportRequest, destination string) (StoryExportResult, error) {
	file, audit, err := s.workspace.RenderStoryFile(ctx, req)
	if err != nil {
		return StoryExportResult{}, err
	}
	res, err := s.exportSpreadsheetFile(file, destination)
	if err != nil {
		return StoryExportResult{}, err
	}
	return StoryExportResult{Export: res, DataAudit: audit}, nil
}
