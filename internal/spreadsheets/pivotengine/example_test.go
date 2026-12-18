package pivotengine_test

import (
	"context"
	"fmt"

	"edzet/internal/spreadsheets/pivotengine"
)

func ExampleRun() {
	names := []string{"North", "South", "North"}
	amounts := []float64{2, 6, 4}
	source := pivotengine.Source{
		Rows: 3, RowIDs: []int{2, 4, 7},
		Fields: map[string]pivotengine.Column{
			"region": {Len: 3, At: func(i int) pivotengine.Value { return pivotengine.Value{Kind: pivotengine.Text, Text: names[i]} }},
			"amount": {Len: 3, At: func(i int) pivotengine.Value { return pivotengine.Value{Kind: pivotengine.Number, Num: amounts[i]} }},
		},
	}
	spec := pivotengine.Spec{Groups: []string{"region"}, Values: []string{"amount"}, Totals: true, ShowAs: "percent"}
	result, err := pivotengine.Run(context.Background(), spec, source)
	if err != nil {
		panic(err)
	}
	for _, r := range result.Rows {
		ids, _, err := r.Drill(0)
		if err != nil {
			panic(err)
		}
		fmt.Printf("%v %.0f%% %v\n", r.Group, *r.Estimate, ids)
	}
	// Output:
	// [text:North] 50% [2 7]
	// [text:South] 50% [4]
	// [] 100% [2 4 7]
}
