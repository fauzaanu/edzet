package geomaps

import (
	"context"
	"fmt"
)

type Region struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Row  int    `json:"row"` // Zero-based lookup index or -1 if unavailable.
}

type Diagnostic struct {
	Code    string `json:"code"`
	ID      string `json:"id"`
	Indices []int  `json:"indices"` // Zero-based on the side named by Code.
}

type JoinResult struct {
	Attribution Attribution  `json:"attribution"`
	Regions     []Region     `json:"regions"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// Join binds exact keys one to one. The caller retains typed values and missingness.
// Every member of a duplicate group is excluded, even when values agree.
func (ds *Dataset) Join(ctx context.Context, ids []string) (JoinResult, error) {
	if len(ids) > MaxRows {
		return JoinResult{}, fmt.Errorf("reduce lookup to %d rows", MaxRows)
	}
	rows, features := map[string][]int{}, map[string][]int{}
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return JoinResult{}, err
		}
		if id != "" && !validText(id, 256) {
			return JoinResult{}, fmt.Errorf("invalid lookup ID at index %d", i)
		}
		rows[id] = append(rows[id], i)
	}
	for i, f := range ds.features {
		features[f.id] = append(features[f.id], i)
	}
	result := JoinResult{Attribution: ds.credit}
	report := func(id string, indices []int, other int, side string) {
		if id == "" {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{"missing-" + side, id, indices})
			return
		}
		if len(indices) > 1 {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{"duplicate-" + side, id, indices})
		}
		if other == 0 {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{"unmatched-" + side, id, indices})
		}
	}
	for i, f := range ds.features {
		if err := ctx.Err(); err != nil {
			return JoinResult{}, err
		}
		a, b := features[f.id], rows[f.id]
		if i == a[0] {
			report(f.id, a, len(b), "feature")
		}
		row := -1
		if len(a) == 1 && len(b) == 1 {
			row = b[0]
		}
		result.Regions = append(result.Regions, Region{f.id, f.name, row})
	}
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return JoinResult{}, err
		}
		if i == rows[id][0] {
			report(id, rows[id], len(features[id]), "row")
		}
	}
	return result, nil
}
