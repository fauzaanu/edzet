package geomaps

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

var opts = Options{Attribution: Attribution{"Edzet synthetic islands", "AGPL-3.0", "1"}}

func islands(t testing.TB) *Dataset {
	t.Helper()
	b, err := os.ReadFile("testdata/islands.geojson")
	if err != nil {
		t.Fatal(err)
	}
	ds, err := Import(t.Context(), b, opts)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func collection(features ...string) []byte {
	return []byte(`{"type":"FeatureCollection","features":[` + strings.Join(features, ",") + `]}`)
}
func featureJSON(kind, coords string) string {
	return `{"type":"Feature","id":"x","properties":{"key":"001"},"geometry":{"type":"` + kind + `","coordinates":` + coords + `}}`
}

func TestJoin(t *testing.T) {
	ds := islands(t)
	r, err := ds.Join(t.Context(), []string{"3", "001", "002", "002", "1", ""})
	if err != nil {
		t.Fatal(err)
	}
	want := JoinResult{opts.Attribution, []Region{{"001", "ރަށް A", 1}, {"002", "ރަށް A", -1}, {"3", "Harbour މާލެ", 0}, {"route", "East", -1}}, []Diagnostic{
		{"unmatched-feature", "route", []int{3}}, {"duplicate-row", "002", []int{2, 3}}, {"unmatched-row", "1", []int{4}}, {"missing-row", "", []int{5}},
	}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("%+v", r)
	}
	f := featureJSON("Point", "[1,2]")
	o := opts
	o.IDProperty = "key"
	d, err := Import(t.Context(), collection(f, f), o)
	if err != nil {
		t.Fatal(err)
	}
	r, err = d.Join(t.Context(), []string{"001"})
	if err != nil || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "duplicate-feature" || r.Regions[0].Row != -1 || r.Regions[1].Row != -1 {
		t.Fatal(r, err)
	}
}

func TestReject(t *testing.T) {
	f := featureJSON("Point", "[1,2]")
	for i, b := range [][]byte{
		collection(), append(collection(f), 'x'), make([]byte, MaxBytes+1),
		collection(strings.Replace(f, `"id"`, `"id":1,"id"`, 1)),
		collection(strings.Replace(f, `"x"`, `null`, 1)),
		collection(featureJSON("LineString", "[[1,2]]")), collection(featureJSON("Polygon", "[[[1,2],[2,3],[3,4],[4,5]]]")),
		collection(featureJSON("GeometryCollection", "[]")),
		collection(featureJSON("MultiPoint", "[[0,0],[0,91]]")),
		collection(featureJSON("Point", "[181,0]")), collection(featureJSON("Point", "[null,0]")), collection(featureJSON("Point", "[0,0,1,2]")),
		collection(featureJSON("LineString", "["+strings.Repeat("[1,2],", MaxPositions)+"[1,2]]")),
	} {
		if d, err := Import(t.Context(), b, opts); err == nil || d != nil {
			t.Errorf("accepted %d", i)
		}
	}
	if _, err := Import(t.Context(), collection(f), Options{}); err == nil {
		t.Fatal("missing attribution")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Import(ctx, collection(f), opts); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ds := islands(t)
	if _, err := ds.Join(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := ds.Join(t.Context(), make([]string, MaxRows+1)); err == nil {
		t.Fatal("row limit")
	}
}
