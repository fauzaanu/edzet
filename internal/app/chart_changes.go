package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

// Keep a response below one 256 KiB bridge page, leaving room for envelopes.
const maxChartResponse = 224 << 10

// ChartChange never accepts arbitrary object merges. Pointer fields distinguish
// leaving a property alone from explicitly clearing its value.
type ChartChange struct {
	Op          string  `json:"op" jsonschema:"create, patch, bind, clone, reorder or delete"`
	ChartID     string  `json:"chartId" jsonschema:"Target ID. For create or clone supply a new unique ID"`
	SourceID    string  `json:"sourceId,omitempty" jsonschema:"Existing chart ID for clone"`
	Position    *int    `json:"position,omitempty" jsonschema:"Zero-based destination for reorder, create or clone"`
	Type        *string `json:"type,omitempty" jsonschema:"column, line or pie"`
	Range       *string `json:"range,omitempty" jsonschema:"Local A1 range"`
	Headers     *string `json:"headers,omitempty" jsonschema:"auto, first or none"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty" jsonschema:"Accessible short description"`
}

type ChartPreviewRequest struct {
	ChartTarget
	Version int           `json:"version" jsonschema:"Expected spreadsheet document version"`
	Changes []ChartChange `json:"changes" jsonschema:"One to sixteen operations in order"`
}

type ChartApplyRequest struct {
	ChartPreviewRequest
	PreviewHash    string `json:"previewHash" jsonschema:"From preview_chart for these exact changes"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"Unique request key. Reuse only for an identical retry"`
}

type ChartDelta struct {
	Op      string                     `json:"op"`
	ChartID string                     `json:"chartId"`
	Before  *spreadsheets.Chart        `json:"before,omitempty"`
	After   *spreadsheets.Chart        `json:"after,omitempty"`
	From    *int                       `json:"from,omitempty"`
	To      *int                       `json:"to,omitempty"`
	Profile *spreadsheets.ChartPreview `json:"profile,omitempty"`
}

type ChartPlan struct {
	ID             string       `json:"id"`
	Sheet          string       `json:"sheet"`
	Version        int          `json:"version"`
	Changes        []ChartDelta `json:"changes"`
	PreviewHash    string       `json:"previewHash"`
	EstimatedCells int          `json:"estimatedCells"`
}

// Both preview and commit work on a fresh private workbook. Never mutate a
// live sheet while validation or source extraction can still fail.
func planChartChanges(ctx context.Context, doc model.Document, wb *spreadsheets.Workbook, sheet *spreadsheets.Sheet, in ChartPreviewRequest) (ChartPlan, error) {
	if in.Version != doc.Version {
		return ChartPlan{}, chartConflict()
	}
	if len(in.Changes) < 1 || len(in.Changes) > 16 {
		return ChartPlan{}, invalid("provide 1 to 16 changes")
	}
	if err := wb.CheckChartVersions(); err != nil {
		return ChartPlan{}, invalid("%s", err)
	}
	initial := slices.Clone(sheet.Charts)
	out := ChartPlan{ID: doc.ID, Sheet: sheet.Name, Version: doc.Version}
	size := 0
	for i, change := range in.Changes {
		if err := ctx.Err(); err != nil {
			return ChartPlan{}, err
		}
		delta, err := change.apply(sheet)
		if err != nil {
			return ChartPlan{}, invalid("changes[%d]: %s", i, err)
		}
		if delta.After != nil && change.Op != "reorder" {
			delta.Profile, err = spreadsheets.PreviewChart(wb, sheet, *delta.After)
			if err != nil {
				return ChartPlan{}, invalid("changes[%d]: %s", i, err)
			}
			delta.Profile = delta.Profile.ProfileOnly()
			out.EstimatedCells += delta.Profile.Cells
		}
		encoded, err := json.Marshal(delta)
		if err != nil {
			return ChartPlan{}, err
		}
		size += len(encoded)
		if size > maxChartResponse {
			return ChartPlan{}, invalid("chart preview is too large, use fewer changes or a narrower range")
		}
		out.Changes = append(out.Changes, delta)
	}
	if reflect.DeepEqual(initial, sheet.Charts) || len(initial) == 0 && len(sheet.Charts) == 0 {
		return ChartPlan{}, invalid("the batch makes no chart changes")
	}
	// The normalized plan includes source fingerprints, diagnostics, identities
	// and order. Bind the exact operations too, even if two normalize alike.
	data, err := json.Marshal(struct {
		Plan    ChartPlan
		Changes []ChartChange
	}{out, in.Changes})
	if err != nil {
		return ChartPlan{}, err
	}
	out.PreviewHash = fmt.Sprintf("%x", sha256.Sum256(data))
	return out, nil
}

