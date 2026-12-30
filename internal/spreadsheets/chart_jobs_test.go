package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestChartPageEscapingAndCoverage(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", true)
	s := wb.Sheets[0]
	labels := []string{strings.Repeat("&", MaxCellText), strings.Repeat("\u2028", MaxCellText), strings.Repeat("މ", MaxCellText), "end"}
	for i, label := range labels {
		s.Cells[Cell{i + 2, 0}.String()] = label
		s.Cells[Cell{i + 2, 3}.String()] = strconv.Itoa(i)
		s.Cells[Cell{i + 2, 2}.String()] = "=1/0"
		s.Cells[Cell{i + 2, 1}.String()] = "unselected"
	}
	p, err := PreviewChart(wb, s, Chart{ID: "a", Type: "column", Range: "A3:A6,C3:D6", Headers: "none"})
	if err != nil {
		t.Fatal(err)
	}
	offset := 0
	for seq := 0; seq < 10; seq++ {
		page, err := p.Page(t.Context(), seq, offset, math.MaxInt)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(page)
		if err != nil || len(raw) > MaxChartPageBytes || strings.Contains(string(raw), "unselected") {
			t.Fatalf("payload %d: %v", len(raw), err)
		}
		if page.FirstRow != 3+offset || page.Sequence != seq || page.Offset != offset || len(page.Columns) != 2 || page.Columns[0].Column != "C" || page.Columns[1].Column != "D" {
			t.Fatal("lost source location")
		}
		for i, label := range page.Labels {
			if label != labels[offset+i] || page.Columns[0].Values[i] != nil || page.Columns[0].Gaps[i] != "error" || *page.Columns[1].Values[i] != float64(i+offset) {
				t.Fatal("incorrect page contents")
			}
		}
		offset += len(page.Labels)
		if page.NextOffset == nil {
			break
		}
		if *page.NextOffset != offset {
			t.Fatal("incorrect continuation")
		}
	}
	if offset != len(labels) {
		t.Fatalf("read %d of %d rows", offset, len(labels))
	}
	p.labels[0] = strings.Repeat("x", MaxChartPageBytes+1)
	if _, err := p.Page(t.Context(), 0, 0, 10); err == nil {
		t.Fatal("oversized label accepted")
	}
	for _, args := range [][3]int{{0, -1, 1}, {0, 5, 1}, {0, 1, 0}, {-1, 0, 1}} {
		if _, err := p.Page(t.Context(), args[0], args[1], args[2]); err == nil {
			t.Fatal("invalid page accepted")
		}
	}
}

func TestChartPageXYAndStack(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"A1": "1", "B1": "3", "C1": "9", "A2": "2", "B2": "=1/0", "C2": "2"}
	for _, chart := range []Chart{{ID: "b", Type: "bubble", Range: "A1:C2"}, {ID: "s", Type: "column", Stacking: "percent", Range: "A1:C2"}} {
		p, err := PreviewChart(wb, s, chart)
		if err != nil {
			t.Fatal(err)
		}
		page, err := p.Page(t.Context(), 0, 0, 2)
		if err != nil {
			t.Fatal(err)
		}
		col := page.Columns[0]
		if *col.Values[0] != 3 || col.Values[1] != nil {
			t.Fatal("lost provenance")
		}
		if chart.Type == "bubble" {
			if col.XColumn != "A" || col.SizeColumn != "C" || *col.X[0] != 1 || *col.Size[0] != 9 || col.X[1] != nil || col.Size[1] != nil {
				t.Fatal("incorrect XY projection")
			}
		} else if *col.Base[0] != 0 || *col.End[0] != 25 || *page.Columns[1].Base[0] != 25 || col.End[1] != nil {
			t.Fatal("incorrect stacked projection")
		}
		*col.Values[0] = 99
		if p.columns[0].values[0] != 3 {
			t.Fatal("page mutated snapshot")
		}
	}
}

type chartCancelContext struct {
	context.Context
	stop   context.CancelFunc
	checks int
}

func (ctx *chartCancelContext) Err() error {
	ctx.checks++
	if ctx.checks == 4 {
		ctx.stop()
	}
	return ctx.Context.Err()
}

func TestChartCancelBetweenChunks(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Data", false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	check := &chartCancelContext{Context: ctx, stop: cancel}
	p, err := PreviewChartContext(check, wb, wb.Sheets[0], Chart{ID: "c", Type: "line", Range: "A1:A100000"})
	if !errors.Is(err, context.Canceled) || p != nil || check.checks != 4 {
		t.Fatalf("cancelled after %d checks: %v", check.checks, err)
	}
}

func BenchmarkChartPage(b *testing.B) {
	wb := NewWorkbook("Data", false)
	s := wb.Sheets[0]
	for i := 1; i <= 10000; i++ {
		for j := 0; j < 5; j++ {
			s.Cells[Cell{i - 1, j}.String()] = strconv.Itoa(i * (j + 1))
		}
	}
	p, err := PreviewChart(wb, s, Chart{ID: "c", Type: "line", Range: "A1:E10000"})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	var encoded []byte
	for b.Loop() {
		page, err := p.Page(b.Context(), 1, 0, 2048)
		if err != nil {
			b.Fatal(err)
		}
		encoded, err = json.Marshal(page)
		if err != nil || len(encoded) > MaxChartPageBytes {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(encoded)), "wire-B/op")
}
