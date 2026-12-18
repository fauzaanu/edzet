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

// A receipt names the affected properties and revision, never cell values,
// user-supplied labels, or the caller's idempotency key.
type ChartEditSummary struct {
	Op         string   `json:"op"`
	ChartID    string   `json:"chartId,omitempty"`
	AnalysisID string   `json:"analysisId,omitempty"`
	Fields     []string `json:"fields,omitempty"`
	From       *int     `json:"from,omitempty"`
	To         *int     `json:"to,omitempty"`
}

type ChartApplied struct {
	ID         string             `json:"id"`
	Version    int                `json:"version"`
	Sheet      string             `json:"sheet"`
	RevisionID string             `json:"revisionId"`
	ChangedIDs []string           `json:"changedIds"`
	Changes    []ChartEditSummary `json:"changes"`
	Warnings   []string           `json:"warnings,omitempty"`
}

type chartReceipt struct {
	Key     string
	Request string
	Result  ChartApplied
}

func chartResult(plan ChartPlan) ChartApplied {
	result := ChartApplied{ID: plan.ID, Sheet: plan.Sheet}
	for _, a := range plan.Analyses {
		result.ChangedIDs = append(result.ChangedIDs, a.AnalysisID)
		result.Changes = append(result.Changes, ChartEditSummary{Op: a.Op, AnalysisID: a.AnalysisID, Fields: []string{"analysis"}})
	}
	for _, d := range plan.Changes {
		if !slices.Contains(result.ChangedIDs, d.ChartID) {
			result.ChangedIDs = append(result.ChangedIDs, d.ChartID)
		}
		item := ChartEditSummary{Op: d.Op, ChartID: d.ChartID, From: d.From, To: d.To}
		if d.After != nil {
			a, b := d.After, d.Before
			if b == nil || a.Type != b.Type {
				item.Fields = append(item.Fields, "type")
			}
			if b == nil && a.Hierarchy != nil || b != nil && !reflect.DeepEqual(a.Hierarchy, b.Hierarchy) {
				item.Fields = append(item.Fields, "hierarchy")
			}
			if b == nil && a.Map != nil || b != nil && !reflect.DeepEqual(a.Map, b.Map) {
				item.Fields = append(item.Fields, "map")
			}
			if b == nil && a.Graph != nil || b != nil && !reflect.DeepEqual(a.Graph, b.Graph) {
				item.Fields = append(item.Fields, "graph")
			}
			if b == nil && a.Radar != "" || b != nil && a.Radar != b.Radar {
				item.Fields = append(item.Fields, "radar")
			}
			if b == nil && a.Market != nil || b != nil && !reflect.DeepEqual(a.Market, b.Market) {
				item.Fields = append(item.Fields, "market")
			}
			if b == nil && len(a.Subtotals) != 0 || b != nil && !slices.Equal(a.Subtotals, b.Subtotals) {
				item.Fields = append(item.Fields, "subtotals")
			}
			if b == nil && a.Distribution != nil || b != nil && !reflect.DeepEqual(a.Distribution, b.Distribution) {
				item.Fields = append(item.Fields, "distribution")
			}
			if b == nil && a.Scale != nil || b != nil && !reflect.DeepEqual(a.Scale, b.Scale) {
				item.Fields = append(item.Fields, "scale")
			}
			if b == nil && a.Theme != "" || b != nil && a.Theme != b.Theme {
				item.Fields = append(item.Fields, "theme")
			}
			if b == nil && len(a.Points) > 0 || b != nil && !slices.Equal(a.Points, b.Points) {
				item.Fields = append(item.Fields, "points")
			}
			if b == nil && a.Spacing != "" || b != nil && a.Spacing != b.Spacing {
				item.Fields = append(item.Fields, "spacing")
			}
			if b == nil && a.HideMarkers || b != nil && a.HideMarkers != b.HideMarkers {
				item.Fields = append(item.Fields, "hideMarkers")
			}
			if b == nil && a.Stacking != "" || b != nil && a.Stacking != b.Stacking {
				item.Fields = append(item.Fields, "stacking")
			}
			if b == nil && a.Extend || b != nil && a.Extend != b.Extend {
				item.Fields = append(item.Fields, "extend")
			}
			if b == nil && a.Orientation != "" || b != nil && a.Orientation != b.Orientation {
				item.Fields = append(item.Fields, "orientation")
			}
			if b == nil && a.SourceSheet != "" || b != nil && a.SourceSheet != b.SourceSheet {
				item.Fields = append(item.Fields, "sourceSheet")
			}
			if b == nil || a.Range != b.Range {
				item.Fields = append(item.Fields, "range")
			}
			if b == nil || a.Headers != b.Headers {
				item.Fields = append(item.Fields, "headers")
			}
			if b == nil || a.Title != b.Title {
				item.Fields = append(item.Fields, "title")
			}
			if b == nil || a.Description != b.Description {
				item.Fields = append(item.Fields, "description")
			}
			if b == nil && len(a.Series) > 0 || b != nil && !slices.Equal(a.Series, b.Series) {
				item.Fields = append(item.Fields, "series")
			}
			if b == nil && a.PrimaryTitle != "" || b != nil && a.PrimaryTitle != b.PrimaryTitle {
				item.Fields = append(item.Fields, "primaryTitle")
			}
			if b == nil && a.SecondaryTitle != "" || b != nil && a.SecondaryTitle != b.SecondaryTitle {
				item.Fields = append(item.Fields, "secondaryTitle")
			}
			if b != nil && a.Legacy != b.Legacy {
				item.Fields = append(item.Fields, "legacy")
			}
		}
		if d.Profile != nil {
			result.Warnings = append(result.Warnings, d.Profile.Warnings...)
		}
		result.Changes = append(result.Changes, item)
	}
	return result
}

