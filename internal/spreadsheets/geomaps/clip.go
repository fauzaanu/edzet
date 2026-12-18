package geomaps

import "math"

// Signed distance to each of the four inward-facing viewport planes.
func distance(p Point, side int, w, h float64) float64 {
	switch side {
	case 0:
		return p.X
	case 1:
		return w - p.X
	case 2:
		return p.Y
	default:
		return h - p.Y
	}
}

func crossing(a, b Point, side int, w, h float64) Point {
	d := distance(a, side, w, h)
	t := d / (d - distance(b, side, w, h))
	p := Point{a.X + t*(b.X-a.X), a.Y + t*(b.Y-a.Y)}
	switch side {
	case 0:
		p.X = 0
	case 1:
		p.X = w
	case 2:
		p.Y = 0
	case 3:
		p.Y = h
	}
	return p
}

func clipLine(line []Point, w, h float64) [][]Point {
	var result [][]Point
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		visible := true
		for side := range 4 {
			outsideA, outsideB := distance(a, side, w, h) < 0, distance(b, side, w, h) < 0
			if outsideA && outsideB {
				visible = false
				break
			}
			if outsideA {
				a = crossing(a, b, side, w, h)
			} else if outsideB {
				b = crossing(a, b, side, w, h)
			}
		}
		if !visible || a == b {
			continue
		}
		n := len(result)
		if n > 0 && result[n-1][len(result[n-1])-1] == a {
			result[n-1] = append(result[n-1], b)
		} else {
			result = append(result, []Point{a, b})
		}
	}
	return result
}

// Sutherland–Hodgman clipping. Render exterior and holes together with even-odd fill.
func clipRing(line []Point, w, h float64) []Point {
	line = line[:len(line)-1]
	for side := range 4 {
		if len(line) < 3 {
			return nil
		}
		out := make([]Point, 0, len(line)+2)
		a := line[len(line)-1]
		for _, b := range line {
			inside := distance(b, side, w, h) >= 0
			if (distance(a, side, w, h) >= 0) != inside {
				out = append(out, crossing(a, b, side, w, h))
			}
			if inside {
				out = append(out, b)
			}
			a = b
		}
		line = out
	}
	if len(line) < 3 {
		return nil
	}
	line = append(line, line[0])
	if area(line) == 0 {
		return nil
	}
	return line
}

// Translate before taking cross products to retain subpixel islands.
func area(line []Point) float64 {
	o := line[0]
	var a float64
	for i := 2; i < len(line); i++ {
		p, q := line[i-1], line[i]
		a += (p.X-o.X)*(q.Y-o.Y) - (p.Y-o.Y)*(q.X-o.X)
	}
	return a / 2
}

func simplifyRing(line []Point, tolerance float64) []Point {
	if tolerance == 0 || len(line) <= 4 {
		return line
	}
	reduced := simplify(line, tolerance)
	if len(reduced) < 4 || math.Signbit(area(reduced)) != math.Signbit(area(line)) || area(reduced) == 0 {
		return line
	}
	return reduced
}

// Douglas–Peucker with a depth cap. Keep unresolved spans verbatim to bound
// work on adversarial zigzags without increasing the requested error.
func simplify(line []Point, tolerance float64) []Point {
	if tolerance == 0 || len(line) <= 2 {
		return line
	}
	out := []Point{line[0]}
	var visit func([]Point, int)
	visit = func(path []Point, depth int) {
		if depth == 0 || len(path) <= 2 {
			out = append(out, path[1:]...)
			return
		}
		a, b := path[0], path[len(path)-1]
		dx, dy := b.X-a.X, b.Y-a.Y
		norm := dx*dx + dy*dy
		far, index := tolerance*tolerance, 0
		for i := 1; i < len(path)-1; i++ {
			x, y := path[i].X-a.X, path[i].Y-a.Y
			if norm > 0 {
				t := max(0, min(1, (x*dx+y*dy)/norm))
				x -= t * dx
				y -= t * dy
			}
			if d := x*x + y*y; d > far {
				far, index = d, i
			}
		}
		if index == 0 {
			out = append(out, b)
			return
		}
		visit(path[:index+1], depth-1)
		visit(path[index:], depth-1)
	}
	visit(line, 16)
	return out
}