func chartConflict() error {
	return &model.Error{Code: model.ErrConflict, Message: "the spreadsheet or chart preview changed, read the latest version and preview again"}
}

func (w *Workspace) PreviewChart(ctx context.Context, request ChartPreviewRequest) (ChartPlan, error) {
	doc, wb, sheet, err := w.chartSource(ctx, request.ChartTarget)
	if err != nil {
		return ChartPlan{}, err
	}
	return planChartChanges(ctx, doc, wb, sheet, request)
}

func (change ChartChange) apply(sheet *spreadsheets.Sheet) (ChartDelta, error) {
	delta := ChartDelta{Op: change.Op, ChartID: change.ChartID}
	idx := chartIndex(sheet, change.ChartID)
	add := change.Op == "create" || change.Op == "clone"
	if add && idx >= 0 {
		return delta, fmt.Errorf("chartId is already in use")
	}
	if !add && idx < 0 {
		return delta, fmt.Errorf("chartId was not found in this sheet")
	}
	if change.Op != "clone" && change.SourceID != "" {
		return delta, fmt.Errorf("sourceId is only valid for clone")
	}
	if !add && change.Op != "reorder" && change.Position != nil {
		return delta, fmt.Errorf("position needs a reorder operation")
	}
	pos := idx
	var chart spreadsheets.Chart
	if add {
		chart = spreadsheets.Chart{Schema: spreadsheets.ChartSchema, Headers: "auto"}
		if change.Op == "clone" {
			source := chartIndex(sheet, change.SourceID)
			if source < 0 {
				return delta, fmt.Errorf("sourceId was not found")
			}
			chart = sheet.Charts[source]
		}
		chart.ID = change.ChartID
		pos = len(sheet.Charts)
	} else {
		before := sheet.Charts[idx]
		delta.Before = &before
		delta.From = &idx
		chart = before
	}
	if change.Position != nil {
		pos = *change.Position
		if pos < 0 || pos > len(sheet.Charts) || !add && pos == len(sheet.Charts) {
			return delta, fmt.Errorf("position is outside the chart list")
		}
	}
	switch change.Op {
	case "reorder", "delete":
		if change.Type != nil || change.Title != nil || change.Description != nil || change.Range != nil || change.Headers != nil {
			return delta, fmt.Errorf("%s cannot change chart properties", change.Op)
		}
		if change.Op == "reorder" && change.Position == nil {
			return delta, fmt.Errorf("reorder requires position")
		}
		sheet.Charts = slices.Delete(sheet.Charts, idx, idx+1)
		if change.Op == "delete" {
			return delta, nil
		}
	case "create", "patch", "clone", "bind":
		if change.Op == "bind" && (change.Range == nil || change.Type != nil || change.Title != nil || change.Description != nil) {
			return delta, fmt.Errorf("bind requires range and accepts only headers alongside it")
		}
		if change.Type != nil {
			chart.Type = *change.Type
		}
		if change.Range != nil {
			chart.Range = *change.Range
		}
		if change.Title != nil {
			chart.Title = *change.Title
		}
		if change.Description != nil {
			chart.Description = *change.Description
		}
		if change.Headers != nil {
			chart.Headers = *change.Headers
		}
		chart.Legacy = false
		if err := spreadsheets.ValidateChart(chart); err != nil {
			return delta, err
		}
		if !add {
			sheet.Charts[idx] = chart
		}
	default:
		return delta, fmt.Errorf("unsupported op %q", change.Op)
	}
	if add || change.Op == "reorder" {
		sheet.Charts = slices.Insert(sheet.Charts, pos, chart)
	}
	delta.After = &chart
	delta.To = &pos
	return delta, nil
}