// A style-only edit may repair a chart after its source is cleared. A
// changed data binding must resolve to actual observations on commit.
func chartBindingChanged(d ChartDelta) bool {
	a, b := d.Before, d.After
	if a == nil || b == nil || a.Type != b.Type || a.Range != b.Range || a.Headers != b.Headers || a.SourceSheet != b.SourceSheet || a.Orientation != b.Orientation || a.Extend != b.Extend {
		return true
	}
	if b.Type == "scatter" || b.Type == "bubble" {
		return !slices.EqualFunc(a.Series, b.Series, func(x, y spreadsheets.ChartSeries) bool {
			return x.Column == y.Column && x.XColumn == y.XColumn && x.SizeColumn == y.SizeColumn
		})
	}
	if spreadsheets.GraphChart(b.Type) {
		return !reflect.DeepEqual(a.Graph, b.Graph)
	}
	if spreadsheets.HierarchyChart(b.Type) {
		return !reflect.DeepEqual(a.Hierarchy, b.Hierarchy)
	}
	if spreadsheets.MapChart(b.Type) {
		return !reflect.DeepEqual(a.Map, b.Map)
	}
	return false
}

var errReplayedChart = errors.New("chart change already applied")

// ApplyChartChanges re-evaluates the preview on a private snapshot, then checks
// that exact snapshot under the document write lock. Expensive evaluation and
// serialization stay outside the SQLite transaction.
func (w *Workspace) ApplyChartChanges(ctx context.Context, in ChartApplyRequest) (ChartApplied, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" || len(in.IdempotencyKey) > 256 || len(in.PreviewHash) != 64 {
		return ChartApplied{}, invalid("provide a previewHash and an idempotencyKey of 1 to 256 bytes")
	}
	doc, wb, sheet, err := w.chartSource(ctx, in.ChartTarget)
	if err != nil {
		return ChartApplied{}, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return ChartApplied{}, err
	}
	receipt := chartReceipt{Key: fmt.Sprintf("%x", sha256.Sum256([]byte(doc.ID+"\x00"+in.IdempotencyKey))), Request: fmt.Sprintf("%x", sha256.Sum256(raw))}
	var body string
	// A retry commonly starts with an old version. Only the matching receipt
	// below can accept that version, never a new write.
	if in.Version == doc.Version {
		plan, err := planChartChanges(w.withMapAssetLoader(ctx, doc.ProjectID), doc, wb, sheet, in.ChartPreviewRequest)
		if err != nil {
			return ChartApplied{}, err
		}
		if plan.PreviewHash != in.PreviewHash {
			return ChartApplied{}, chartConflict()
		}
		for i, d := range plan.Changes {
			if d.Profile != nil && d.Profile.Market != nil && d.Profile.Market.Count == 0 {
				return ChartApplied{}, invalid("changes[%d]: no complete stock observations", i)
			}
			if d.Profile != nil && d.Profile.Graph != nil {
				if d.Profile.Graph.NodeCount == 0 && chartBindingChanged(d) {
					return ChartApplied{}, invalid("changes[%d]: graph requires at least one node", i)
				}
				continue
			}
			if d.Profile != nil && d.Profile.Hierarchy != nil {
				if d.Profile.Hierarchy.NodeCount == 0 && chartBindingChanged(d) {
					return ChartApplied{}, invalid("changes[%d]: hierarchy requires at least one node", i)
				}
				continue
			}
			if d.Profile != nil && d.Profile.Map != nil {
				continue
			}
			if d.Profile != nil && (d.Profile.Included == 0 || d.Profile.Denominator != nil && *d.Profile.Denominator == 0) &&
				chartBindingChanged(d) {
				if d.After != nil && (d.After.Type == "pie" || d.After.Type == "doughnut") {
					return ChartApplied{}, invalid("changes[%d]: select numeric data with a positive total for pie charts", i)
				}
				return ChartApplied{}, invalid("changes[%d]: select numeric data for this chart", i)
			}
		}
		receipt.Result = chartResult(plan)
		body, err = storedWorkbook(wb)
		if err != nil {
			return ChartApplied{}, err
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
		// Sidebar membership can change while preparing a large chart. vaultMu is
		// already held here, so read the card list from the transaction directly.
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
		receipts, err := readVaultSetting[[]chartReceipt](ctx, tx, "chartReceipts")
		if err != nil {
			return err
		}
		for _, prior := range receipts {
			if prior.Key != receipt.Key {
				continue
			}
			if prior.Request != receipt.Request {
				return &model.Error{Code: model.ErrConflict, Message: "idempotencyKey was already used for another chart request"}
			}
			receipt.Result = prior.Result
			return errReplayedChart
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
			label := "Before chart changes"
			if len(in.Analyses) > 0 {
				label = "Before analysis changes"
				if len(in.Changes) > 0 {
					label = "Before chart and analysis changes"
				}
			}
			meta := model.RevisionMeta{Label: label, Source: actor.Source, Kind: model.RevisionKindAutoHuman, CreatedAt: w.nowTimestamp()}
			if actor.Source == model.RevisionMCP {
				meta.Kind = model.RevisionKindMCPBefore
				meta.Tools = []string{"edzet_apply_chart_changes"}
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
		// Retain up to 32 batches (1 MiB) across restarts. After eviction, the stale
		// document version still prevents the original request from writing twice.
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
		return tx.SaveChartReceipts(ctx, data)
	})
	if errors.Is(err, errReplayedChart) {
		return receipt.Result, nil
	}
	if err != nil {
		if rollback != nil {
			rollback()
		}
		return ChartApplied{}, err
	}
	return receipt.Result, nil
}
