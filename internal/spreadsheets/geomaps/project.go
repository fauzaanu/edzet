package geomaps

import (
	"context"
	"fmt"
	"math"
)

const (
	Equirectangular = "equirectangular"
	Mercator        = "mercator"
	MaxScenePoints  = 200000
	MaxMarks        = 40000
)

type View struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Longitude  float64 `json:"longitude"`
	Latitude   float64 `json:"latitude"`
	Zoom       float64 `json:"zoom"`
	Projection string  `json:"projection"`
	Tolerance  float64 `json:"tolerance"`
}

type Mark struct {
	Feature int       `json:"feature"`
	Part    int       `json:"part"`
	Kind    string    `json:"kind"`
	Paths   [][]Point `json:"paths"`
	Tiny    bool      `json:"tiny,omitempty"`
}

type Scene struct {
	Attribution     Attribution `json:"attribution"`
	View            View        `json:"view"`
	SourcePositions int         `json:"sourcePositions"`
	OutputPositions int         `json:"outputPositions"`
	Marks           []Mark      `json:"marks"`
}

func (v View) north(lat float64) float64 {
	if v.Projection == Mercator {
		lat = max(-85.0511287798066, min(85.0511287798066, lat))
		return max(-180, min(180, math.Asinh(math.Tan(lat*math.Pi/180))*180/math.Pi))
	}
	return lat
}

// Project recomputes from immutable coordinates. Wrap copies retain source indices.
func (ds *Dataset) Project(ctx context.Context, v View) (Scene, error) {
	if v.Projection == "" {
		v.Projection = Equirectangular
	}
	if v.Width < 1 || v.Width > 16384 || v.Height < 1 || v.Height > 16384 ||
		!(v.Zoom >= 0 && v.Zoom <= 22 && v.Tolerance >= 0 && v.Tolerance <= 8 && math.Abs(v.Longitude) <= 180 && math.Abs(v.Latitude) <= 90) ||
		(v.Projection != Equirectangular && v.Projection != Mercator) {
		return Scene{}, fmt.Errorf("invalid viewport or projection")
	}
	scene := Scene{Attribution: ds.credit, View: v, SourcePositions: ds.positions}
	world := float64(v.Width) * math.Exp2(v.Zoom)

	width, height := float64(v.Width), float64(v.Height)
	for i, f := range ds.features {
		for j, s := range f.shapes {
			if err := ctx.Err(); err != nil {
				return Scene{}, err
			}
			paths, left, right, err := v.projectPaths(ctx, s, world)
			if err != nil {
				return Scene{}, fmt.Errorf("feature %d: %w", i, err)
			}
			for copyIndex := math.Ceil(-right / world); copyIndex <= math.Floor((width-left)/world); copyIndex++ {
				offset := copyIndex * world
				if s.kind == "Point" && width == world && left+offset == width {
					continue
				}
				mark := Mark{Feature: i, Part: j, Kind: s.kind}
				for k, path := range paths {
					shifted := make([]Point, len(path))
					for n, p := range path {
						shifted[n] = Point{p.X + offset, p.Y}
					}
					switch s.kind {
					case "Point":
						if shifted[0].Y >= 0 && shifted[0].Y <= height {
							mark.Paths = [][]Point{shifted}
						}
					case "LineString":
						for _, segment := range clipLine(shifted, width, height) {
							mark.Paths = append(mark.Paths, simplify(segment, v.Tolerance))
						}
					case "Polygon":
						ring := clipRing(shifted, width, height)
						if len(ring) > 0 {
							if k == 0 {
								mark.Tiny = small(shifted)
							}
							mark.Paths = append(mark.Paths, simplifyRing(ring, v.Tolerance))
						}
					}
					if len(mark.Paths) == 0 {
						break
					}
				}
				if len(mark.Paths) == 0 {
					continue
				}
				if len(scene.Marks) >= MaxMarks {
					return Scene{}, fmt.Errorf("reduce scene to %d marks", MaxMarks)
				}
				for _, path := range mark.Paths {
					if err := scene.charge(len(path)); err != nil {
						return Scene{}, err
					}
				}
				scene.Marks = append(scene.Marks, mark)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Scene{}, err
	}
	return scene, nil
}

func (s *Scene) charge(n int) error {
	s.OutputPositions += n
	if s.OutputPositions > MaxScenePoints {
		return fmt.Errorf("reduce visible geometry to %d points", MaxScenePoints)
	}
	return nil
}

func (v View) projectPaths(ctx context.Context, s shape, world float64) ([][]Point, float64, float64, error) {
	scale := world / 360
	center := v.north(v.Latitude)
	width, height := float64(v.Width), float64(v.Height)
	paths := make([][]Point, len(s.paths))
	var left, right float64
	for k, path := range s.paths {
		line := make([]Point, len(path))
		anchor := v.Longitude
		if k > 0 {
			anchor = v.Longitude + ((left+right)/2-width/2)/scale
		}
		shift := 360 * math.Round((anchor-path[0].X)/360)
		for n, p := range path {
			if n%1024 == 0 && ctx.Err() != nil {
				return nil, 0, 0, ctx.Err()
			}
			// Take the shorter arc. Keep the input direction on a half turn.
			if n > 0 {
				delta := p.X - path[n-1].X
				if delta > 180 {
					shift -= 360
				} else if delta < -180 {
					shift += 360
				}
			}
			lon := p.X + shift
			x := width/2 + (lon-v.Longitude)*scale
			line[n] = Point{x, height/2 + (center-v.north(p.Y))*scale}
			if k == 0 {
				if n == 0 {
					left, right = x, x
				}
				left, right = min(left, x), max(right, x)
			}
		}
		if s.kind == "Polygon" && math.Abs(line[0].X-line[len(line)-1].X) > world/2 {
			return nil, 0, 0, fmt.Errorf("split pole-winding rings before projection")
		}
		if s.kind == "Polygon" {
			line[len(line)-1] = line[0]
			if area(line) == 0 {
				return nil, 0, 0, fmt.Errorf("ring collapses under %s projection", v.Projection)
			}
		}
		paths[k] = line
	}
	if right-left > world+1e-6 {
		return nil, 0, 0, fmt.Errorf("split paths spanning more than one world")
	}
	return paths, left, right, nil
}

func small(line []Point) bool {
	lo, hi := line[0], line[0]
	for _, p := range line {
		lo.X, lo.Y = min(lo.X, p.X), min(lo.Y, p.Y)
		hi.X, hi.Y = max(hi.X, p.X), max(hi.Y, p.Y)
	}
	return hi.X-lo.X < 1 && hi.Y-lo.Y < 1
}
