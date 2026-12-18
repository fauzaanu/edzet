// Package forecast provides deterministic offline forecasts for Edzet spreadsheets.
package forecast

import (
	"context"
	"fmt"
	"math"
	"time"
)

const (
	Engine     = "edzet-forecast/1"
	MaxPeriods = 100000
	MaxHorizon = 365
	MaxOrigins = 512
	MaxLag     = 256
)

type Grain string

const (
	Hour    Grain = "hour"
	Day     Grain = "day"
	Week    Grain = "week"
	Month   Grain = "month"
	Quarter Grain = "quarter"
	Year    Grain = "year"
)

type DuplicatePolicy string

const (
	RejectDuplicates DuplicatePolicy = "reject"
	Average          DuplicatePolicy = "mean"
	Sum              DuplicatePolicy = "sum"
)

type GapPolicy string

const (
	RejectGaps GapPolicy = "reject"
	Carry      GapPolicy = "carry"
)

type Calendar struct {
	Grain      Grain           `json:"grain"`
	Duplicates DuplicatePolicy `json:"duplicates"`
	Gaps       GapPolicy       `json:"gaps"`
}

// Observation dates are UTC bucket starts in ascending order. Missing is
// explicit so a real zero remains an observation.
type Observation struct {
	Time    time.Time `json:"time"`
	Row     int       `json:"row"`
	Value   float64   `json:"value"`
	Missing bool      `json:"missing"`
}

type Period struct {
	Time        time.Time `json:"time"`
	Rows        []int     `json:"rows,omitempty"`
	MissingRows []int     `json:"missingRows,omitempty"`
	Value       float64   `json:"value"`
	Imputed     bool      `json:"imputed"`
}

func (g Grain) next(t time.Time) time.Time {
	switch g {
	case Hour:
		return t.Add(time.Hour)
	case Day:
		return t.AddDate(0, 0, 1)
	case Week:
		return t.AddDate(0, 0, 7)
	case Month:
		return t.AddDate(0, 1, 0)
	case Quarter:
		return t.AddDate(0, 3, 0)
	default:
		return t.AddDate(1, 0, 0)
	}
}

func (g Grain) aligned(t time.Time) bool {
	if t.Year() < 1 || t.Year() > 9999 || t.Minute() != 0 || t.Second() != 0 || t.Nanosecond() != 0 || (g != Hour && t.Hour() != 0) {
		return false
	}
	switch g {
	case Hour, Day:
		return true
	case Week:
		return t.Weekday() == time.Monday
	case Month:
		return t.Day() == 1
	case Quarter:
		return t.Day() == 1 && (t.Month()-1)%3 == 0
	case Year:
		return t.YearDay() == 1
	}
	return false
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// Prepare applies only prefix-invariant transformations. A carried value
// can never come from a future fold. No missing target becomes ground truth.
func Prepare(ctx context.Context, in []Observation, c Calendar) ([]Period, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(in) == 0 || len(in) > MaxPeriods {
		return nil, fmt.Errorf("provide 1..%d rows", MaxPeriods)
	}
	if c.Duplicates != RejectDuplicates && c.Duplicates != Average && c.Duplicates != Sum {
		return nil, fmt.Errorf("choose duplicate policy reject, mean or sum")
	}
	if c.Gaps != RejectGaps && c.Gaps != Carry {
		return nil, fmt.Errorf("choose gap policy reject or carry")
	}
	out := make([]Period, 0, len(in))
	add := func(p Period) error {
		if len(out) >= MaxPeriods {
			return fmt.Errorf("reduce expanded calendar to %d periods", MaxPeriods)
		}
		if len(p.Rows) == 0 {
			if len(out) == 0 || c.Gaps != Carry {
				return fmt.Errorf("missing %s at %s cannot be filled", c.Grain, p.Time)
			}
			p.Imputed = true
			p.Value = out[len(out)-1].Value
		}
		out = append(out, p)
		return nil
	}
	for i := 0; i < len(in); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t := in[i].Time.UTC()
		if !c.Grain.aligned(t) {
			return nil, fmt.Errorf("row %d requires a valid UTC grain and aligned bucket start", in[i].Row)
		}
		if len(out) > 0 {
			last := out[len(out)-1].Time
			if !t.After(last) {
				return nil, fmt.Errorf("sort timestamps before row %d", in[i].Row)
			}
			for u := c.Grain.next(last); u.Before(t); u = c.Grain.next(u) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if err := add(Period{Time: u}); err != nil {
					return nil, err
				}
			}
		}
		p := Period{Time: t}
		var correction float64
		start := i
		for i < len(in) && in[i].Time.Equal(t) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			r := in[i]
			if i > start && c.Duplicates == RejectDuplicates {
				return nil, fmt.Errorf("duplicate time at rows %d and %d", in[start].Row, r.Row)
			}
			i++
			if r.Missing {
				p.MissingRows = append(p.MissingRows, r.Row)
				continue
			}
			if !finite(r.Value) {
				return nil, fmt.Errorf("nonfinite value at row %d", r.Row)
			}
			p.Rows = append(p.Rows, r.Row)
			x := r.Value - correction
			sum := p.Value + x
			correction = (sum - p.Value) - x
			p.Value = sum
		}
		if c.Duplicates == Average && len(p.Rows) > 0 {
			p.Value /= float64(len(p.Rows))
		}
		if !finite(p.Value) {
			return nil, fmt.Errorf("aggregation overflow at %s, rescale input", t)
		}
		if err := add(p); err != nil {
			return nil, err
		}
	}
	return out, nil
}
