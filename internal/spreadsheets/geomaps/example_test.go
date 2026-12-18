package geomaps_test

import (
	"context"
	"fmt"
	"os"

	"edzet/internal/spreadsheets/geomaps"
)

func ExampleDataset_Project() {
	ctx := context.Background()
	data, err := os.ReadFile("testdata/islands.geojson")
	if err != nil {
		panic(err)
	}
	ds, err := geomaps.Import(ctx, data, geomaps.Options{Attribution: geomaps.Attribution{
		Source: "Edzet synthetic islands", License: "AGPL-3.0", Version: "1",
	}})
	if err != nil {
		panic(err)
	}
	joined, err := ds.Join(ctx, []string{"002", "001", "3", "route"})
	if err != nil {
		panic(err)
	}
	scene, err := ds.Project(ctx, geomaps.View{Width: 360, Height: 180, Longitude: 180, Zoom: 2})
	if err != nil {
		panic(err)
	}
	for _, mark := range scene.Marks {
		region := joined.Regions[mark.Feature]
		fmt.Println(region.ID, region.Name, region.Row, mark.Kind)
	}
	// Output:
	// 002 ރަށް A 0 Polygon
	// route East 3 LineString
}
