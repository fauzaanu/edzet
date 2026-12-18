package pivotengine

import (
	"strconv"
	"testing"
)

func synthetic(n, distinct int) Source {
	labels := make([]string, distinct)
	for i := range labels {
		labels[i] = strconv.Itoa(i)
	}
	return Source{FirstRow: 11, Rows: n, Fields: map[string]Column{
		"A": {n, func(i int) Value { return txt(labels[i%distinct]) }},
		"B": {n, func(i int) Value { return num(float64(i + 1)) }},
	}}
}

func BenchmarkPivot(b *testing.B) {
	for _, tc := range []struct {
		name             string
		n, distinct, top int
	}{
		{"Top50000", 50000, 50000, 10}, {"Running1000", 50000, 1000, 0}, {"Million", 1000000, 100, 0}, {"Top100000", 100000, 100000, 10},
	} {
		b.Run(tc.name, func(b *testing.B) {
			d := synthetic(tc.n, tc.distinct)
			s := Spec{Groups: []string{"A"}, Values: []string{"B"}, Top: tc.top, ShowAs: "running"}
			if tc.top > 0 {
				s.Sort = "descending"
				s.Totals = true
				s.ShowAs = "value"
				s.Measures = []string{"sum", "count", "mean", "min", "max"}
			}
			b.ReportAllocs()
			for b.Loop() {
				r := run(b, s, d)
				if r.Rows[len(r.Rows)-1].Count != tc.n {
					b.Fatal("incorrect population")
				}
			}
		})
	}
}
