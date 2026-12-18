//go:build ignore

// Rebuild local, ignored SVG samples from the repository root.
package main

import (
	"edzet/internal/spreadsheets"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
)

func main() {
	root := "agentdocs/issue-144/distribution/_screens"
	if err := os.MkdirAll(root, 0755); err != nil {
		log.Fatal(err)
	}
	u, v := 3., 22.
	for _, tc := range []struct {
		file, kind, title string
		columns           int
		options           spreadsheets.DistributionOptions
	}{
		{"histogram", "histogram", "Dispatch time in minutes", 1, spreadsheets.DistributionOptions{Bins: 7}},
		{"thresholds", "histogram", "Dispatch time with tail groups", 1, spreadsheets.DistributionOptions{Underflow: &u, Overflow: &v, Width: 4}},
		{"pareto", "pareto", "Dispatch intervals by frequency", 1, spreadsheets.DistributionOptions{Edges: []float64{3, 6, 9, 12, 15, 18, 21}}},
		{"frequency", "histogram", "Equal-frequency intervals", 1, spreadsheets.DistributionOptions{Binning: "frequency", Bins: 6}},
		{"dense", "pareto", "High-resolution Pareto", 1, spreadsheets.DistributionOptions{Bins: 100}},
		{"box", "box", "Dispatch time by location", 4, spreadsheets.DistributionOptions{ShowMean: true, MeanLine: true}},
		{"hidden", "box", "Dispatch time by location", 3, spreadsheets.DistributionOptions{Quartiles: "exclusive", HideOutliers: true}},
		{"flat", "box", "Coincident observations", 1, spreadsheets.DistributionOptions{ShowMean: true}},
		{"wide", "box", "All reporting locations", 32, spreadsheets.DistributionOptions{}},
		{"partial", "box", "Legend with missing values", 3, spreadsheets.DistributionOptions{MeanLine: true}},
	} {
		wb := spreadsheets.NewWorkbook("Performance", false)
		sheet := wb.Sheets[0]
		values := []int{1, 2, 3, 3, 3, 3, 4, 4, 4, 5, 6, 6, 6, 7, 7, 7, 7, 8, 9, 10, 12, 13, 14, 15, 18, 20, 30, 32}
		for j := 0; j < tc.columns; j++ {
			name := fmt.Sprintf("Location %d", j+1)
			if j < 4 {
				name = []string{"Central", "އަދަދު", "North", "South"}[j]
			}
			sheet.Cells[spreadsheets.ColumnName(j)+"1"] = name
			if tc.file == "partial" && j == 1 {
				continue
			}
			for i, x := range values {
				if tc.file == "flat" {
					x = 7
				}
				sheet.Cells[spreadsheets.ColumnName(j)+strconv.Itoa(i+2)] = strconv.Itoa(x + (j*7)%17)
			}
		}
		c := spreadsheets.Chart{Type: tc.kind, Theme: "ocean", ID: "demo", Schema: spreadsheets.ChartSchema, Range: "A1:" + spreadsheets.ColumnName(tc.columns-1) + strconv.Itoa(len(values)+1), Headers: "first", Title: tc.title, Distribution: &tc.options}
		p, err := spreadsheets.PreviewChart(wb, sheet, c)
		if err != nil {
			log.Fatal(err)
		}
		raw, err := spreadsheets.ChartSVG(c, p)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, tc.file+".svg"), raw, 0600); err != nil {
			log.Fatal(err)
		}
	}
}
