package geomaps

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func BenchmarkImport(b *testing.B) {
	data, err := os.ReadFile("testdata/islands.geojson")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Import(b.Context(), data, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJoin(b *testing.B) {
	ds := islands(b)
	ids := make([]string, MaxRows)
	for i := range ids {
		ids[i] = strconv.Itoa(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ds.Join(b.Context(), ids); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLargePolygon(b *testing.B) {
	var coords strings.Builder
	coords.WriteString("[[")
	for i := 0; i < MaxPositions-1; i++ {
		angle := 2 * math.Pi * float64(i) / (MaxPositions - 1)
		fmt.Fprintf(&coords, "[%.8f,%.8f],", 20*math.Cos(angle), 20*math.Sin(angle))
	}
	coords.WriteString("[20,0]]]")
	data := collection(featureJSON("Polygon", coords.String()))
	ds, err := Import(b.Context(), data, opts)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Import", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Import(b.Context(), data, opts); err != nil {
				b.Fatal(err)
			}
		}
	})
	for _, tol := range []float64{0, 0.5} {
		b.Run(fmt.Sprintf("Project-%g", tol), func(b *testing.B) {
			v := View{Width: 1440, Height: 720, Tolerance: tol, Projection: Mercator}
			b.ReportAllocs()
			var scene Scene
			for b.Loop() {
				scene, err = ds.Project(b.Context(), v)
				if err != nil {
					b.Fatal(err)
				}
			}
			encoded, err := json.Marshal(scene)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(len(encoded)), "JSON-bytes")
			b.ReportMetric(float64(scene.OutputPositions), "points")
		})
	}
}

func FuzzImport(f *testing.F) {
	data, err := os.ReadFile("testdata/islands.geojson")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Add(collection(featureJSON("MultiLineString", "[[[180,0],[-170,4]]]")))
	f.Fuzz(func(t *testing.T, data []byte) {
		ds, err := Import(t.Context(), data, opts)
		if err != nil {
			return
		}
		s, err := ds.Project(t.Context(), View{Width: 360, Height: 180, Tolerance: 0.25})
		if err != nil {
			return
		}
		n := 0
		for _, mark := range s.Marks {
			for _, line := range mark.Paths {
				n += len(line)
				for _, p := range line {
					if !(p.X >= 0 && p.X <= 360 && p.Y >= 0 && p.Y <= 180) {
						t.Fatal(p)
					}
				}
			}
		}
		if n != s.OutputPositions || n > MaxScenePoints {
			t.Fatal(n, s.OutputPositions)
		}
	})
}
