package spreadsheets

import (
	"strings"
	"testing"
)

func TestChartOnlyHistory(t *testing.T) {
	t.Parallel()
	before := sampleWorkbook()
	after := before.Clone()
	after.Sheets[0].Charts[0].Title = "ޚަރަދު"
	diff := DiffWorkbooks(before, after, 1)
	if diff.Sheets[0].Status != "modified" || diff.TotalChangedCells != 0 {
		t.Fatalf("chart-only edit was lost: %+v", diff)
	}
}

func TestChartMigration(t *testing.T) {
	t.Parallel()
	raw := storedPrefix + `{"sheets":[{"name":"Data","charts":[{"id":"c","type":"bar","range":"A1:O203","title":"ބަޖެޓް","vendor":{"mode":"wide"}}]}]} -->` + "\n## Data\n\nO203\t1000\n"
	wb := FromStored(raw)
	chart := wb.Sheets[0].Charts[0]
	if chart.Type != "column" || chart.Title != "ބަޖެޓް" {
		t.Fatalf("migration: %+v", chart)
	}
	saved, err := Stored(wb)
	if err != nil || !strings.Contains(saved, `"vendor":{"mode":"wide"}`) {
		t.Fatalf("lost extension: %s %v", saved, err)
	}
}

func TestChartValidation(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	s := wb.Sheets[0]
	base := s.Charts[0]
	for _, change := range []func(*Chart){
		func(c *Chart) { c.ID = " " }, func(c *Chart) { c.Schema = 3 }, func(c *Chart) { c.Headers = "guess" },
		func(c *Chart) { c.Type = "unknown" }, func(c *Chart) { c.Range = "A0" },
		func(c *Chart) { c.Extra = map[string]any{"type": "line"} },
	} {
		c := base
		change(&c)
		if err := ValidateChart(c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	s.Charts = append(s.Charts, base)
	if wb.Validate() == nil {
		t.Fatal("accepted duplicate chart id")
	}
	s.Charts[1].ID = "b"
	s.Charts[1].Range = "#REF!"
	if err := wb.Validate(); err != nil {
		t.Fatal(err)
	}
	if ValidateChart(s.Charts[1]) == nil {
		t.Fatal("cannot preview a deleted source")
	}
	s.Charts[1].Schema = 99
	if wb.CheckChartVersions() == nil {
		t.Fatal("future version writable")
	}
}

func TestChartOrderAndBoundedHistory(t *testing.T) {
	t.Parallel()
	wb := sampleWorkbook()
	s := wb.Sheets[0]
	s.Charts = append(s.Charts, Chart{Schema: 2, ID: "c2", Type: "pie", Range: "A1:B3"})
	after := wb.Clone()
	charts := after.Sheets[0].Charts
	charts[0], charts[1] = charts[1], charts[0]
	diff := DiffWorkbooks(wb, after, 1)
	if diff.TotalChangedCharts != 2 || !diff.Sheets[0].Truncated || len(diff.Sheets[0].ChartIDs) != 1 || diff.Sheets[0].ChartIDs[0] != "c2" {
		t.Fatalf("%+v", diff)
	}
}
