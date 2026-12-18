package distributionstats_test

import (
	"context"
	"fmt"
	"testing"

	"edzet/internal/spreadsheets/distributionstats"
)

func ExampleAnalyze() {
	a, b, c := 2., 5., 8.
	rows := []distributionstats.Row{
		{ID: 7, Group: "A", Values: []*float64{&a, &c}},
		{ID: 8, Group: "A", Values: []*float64{&b, nil}},
		{ID: 9, Group: "A", Values: []*float64{&c, &a}},
	}
	report, err := distributionstats.Analyze(context.Background(), rows, distributionstats.Options{
		Fields: []string{"before", "after"}, Pairs: true, Probabilities: []float64{.75},
	})
	if err != nil {
		panic(err)
	}
	g := report.Groups[0]
	fmt.Println(g.Key, *g.Summaries[0].Percentiles[0].Value, g.Pairs[0].Included, *g.Pairs[0].Kendall.Value)
	// Output: A 6.5 [7 9] -1
}

func BenchmarkAnalyze(b *testing.B) {
	for _, groups := range []int{1, 25} {
		rows := make([]distributionstats.Row, 25000)
		for i := range rows {
			w := float64(i%4 + 1)
			values := make([]*float64, 4)
			for j := range values {
				v := float64((i*(j+3) + i/11) % 997)
				if (i+j)%41 != 0 {
					values[j] = &v
				}
			}
			rows[i] = distributionstats.Row{ID: i + 1, Group: fmt.Sprint(i % groups), Values: values, Weight: &w}
		}
		for _, pairs := range []bool{false, true} {
			b.Run(fmt.Sprintf("n25000/p4/g%d/pairs%t", groups, pairs), func(b *testing.B) {
				o := distributionstats.Options{Fields: []string{"a", "b", "c", "d"}, Frequency: true, Pairs: pairs, Probabilities: []float64{.1, .9}}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := distributionstats.Analyze(b.Context(), rows, o); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
