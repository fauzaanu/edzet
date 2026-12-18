//go:build ignore

// Run this file from the repository root with a temporary destination.
package main

import (
	"bytes"
	"log"
	"os"

	"edzet/internal/spreadsheets"
)

func main() {
	if len(os.Args) != 2 && len(os.Args) != 3 {
		log.Fatal("provide an unused temporary .xlsx path")
	}
	source := "internal/spreadsheets/testdata/xlsx_charts.xlsx"
	if len(os.Args) == 3 {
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
	if err := spreadsheets.WriteXLSX(&out, wb); err != nil {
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
