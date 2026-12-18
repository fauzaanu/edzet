package convert

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"edzet/internal/presentations"
)

// Import a complete category/value cache only. Gaps, mixed chart types and
// invalid numbers must not silently become zeroes in an editable chart.
func (r *pptReader) chart(target string) (*presentations.Chart, error) {
	if !strings.HasPrefix(target, "ppt/charts/") {
		return nil, nil
	}
	if r.chartCache == nil {
		r.chartCache = make(map[string]*presentations.Chart)
	}
	if chart, ok := r.chartCache[target]; ok {
		return chart, nil
	}
	r.chartCache[target] = nil
	root, err := wordPart(r.parts[target])
	if err != nil {
		return nil, err
	}
	source := root.child("chart")
	plot := source.child("plotArea")
	if plot == nil {
		return nil, nil
	}
	dest := &presentations.Chart{Title: pptText(source.child("title").child("tx").child("rich"))}
	for _, kind := range plot.children {
		if !strings.HasSuffix(kind.Name.Local, "Chart") {
			continue
		}
		if dest.Type != "" {
			return nil, nil
		}
		switch kind.Name.Local {
		case "barChart", "lineChart", "pieChart":
			dest.Type = strings.TrimSuffix(kind.Name.Local, "Chart")
		default:
			return nil, nil
		}
		for _, series := range kind.children {
			if series.Name.Local != "ser" {
				continue
			}
			values := pptChartPoints(series.child("val"))
			if len(values) == 0 || len(dest.Series) >= 32 {
				return nil, nil
			}
			if len(dest.Series) == 0 {
				dest.Labels = pptChartPoints(series.child("cat"))
			}
			if len(dest.Labels) != len(values) {
				return nil, nil
			}
			tx := series.child("tx")
			row := presentations.Series{}
			if name := tx.child("v"); name != nil {
				row.Name = name.text.String()
			} else if names := pptChartPoints(tx); len(names) > 0 {
				row.Name = names[0]
			}
			for _, s := range values {
				v, err := strconv.ParseFloat(s, 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, nil
				}
				row.Values = append(row.Values, v)
			}
			dest.Series = append(dest.Series, row)
		}
	}
	if len(dest.Series) == 0 {
		return nil, nil
	}
	if dest.Title == "" && len(dest.Series) == 1 && source.val("autoTitleDeleted") == "0" {
		dest.Title = dest.Series[0].Name
	}
	r.chartCache[target] = dest
	return dest, nil
}

func pptChartPoints(node *wordNode) []string {
	for _, kind := range []string{"str", "num"} {
		cache := node.child(kind + "Ref").child(kind + "Cache")
		if cache == nil {
			cache = node.child(kind + "Lit")
		}
		if cache == nil {
			continue
		}
		n := nonnegative(cache.val("ptCount"), 0, 1024)
		if n == 0 || n > len(cache.children) {
			return nil
		}
		pts := make([]string, n)
		count := 0
		for _, pt := range cache.children {
			if pt.Name.Local != "pt" {
				continue
			}
			idx := nonnegative(pt.attr("idx"), -1, n-1)
			v := pt.child("v")
			if idx < 0 || v == nil || v.text.Len() == 0 || pts[idx] != "" {
				return nil
			}
			pts[idx] = v.text.String()
			count++
		}
		if count == n {
			return pts
		}
	}
	return nil
}

func (r *pptReader) countChart(chart *presentations.Chart) error {
	r.content += len(chart.Title)
	for _, label := range chart.Labels {
		r.content += len(label) + 3
	}
	for _, row := range chart.Series {
		r.content += len(row.Name) + len(row.Values)*8
	}
	if r.content > MaxSourceBytes {
		return fmt.Errorf("PPTX chart data exceeds 16 MiB")
	}
	return nil
}
