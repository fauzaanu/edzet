// Package geomaps imports local map data and builds disposable offline scenes.
package geomaps

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxBytes     = 8 << 20
	MaxFeatures  = 10000
	MaxPositions = 100000
	MaxParts     = 20000
	MaxRows      = 50000
)

type Attribution struct {
	Source  string `json:"source"`
	License string `json:"license"`
	Version string `json:"version"`
}

type Options struct {
	Attribution  Attribution
	IDProperty   string // Empty selects Feature.id.
	NameProperty string // Empty selects properties.name.
}

type Dataset struct {
	credit           Attribution
	features         []feature
	positions, parts int
}

type feature struct {
	id, name string
	shapes   []shape
}

type shape struct {
	kind  string
	paths [][]Point
}

// Point stores longitude/latitude internally and pixel coordinates in scenes.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func validText(s string, limit int) bool {
	return s != "" && len(s) <= limit && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.ContainsRune(s, utf8.RuneError)
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type object map[string]json.RawMessage

// Read only one object level at a time. Reject ambiguous duplicate members.
func fields(data []byte) (object, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("expected object")
	}
	m := object{}
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		if err != nil || !ok || len(k) > 256 || len(m) >= 256 || m[k] != nil {
			return nil, fmt.Errorf("invalid, duplicate or excessive object members")
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		m[k] = raw
	}
	return m, nil // Input was validated by json.Valid or decoded as RawMessage.
}

func each(ctx context.Context, data []byte, visit func(int, json.RawMessage) error) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('[') || !d.More() {
		return fmt.Errorf("expected nonempty array")
	}
	// Visitors consume each value synchronously, so reuse its backing array.
	var raw json.RawMessage
	for i := 0; d.More(); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := d.Decode(&raw); err != nil {
			return err
		}
		if err := visit(i, raw); err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	return nil
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// Import accepts a WGS84 FeatureCollection. It never resolves external references.
func Import(ctx context.Context, data []byte, o Options) (*Dataset, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > MaxBytes || !utf8.Valid(data) || !json.Valid(data) {
		return nil, fmt.Errorf("expected valid UTF-8 GeoJSON up to %d bytes", MaxBytes)
	}
	for _, s := range []string{o.Attribution.Source, o.Attribution.License, o.Attribution.Version} {
		if !validText(s, 1024) {
			return nil, fmt.Errorf("source, license and version required (1–1024 bytes each)")
		}
	}
	if o.NameProperty == "" {
		o.NameProperty = "name"
	}
	if !validText(o.NameProperty, 256) || (o.IDProperty != "" && !validText(o.IDProperty, 256)) {
		return nil, fmt.Errorf("invalid property selector")
	}
	root, err := fields(data)
	if err != nil {
		return nil, err
	}
	if str(root["type"]) != "FeatureCollection" || root["crs"] != nil {
		return nil, fmt.Errorf("expected WGS84 FeatureCollection without crs")
	}
	ds := &Dataset{credit: o.Attribution}
	err = each(ctx, root["features"], func(i int, raw json.RawMessage) error {
		if i >= MaxFeatures {
			return fmt.Errorf("split dataset at %d features", MaxFeatures)
		}
		f, err := fields(raw)
		if err != nil {
			return err
		}
		if str(f["type"]) != "Feature" || f["crs"] != nil {
			return fmt.Errorf("expected WGS84 Feature")
		}
		var props object
		if p := f["properties"]; p != nil && string(p) != "null" {
			props, err = fields(p)
			if err != nil {
				return err
			}
		}
		key := f["id"]
		if o.IDProperty != "" {
			key = props[o.IDProperty]
		}
		id := str(key)
		if n, e := strconv.ParseInt(string(key), 10, 64); e == nil {
			id = strconv.FormatInt(n, 10)
		}
		if !validText(id, 256) {
			return fmt.Errorf("expected stable string or integer ID")
		}
		item := feature{id: id}
		if name := props[o.NameProperty]; name != nil && string(name) != "null" {
			item.name = str(name)
			if !validText(item.name, 1024) {
				return fmt.Errorf("invalid display name")
			}
		}
		g, err := fields(f["geometry"])
		if err != nil {
			return err
		}
		if g["crs"] != nil {
			return fmt.Errorf("custom crs unsupported")
		}
		kind := str(g["type"])
		base, multi := strings.CutPrefix(kind, "Multi")
		add := func(_ int, c json.RawMessage) error {
			s := shape{kind: base}
			path := func(_ int, p json.RawMessage) error {
				line, err := ds.readPath(ctx, base, p)
				if err != nil {
					return err
				}
				s.paths = append(s.paths, line)
				return nil
			}
			switch base {
			case "Point", "LineString":
				if err := path(0, c); err != nil {
					return err
				}
			case "Polygon":
				if err := each(ctx, c, path); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unsupported geometry")
			}
			item.shapes = append(item.shapes, s)
			return nil
		}
		if multi {
			err = each(ctx, g["coordinates"], add)
		} else {
			err = add(0, g["coordinates"])
		}
		if err != nil {
			return err
		}
		ds.features = append(ds.features, item)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("features%w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ds, nil
}

func (ds *Dataset) readPath(ctx context.Context, base string, p json.RawMessage) ([]Point, error) {
	ds.parts++
	if ds.parts > MaxParts {
		return nil, fmt.Errorf("split dataset at %d paths", MaxParts)
	}
	var line []Point
	point := func(_ int, b json.RawMessage) error {
		ds.positions++
		if ds.positions > MaxPositions {
			return fmt.Errorf("simplify dataset to %d positions", MaxPositions)
		}
		// The enclosing JSON has already been validated. Parse the fixed-size
		// numeric tuple directly to avoid a decoder and heap objects per number.
		if len(b) > 256 || len(b) < 5 || b[0] != '[' || b[len(b)-1] != ']' {
			return fmt.Errorf("expected position array")
		}
		var a [3]float64
		n := 0
		for field := range bytes.SplitSeq(b[1:len(b)-1], []byte(",")) {
			if n == len(a) {
				return fmt.Errorf("too many position components")
			}
			value, err := strconv.ParseFloat(string(bytes.TrimSpace(field)), 64)
			if err != nil || !finite(value) {
				return fmt.Errorf("invalid position component")
			}
			a[n] = value
			n++
		}
		if n < 2 || math.Abs(a[0]) > 180 || math.Abs(a[1]) > 90 {
			return fmt.Errorf("expected longitude and latitude in bounds")
		}
		line = append(line, Point{a[0], a[1]})
		return nil
	}
	if base == "Point" {
		if err := point(0, p); err != nil {
			return nil, err
		}
	} else if err := each(ctx, p, point); err != nil {
		return nil, err
	}
	if base == "LineString" && len(line) < 2 {
		return nil, fmt.Errorf("line needs two positions")
	}
	if base == "Polygon" && (len(line) < 4 || line[0] != line[len(line)-1]) {
		return nil, fmt.Errorf("expected closed polygon ring with at least four positions")
	}
	return line, nil
}
