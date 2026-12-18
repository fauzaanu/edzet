//go:build ignore

// Run this file from the repository root with a temporary destination.
package main

import (
	"bytes"
	"log"
	"os"
	"strings"

	"edzet/internal/spreadsheets"
)

func main() {
	extend := len(os.Args) == 4 && os.Args[3] == "--extend"
	if len(os.Args) != 2 && len(os.Args) != 3 && !extend {
		log.Fatal("provide an unused temporary .xlsx path")
	}
	source := "internal/spreadsheets/testdata/xlsx_charts.xlsx"
	if len(os.Args) >= 3 {
		source = os.Args[2]
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		log.Fatal(err)
	}
	wb, err := spreadsheets.ReadXLSX(raw)
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 2 {
		sheet := wb.Sheets[0]
		sheet.Cells["B2"] = "20"
		sheet.Charts = append(sheet.Charts, spreadsheets.Chart{ID: "combo", Schema: spreadsheets.ChartSchema, Type: "combo", Range: "A1:C5", Headers: "first", PrimaryTitle: "Sales (USD)", SecondaryTitle: "Margin (%)", Series: []spreadsheets.ChartSeries{
			{Column: "B", Axis: "primary", Mark: "column", Color: "#346788", Trend: true, Error: 4.5},
			{Column: "C", Axis: "secondary", Mark: "line", Color: "#fea012", Trend: true, Error: 0.02},
		}})
	}
	var out bytes.Buffer
	if extend {
		// Start each binding at its header and first observation. A correct
		// materialization should still pass the same external fixture checks.
		charts := wb.Sheets[0].Charts
		for i, c := range charts {
			refs := strings.Split(c.Range, ",")
			for j, ref := range refs {
				r, err := spreadsheets.ParseRange(ref)
				if err != nil {
					log.Fatal(err)
				}
				if c.Orientation == "rows" {
					r.End.Col = r.Start.Col + 1
				} else {
					r.End.Row = r.Start.Row + 1
				}
				refs[j] = r.String()
			}
			charts[i].Range, charts[i].Extend = strings.Join(refs, ","), true
		}
		report, err := spreadsheets.WriteXLSXWithReport(&out, wb)
		if err != nil || len(report.Losses) != len(charts) {
			log.Fatal(err, report)
		}
		for _, loss := range report.Losses {
			if loss.Code != "dynamic_range" {
				log.Fatal(loss)
			}
		}
	} else if err := spreadsheets.WriteXLSX(&out, wb); err != nil {
		log.Fatal(err)
	}
	file, err := os.OpenFile(os.Args[1], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		log.Fatal(err)
	}
	if _, err = file.Write(out.Bytes()); err != nil {
		log.Fatal(err)
	}
	if err := file.Close(); err != nil {
		log.Fatal(err)
	}
}
