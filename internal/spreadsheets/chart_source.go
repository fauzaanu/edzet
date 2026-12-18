package spreadsheets

import (
	"fmt"
	"strings"
)

// parseChartSource keeps column identity across disjoint spans. All spans
// must describe the same observations, in ascending source order.
func parseChartSource(ref string) (Range, []int, error) {
	var bounds Range
	var cols []int
	if strings.Count(ref, ",") > MaxChartSeries {
		return bounds, nil, fmt.Errorf("select at most %d source spans", MaxChartSeries+1)
	}
	for i, part := range strings.Split(ref, ",") {
		r, err := ParseRange(strings.TrimSpace(part))
		if err != nil {
			return bounds, nil, err
		}
		if i == 0 {
			bounds = r
		} else {
			if r.Start.Row != bounds.Start.Row || r.End.Row != bounds.End.Row {
				return bounds, nil, fmt.Errorf("chart ranges must use the same first and last row")
			}
			if r.Start.Col <= bounds.End.Col {
				return bounds, nil, fmt.Errorf("chart ranges must use distinct columns in increasing order")
			}
			bounds.End.Col = r.End.Col
		}
		if r.Cols() > MaxChartSeries+1-len(cols) {
			return bounds, nil, fmt.Errorf("select at most %d chart columns", MaxChartSeries+1)
		}
		for col := r.Start.Col; col <= r.End.Col; col++ {
			cols = append(cols, col)
		}
	}
	return bounds, cols, nil
}

func chartSourceName(bounds Range, cols []int) string {
	var refs []string
	for i := 0; i < len(cols); {
		j := i
		for j+1 < len(cols) && cols[j+1] == cols[j]+1 {
			j++
		}
		refs = append(refs, Range{Cell{bounds.Start.Row, cols[i]}, Cell{bounds.End.Row, cols[j]}}.String())
		i = j + 1
	}
	return strings.Join(refs, ",")
}
