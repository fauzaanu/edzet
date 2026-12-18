package pivotengine

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"
)

type path [4]string

func (p path) prefix(n int) path { clear(p[n:]); return p }
func (p path) depth() int {
	for i, label := range p {
		if label == "" {
			return i
		}
	}
	return len(p)
}
func (p path) labels() []string    { n := p.depth(); return p[:n:n] }
func (p path) leaf(depth int) bool { n := p.depth(); return n == depth || n > 0 && p[n-1] == Other }

type dimension struct {
	name, bin string
	column    Column
	labels    map[Value]string
}

type axis []dimension

func newAxis(names []string, s Spec, d Source) axis {
	a := make(axis, len(names))
	for i, k := range names {
		a[i] = dimension{k, s.DateBins[k], d.Fields[k], make(map[Value]string)}
	}
	return a
}

var epoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

func label(v Value, bin string) (string, error) {
	if bin != "" {
		if v.Kind != Number || !(v.Num >= 2 && v.Num < 2958466) {
			return "", fmt.Errorf("%s bin requires a date in 1900–9999", bin)
		}
		date := epoch.AddDate(0, 0, int(v.Num))
		switch bin {
		case "year":
			return date.Format("2006"), nil
		case "quarter":
			return fmt.Sprintf("%04d-Q%d", date.Year(), (date.Month()-1)/3+1), nil
		case "month":
			return date.Format("2006-01"), nil
		case "week":
			year, week := date.ISOWeek()
			return fmt.Sprintf("%04d-W%02d", year, week), nil
		case "day":
			return date.Format("2006-01-02"), nil
		}
	}
	switch v.Kind {
	case Number:
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			return "", fmt.Errorf("nonfinite pivot dimension")
		}
		if v.Num == 0 {
			return "number:0", nil
		}
		return "number:" + strconv.FormatFloat(v.Num, 'g', -1, 64), nil
	case Empty:
		return "empty:", nil
	case Bool:
		if v.Bool {
			return "boolean:TRUE", nil
		}
		return "boolean:FALSE", nil
	case Text, Error:
		prefix := "text:"
		if v.Kind == Error {
			prefix = "error:"
		}
		if len(v.Text) > 256-len(prefix) || !utf8.ValidString(v.Text) {
			return "", fmt.Errorf("pivot grouping label must fit in 256 UTF-8 bytes")
		}
		return prefix + v.Text, nil
	}
	return "", fmt.Errorf("unknown cell type")
}

func (a axis) key(i, id int) (path, error) {
	var p path
	for j, d := range a {
		v := d.column.At(i)
		if l, ok := d.labels[v]; ok {
			p[j] = l
			continue
		}
		l, err := label(v, d.bin)
		if err != nil {
			return p, fmt.Errorf("%s%d: %w", d.name, id, err)
		}
		if len(d.labels) < 1024 {
			d.labels[v] = l
		}
		p[j] = l
	}
	return p, nil
}

type order map[path]int

func (o order) record(p path) {
	for j := 1; j <= p.depth(); j++ {
		k := p.prefix(j)
		if _, ok := o[k]; !ok {
			o[k] = len(o)
		}
	}
}

// Keep branches contiguous with their subtotal after all children.
func (o order) compare(a, b path) int {
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		if a[i] == "" {
			return 1
		}
		if b[i] == "" {
			return -1
		}
		return cmp.Compare(o[a.prefix(i+1)], o[b.prefix(i+1)])
	}
	return 0
}

func sizeError() error {
	return fmt.Errorf("pivot exceeds %d results, reduce dimensions, measures or top selection", ResultLimit)
}

type rank struct {
	key   path
	stat  stat
	score float64
	valid bool
}

type ranking struct {
	ids     []uint32
	entries []*rank
	order   order
}

func rankRows(ctx context.Context, s Spec, d Source, first field, limit int) (ranking, error) {
	a := newAxis(s.Groups, s, d)
	// A single-level ranking can hold up to 100k keys. Avoid storing
	// three empty strings per key and hashing every empty level.
	single := map[string]int{}
	index := map[path]int{}
	ranked := s.Top > 0 || s.Sort != "source"
	r := ranking{ids: make([]uint32, d.Rows), order: order{}}
	// Allocate stable blocks so appending a new key never copies all stats.
	var block []rank
	bytesLeft := 16 << 20
	for i := range d.Rows {
		if i%256 == 0 && ctx.Err() != nil {
			return ranking{}, ctx.Err()
		}
		id := d.id(i)
		if id < 1 || i > 0 && id <= d.id(i-1) {
			return ranking{}, fmt.Errorf("source row IDs must be positive and strictly increasing")
		}
		p, err := a.key(i, id)
		if err != nil {
			return ranking{}, err
		}
		var j int
		var ok bool
		if len(a) == 1 {
			j, ok = single[p[0]]
		} else {
			j, ok = index[p]
		}
		if !ok {
			j = len(r.entries)
			if j >= limit && (s.Top == 0 || s.Top >= limit) {
				return ranking{}, sizeError()
			}
			for _, label := range p {
				bytesLeft -= len(label)
			}
			if j >= maxRanks || bytesLeft < 0 {
				return ranking{}, fmt.Errorf("pivot ranking exceeds group or label budget, filter or bin the row keys")
			}
			if len(a) == 1 {
				single[p[0]] = j
			} else {
				index[p] = j
			}
			if len(block) == 0 {
				block = make([]rank, min(256, d.Rows-j))
			}
			block[0].key = p
			r.entries = append(r.entries, &block[0])
			block = block[1:]
		}
		r.ids[i] = uint32(j)
		if ranked {
			x, reason := first.number(i)
			r.entries[j].stat.add(x, reason == "")
		}
	}
	list := make([]int, len(r.entries))
	for i := range list {
		list[i] = i
		if ranked {
			e := r.entries[i]
			score, status := e.stat.estimate(s.Measures[0])
			if status != "ok" && status != "insufficient" {
				return ranking{}, fmt.Errorf("pivot ranking %s, choose a different first measure", status)
			}
			e.score, e.valid = score, status == "ok"
		}
	}
	byScore := func(ascending bool) func(int, int) int {
		return func(i, j int) int {
			a, b := r.entries[i], r.entries[j]
			if a.valid != b.valid {
				if a.valid {
					return -1
				}
				return 1
			}
			if a.score == b.score {
				return cmp.Compare(i, j)
			}
			if ascending {
				return cmp.Compare(a.score, b.score)
			}
			return cmp.Compare(b.score, a.score)
		}
	}
	if ranked {
		slices.SortFunc(list, byScore(s.Top == 0 && s.Sort == "ascending"))
	}
	if err := ctx.Err(); err != nil {
		return ranking{}, err
	}
	keep := len(list)
	if s.Top > 0 {
		keep = min(keep, s.Top)
		switch s.Sort {
		case "source":
			slices.Sort(list[:keep])
		case "ascending":
			slices.SortFunc(list[:keep], byScore(true))
		}
	}
	for _, i := range list[:keep] {
		r.order.record(r.entries[i].key)
	}
	// Every discarded leaf goes under its deepest retained ancestor.
	for j, i := range list[keep:] {
		if j%256 == 0 && ctx.Err() != nil {
			return ranking{}, ctx.Err()
		}
		p := r.entries[i].key
		depth := len(s.Groups) - 1
		for depth > 0 {
			if _, ok := r.order[p.prefix(depth)]; ok {
				break
			}
			depth--
		}
		p = p.prefix(depth)
		p[depth] = Other
		r.entries[i].key = p
		if _, exists := r.order[p]; !exists {
			r.order.record(p)
		}
	}
	return r, nil
}
