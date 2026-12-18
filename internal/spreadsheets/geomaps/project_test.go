package geomaps

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestWorld(t *testing.T) {
	ds := islands(t)
	v := View{Width: 360, Height: 180, Tolerance: 0.1}
	scene, err := ds.Project(t.Context(), v)
	if err != nil {
		t.Fatal(err)
	}
	if len(scene.Marks) != 7 || scene.Attribution != opts.Attribution || scene.SourcePositions != 24 {
		t.Fatalf("%+v", scene)
	}
	m := scene.Marks
	if len(m[0].Paths) != 2 || len(m[0].Paths[0]) != 5 || math.Abs(area(m[0].Paths[0])) != 4 || math.Abs(area(m[0].Paths[1])) != 0.25 {
		t.Fatal(m[0])
	}
	if !m[1].Tiny || m[1].Part != 1 || len(m[1].Paths[0]) != 5 {
		t.Fatal(m[1])
	}
	for _, p := range m[2:4] {
		if p.Feature != 1 || math.Abs(area(p.Paths[0])) != 4 {
			t.Fatal(p)
		}
	}
	if m[4].Paths[0][0] != (Point{253, 86}) {
		t.Fatal(m[4])
	}
	if !reflect.DeepEqual(m[5].Paths[0], []Point{{0, 90}, {10, 90}}) || !reflect.DeepEqual(m[6].Paths[0], []Point{{350, 90}, {360, 90}}) {
		t.Fatal(m[5:])
	}
	v.Longitude = 180
	v.Zoom = 2
	centered, err := ds.Project(t.Context(), v)
	if err != nil || len(centered.Marks) != 2 || math.Abs(area(centered.Marks[0].Paths[0])) != 128 || !reflect.DeepEqual(centered.Marks[1].Paths[0], []Point{{140, 90}, {220, 90}}) {
		t.Fatal(centered, err)
	}
	v.Longitude = 73.1005
	v.Latitude = 5.1005
	v.Zoom = 12
	closeup, err := ds.Project(t.Context(), v)
	if err != nil || len(closeup.Marks) != 1 || closeup.Marks[0].Tiny || closeup.Marks[0].Part != 1 || math.Abs(math.Abs(area(closeup.Marks[0].Paths[0]))-4.096*4.096) > 1e-8 {
		t.Fatal(closeup, err)
	}
	again, err := ds.Project(t.Context(), scene.View)
	if err != nil || !reflect.DeepEqual(scene, again) {
		t.Fatal("camera replay changed output", err)
	}
}

func TestClipping(t *testing.T) {
	route := []Point{{-1, 1}, {5, 1}, {5, 3}, {-1, 3}}
	if got := clipLine(route, 4, 4); !reflect.DeepEqual(got, [][]Point{{{0, 1}, {4, 1}}, {{4, 3}, {0, 3}}}) {
		t.Fatal(got)
	}
	box := []Point{{-1, -1}, {5, -1}, {5, 5}, {-1, 5}, {-1, -1}}
	clipped := clipRing(box, 4, 4)
	if len(clipped) != 5 || area(clipped) != 16 {
		t.Fatal(clipped)
	}
	if clipRing([]Point{{0, 0}, {-1, 1}, {-1, 2}, {0, 0}}, 4, 4) != nil {
		t.Fatal("edge contact")
	}
	if got := simplify([]Point{{0, 0}, {1, 0.1}, {2, 0}, {2, 3}}, 0.2); !reflect.DeepEqual(got, []Point{{0, 0}, {2, 0}, {2, 3}}) {
		t.Fatal(got)
	}
}

func TestMercator(t *testing.T) {
	ds, err := Import(t.Context(), collection(featureJSON("MultiPoint", "[[0,45],[0,90],[0,-90],[180,0]]")), opts)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ds.Project(t.Context(), View{Width: 360, Height: 400, Projection: Mercator})
	if err != nil || len(s.Marks) != 4 {
		t.Fatal(s, err)
	}
	for i, p := range []Point{{180, 149.5010132894738}, {180, 20}, {180, 380}, {0, 200}} {
		got := s.Marks[i].Paths[0][0]
		if math.Hypot(got.X-p.X, got.Y-p.Y) > 1e-9 {
			t.Fatal(got, p)
		}
	}
}

func TestViewErrors(t *testing.T) {
	ds := islands(t)
	for _, v := range []View{{}, {Width: 1, Height: 1, Zoom: math.NaN()}, {Width: 1, Height: 1, Projection: "other"}, {Width: 1, Height: 1, Latitude: -91}, {Width: 1, Height: 1, Tolerance: 9}} {
		if _, err := ds.Project(t.Context(), v); err == nil {
			t.Fatal(v)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ds.Project(ctx, View{Width: 360, Height: 180}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestUnsupportedRings(t *testing.T) {
	for _, coords := range []string{"[[[0,0],[1,1],[2,2],[0,0]]]", "[[[0,80],[120,80],[-120,80],[0,80]]]"} {
		ds, err := Import(t.Context(), collection(featureJSON("Polygon", coords)), opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ds.Project(t.Context(), View{Width: 360, Height: 180}); err == nil {
			t.Fatal("unsupported ring silently dropped")
		}
	}
}

func TestWrappedHoleAndClippedRoute(t *testing.T) {
	// Hole starts on the opposite side of the seam from its exterior.
	polygon := featureJSON("Polygon", "[[[178,-3],[-178,-3],[-178,3],[178,3],[178,-3]],[[-179,-1],[179,-1],[179,1],[-179,1],[-179,-1]]]")
	route := featureJSON("MultiLineString", "[[[-170,0],[170,0]],[[0,0],[1,1]]]")
	ds, err := Import(t.Context(), collection(polygon, route), opts)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ds.Project(t.Context(), View{Width: 360, Height: 180})
	if err != nil || len(s.Marks) != 5 {
		t.Fatal(s, err)
	}
	for _, m := range s.Marks[:2] {
		if len(m.Paths) != 2 || math.Abs(area(m.Paths[0])) != 12 || math.Abs(area(m.Paths[1])) != 2 {
			t.Fatal(m)
		}
	}
	if !reflect.DeepEqual(s.Marks[2].Paths[0], []Point{{10, 90}, {0, 90}}) || !reflect.DeepEqual(s.Marks[3].Paths[0], []Point{{360, 90}, {350, 90}}) {
		t.Fatal(s.Marks)
	}
}

func TestSceneBudget(t *testing.T) {
	var s Scene
	if err := s.charge(MaxScenePoints); err != nil {
		t.Fatal(err)
	}
	if err := s.charge(1); err == nil {
		t.Fatal("accepted excessive scene")
	}
}
