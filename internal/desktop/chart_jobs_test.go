package desktop

import (
	"encoding/json"
	"errors"
	"runtime"
	"strconv"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

func chartJobDesktop(t testing.TB, rows int) (*SpreadsheetService, app.ChartJobRequest) {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := app.NewWorkspace(db, nil)
	if _, err := w.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	service := NewSpreadsheetService(NewTestCoreGate(), w)
	doc, err := service.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	sheet := doc.Workbook.Sheets[0]
	for i := range rows {
		for j := range 5 {
			sheet.Cells[spreadsheets.Cell{Row: i, Col: j}.String()] = strconv.Itoa((i + 1) * (j + 1))
		}
	}
	sheet.Charts = []spreadsheets.Chart{{ID: "a", Schema: spreadsheets.ChartSchema, Type: "line", Range: "A1:E" + strconv.Itoa(rows)}}
	saved, err := service.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	return service, app.ChartJobRequest{ID: doc.ID, Version: saved.Version, ChartID: "a"}
}

func TestChartJobDesktopRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, req := chartJobDesktop(t, 200)
	job, err := service.OpenChartJob(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	input := app.ChartPageRequest{ChartJobRef: job.ChartJobRef, Sequence: 1, Offset: 198, Limit: 50}
	page, err := service.ReadChartPage(ctx, input)
	if err != nil || page.NextOffset != nil || page.FirstRow != 199 || *page.Columns[3].Values[1] != 1000 {
		t.Fatalf("incorrect tail page: %+v %v", page, err)
	}
	if err := service.ReleaseChartJob(ctx, job.ChartJobRef); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadChartPage(ctx, input); !errors.Is(err, model.ErrConflict) {
		t.Fatal("released chart remains readable")
	}
}

// Measures the real desktop service, SQLite revision checks and JSON
// serialization. Native Wails IPC and browser paint are outside this interval.
func BenchmarkChartJobDesktop(b *testing.B) {
	ctx := b.Context()
	service, req := chartJobDesktop(b, 10000)
	cycle := func() int {
		job, err := service.OpenChartJob(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		raw, err := json.Marshal(job)
		if err != nil {
			b.Fatal(err)
		}
		n := len(raw)
		page, err := service.ReadChartPage(ctx, app.ChartPageRequest{ChartJobRef: job.ChartJobRef, Sequence: 1, Limit: 2048})
		if err != nil {
			b.Fatal(err)
		}
		raw, err = json.Marshal(page)
		if err != nil {
			b.Fatal(err)
		}
		if err := service.ReleaseChartJob(ctx, job.ChartJobRef); err != nil {
			b.Fatal(err)
		}
		return n + len(raw)
	}
	cycle()
	b.ReportAllocs()
	var size int
	for b.Loop() {
		size = cycle()
	}
	b.ReportMetric(float64(size), "wire-B/op")
}

func TestChartJobDesktopRetention(t *testing.T) {
	t.Parallel()
	service, req := chartJobDesktop(t, 1000)
	cycle := func() {
		job, err := service.OpenChartJob(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ReadChartPage(t.Context(), app.ChartPageRequest{ChartJobRef: job.ChartJobRef, Limit: 1000}); err != nil {
			t.Fatal(err)
		}
		if err := service.ReleaseChartJob(t.Context(), job.ChartJobRef); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		cycle()
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range 50 {
		cycle()
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(service)
	t.Logf("50 preview cycles, live Go heap delta %d B", int64(after.HeapAlloc)-int64(before.HeapAlloc))
	if after.HeapAlloc > before.HeapAlloc+(5<<20) {
		t.Error("chart preview retention exceeds 5 MiB")
	}
}
