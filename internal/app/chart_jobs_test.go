package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func jobFixture(t *testing.T) (*ChartJobs, ChartJobRequest) {
	t.Helper()
	w, req, _, _ := chartSetup(t)
	return NewChartJobs(w), ChartJobRequest{ID: req.ID, Version: req.Version, Spec: &spreadsheets.Chart{ID: "a", Type: "line", Range: "A1:O203"}}
}

func TestChartJobSessionAndDirtyDeltas(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	jobs, req := jobFixture(t)
	a := must[ChartJobInfo](t)(jobs.Open(ctx, req))
	b := must[ChartJobInfo](t)(jobs.Open(ctx, req))
	if a.Handle == b.Handle || jobs.jobs[a.Handle].preview != jobs.jobs[b.Handle].preview {
		t.Fatal("identical requests should share results behind distinct handles")
	}
	req.Deltas = []ChartCellDelta{{Ref: "B203", Raw: "12"}, {Ref: "N202", Raw: ""}}
	dirty := must[ChartJobInfo](t)(jobs.Open(ctx, req))
	if jobs.jobs[a.Handle].snapshot != jobs.jobs[dirty.Handle].snapshot || dirty.Profile.Fingerprint == a.Profile.Fingerprint {
		t.Fatal("expected a shared base and independent dirty result")
	}
	page := ChartPageRequest{ChartJobRef: dirty.ChartJobRef, Sequence: 7, Offset: 200, Limit: 2}
	p := must[spreadsheets.ChartPage](t)(jobs.Page(ctx, page))
	if p.FirstRow != 202 || p.Columns[12].Values[0] != nil || *p.Columns[13].Values[1] != 120000 {
		t.Fatal("dirty preview did not recalculate formulas")
	}
	if _, err := NewChartJobs(jobs.workspace).Page(ctx, page); !errors.Is(err, model.ErrConflict) {
		t.Fatal("handle worked in another desktop session")
	}
	denied := ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: "unrelated"})
	if _, err := jobs.Page(denied, page); err == nil {
		t.Fatal("scope bypass")
	}
	for _, ref := range []ChartJobRef{{ID: "different", Version: a.Version, Handle: a.Handle}, {ID: a.ID, Version: a.Version + 1, Handle: a.Handle}} {
		if _, err := jobs.Page(ctx, ChartPageRequest{ChartJobRef: ref, Limit: 1}); err == nil {
			t.Fatal("scope bypass")
		}
		if err := jobs.Release(ref); err == nil {
			t.Fatal("released another handle")
		}
	}
	if err := jobs.Release(dirty.ChartJobRef); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Page(ctx, page); !errors.Is(err, model.ErrConflict) {
		t.Fatal("read released handle")
	}
	page.ChartJobRef = b.ChartJobRef
	p = must[spreadsheets.ChartPage](t)(jobs.Page(ctx, page))
	if *p.Columns[13].Values[1] != 90000 || *p.Columns[12].Values[0] != 10 {
		t.Fatal("dirty cells leaked")
	}
	persisted := must[WorkbookDocument](t)(jobs.workspace.GetWorkbook(ctx, req.ID))
	if persisted.Version != req.Version || persisted.Workbook.Sheets[0].Cells["B203"] != "9" {
		t.Fatal("preview wrote to the workbook")
	}
	if err := jobs.Release(a.ChartJobRef); err != nil {
		t.Fatal(err)
	}
	must[WriteRangeResult](t)(jobs.workspace.WriteRange(ctx, WriteRangeRequest{ID: req.ID, Version: req.Version, Range: "B203", Values: [][]string{{"16"}}}))
	if _, err := jobs.Page(ctx, page); !errors.Is(err, model.ErrConflict) {
		t.Fatal("stale page delivered")
	}
	if _, err := jobs.Open(ctx, req); !errors.Is(err, model.ErrConflict) {
		t.Fatal("stale request accepted")
	}
	if len(jobs.jobs) != 0 {
		t.Fatal("obsolete job retained")
	}
}

func TestChartJobBoundsReleaseAndCancellation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	jobs, req := jobFixture(t)
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := jobs.Open(cancelCtx, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, deltas := range [][]ChartCellDelta{
		{{Ref: "B1"}, {Ref: "$B$1"}}, {{Ref: "A0"}}, {{Sheet: "absent", Ref: "A1"}}, {{Ref: "D3", Raw: strings.Repeat("a", spreadsheets.MaxCellText+1)}}, make([]ChartCellDelta, 1025),
	} {
		bad := req
		bad.Deltas = deltas
		if _, err := jobs.Open(ctx, bad); err == nil {
			t.Fatal("invalid delta accepted")
		}
	}
	if len(jobs.jobs) > 0 {
		t.Fatal("incomplete handles retained")
	}
	var refs []ChartJobRef
	for range maxChartJobs {
		refs = append(refs, must[ChartJobInfo](t)(jobs.Open(ctx, req)).ChartJobRef)
	}
	if _, err := jobs.Open(ctx, req); !errors.Is(err, model.ErrValidation) {
		t.Fatal("active handle cap not enforced")
	}
	page := ChartPageRequest{ChartJobRef: refs[0], Limit: 2}
	if _, err := jobs.Page(cancelCtx, page); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	jobs.workers <- struct{}{}
	jobs.workers <- struct{}{}
	if _, err := jobs.Page(ctx, page); !errors.Is(err, model.ErrUnavailable) {
		t.Fatal("backpressure missing")
	}
	<-jobs.workers
	<-jobs.workers
	for _, ref := range refs {
		if err := jobs.Release(ref); err != nil {
			t.Fatal(err)
		}
	}
	for range 50 {
		info := must[ChartJobInfo](t)(jobs.Open(ctx, req))
		if err := jobs.Release(info.ChartJobRef); err != nil {
			t.Fatal(err)
		}
	}
	if len(jobs.jobs) != 0 || jobs.retainedLocked() != 0 || len(jobs.workers) != 0 || len(jobs.opening) != 0 {
		t.Fatal("closed previews retained resources")
	}
	jobs.ttl = -time.Second
	expired := must[ChartJobInfo](t)(jobs.Open(ctx, req))
	if _, err := jobs.Page(ctx, ChartPageRequest{ChartJobRef: expired.ChartJobRef, Limit: 1}); !errors.Is(err, model.ErrConflict) {
		t.Fatal("expired handle accepted")
	}
}

func TestChartJobCacheAdmission(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	jobs, req := jobFixture(t)
	req.Spec.Range = "D1:D100000"
	var refs []ChartJobRef
	for n := 0; n < maxChartJobs; n++ {
		req.Deltas = []ChartCellDelta{{Ref: "D2", Raw: strings.Repeat("1", n+1)}}
		opened, err := jobs.Open(ctx, req)
		if err != nil {
			if !strings.Contains(err.Error(), "cache is full") || n == 0 {
				t.Fatal(err)
			}
			break
		}
		refs = append(refs, opened.ChartJobRef)
	}
	if len(refs) == maxChartJobs || jobs.retainedLocked() > chartCacheBudget {
		t.Fatal("cache budget not enforced")
	}
	for _, ref := range refs {
		if err := jobs.Release(ref); err != nil {
			t.Fatal(err)
		}
	}
	retry := must[ChartJobInfo](t)(jobs.Open(ctx, req))
	if err := jobs.Release(retry.ChartJobRef); err != nil {
		t.Fatal(err)
	}
}
