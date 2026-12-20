//go:build ignore

// Edzet evaluates this file as a Go statement block with JSON input.
if input.mode == "summarize_notebook" || input.notebook != nil || input.cells != nil && input.mode != "analyze_rows" {
	book := input
	if input.notebook != nil {
		book = input.notebook
	}
	counts := map[string]any{"markdown": 0, "sql": 0, "go": 0, "python": 0}
	status := map[string]any{"ok": 0, "failed": 0, "pending": 0}
	for _, cell := range book.cells {
		kind := cell.kind
		counts[kind] = counts[kind] + 1
		state := "pending"
		if cell.output != nil {
			state = "failed"
			if cell.output.ok == true {
				state = "ok"
			}
		}
		status[state] = status[state] + 1
	}
	return map[string]any{"title": book.title, "count": len(book.cells), "byKind": counts, "byStatus": status}
}

rows, column, label := input.rows, input.column, input.label
if rows == nil && input.prev != nil && input.prev.table != nil {
	rows = input.prev.table.rows
}
if column == nil || column == "" {
	column = "Revenue"
}
if label == nil || label == "" {
	label = "Quarter"
}

values, labels, growth := []any{}, []any{}, []any{}
peak := ""
high := 0.0
for i, row := range rows {
	raw := row[column]
	n, numeric := raw.(float64)
	if raw == nil || !numeric {
		continue
	}
	name := string(row[label])
	if name == "" {
		name = strconv.Itoa(i + 1)
	}
	if len(values) == 0 || n > high {
		high, peak = n, name
	}
	if len(values) > 0 {
		prev := values[len(values)-1]
		if prev != 0 {
			growth = append(growth, (n-prev)/prev*100)
		}
	}
	values = append(values, n)
	labels = append(labels, name)
}
if len(values) == 0 {
	return map[string]any{"error": "No numeric values in " + column + ". Run a SQL cell first or choose another column."}
}
stdev, change := 0.0, "—"
if len(values) > 1 {
	stdev = stats.Stdev(values)
}
if len(growth) > 0 {
	change = strconv.FormatFloat(mean(growth), "f", 1, 64) + "%"
}
total, low := sum(values), min(values)
summary := map[string]any{
	"column": column, "count": len(values), "sum": total, "mean": mean(values),
	"median": median(values), "min": low, "max": high, "stdev": stdev,
}
kpis := []any{
	map[string]any{"label": "Total " + column, "value": total},
	map[string]any{"label": "Average growth", "value": change, "note": "Per period"},
	map[string]any{"label": "Peak " + label, "value": peak, "note": high},
}

// Draw around a common zero baseline, including for all-negative series.
// Keep the chart small even when the statistics cover thousands of rows.
bars := int(min(12, len(values)))
scale := 360 / max(0.000001, max(high, 0)-min(low, 0))
zero := 108 - min(low, 0)*scale
svg := `<svg xmlns="http://www.w3.org/2000/svg" width="100%" viewBox="0 0 600 ` + strconv.Itoa(36*bars) + `">`
for i := 0; i < bars; i++ {
	name := labels[i]
	if len(name) > 16 {
		name = "#" + strconv.Itoa(i+1)
	}
	name = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(name, "&", "&amp;"), "<", "&lt;"), ">", "&gt;")
	y := i*36
	w := values[i]*scale
	svg += `<text x="0" y="` + strconv.Itoa(y+23) + `">` + name + `</text>`
	svg += `<rect x="` + strconv.Itoa(int(zero+min(0,w))) + `" y="` + strconv.Itoa(y+7) + `" width="` + strconv.Itoa(int(math.Abs(w))) + `" height="22" rx="4"/>`
	svg += `<text x="598" y="` + strconv.Itoa(y+23) + `" text-anchor="end">` + strconv.FormatFloat(values[i], "f", -1, 64) + `</text>`
}
result := map[string]any{"kpis": kpis, "svg": svg + "</svg>", "json": summary}
if len(values) > bars {
	result["text"] = "Chart shows the first 12 numeric rows."
}
return result
