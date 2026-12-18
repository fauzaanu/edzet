package spreadsheets

import (
	"fmt"
	"math"
	"strconv"
)

// Nil limits and crossing are automatic. A zero LogBase selects a linear axis.
type ChartScale struct {
	Min      *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max      *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	LogBase  float64  `json:"logBase,omitempty" yaml:"logBase,omitempty"`
	Crossing *float64 `json:"crossing,omitempty" yaml:"crossing,omitempty"`
	Format   string   `json:"format,omitempty" yaml:"format,omitempty"`
	Decimals *int     `json:"decimals,omitempty" yaml:"decimals,omitempty"`
	Grid     string   `json:"grid,omitempty" yaml:"grid,omitempty"`
}

type ResolvedChartScale struct {
	Min      float64   `json:"min"`
	Max      float64   `json:"max"`
	LogBase  float64   `json:"logBase,omitempty"`
	Crossing float64   `json:"crossing"`
	Ticks    []float64 `json:"ticks"`
	Labels   []string  `json:"labels"`
	Grid     bool      `json:"grid"`
	format   string
	decimals int
}

func (s *ChartScale) Validate(kind, stacking string) error {
	if s == nil {
		return nil
	}
	switch kind {
	case "line", "area", "column", "horizontal":
	default:
		return fmt.Errorf("chart.scale requires a line, area, column or horizontal chart")
	}
	if stacking != "" && stacking != "grouped" {
		return fmt.Errorf("chart.scale requires unstacked values")
	}
	if s.LogBase != 0 {
		if kind != "line" {
			return fmt.Errorf("chart.scale.logBase requires a line chart")
		}
		if !(s.LogBase >= 2 && s.LogBase <= 1000) {
			return fmt.Errorf("chart.scale.logBase must be between 2 and 1000")
		}
	}
	for _, v := range []*float64{s.Min, s.Max, s.Crossing} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return fmt.Errorf("chart.scale limits and crossing must be finite")
		}
		if v != nil && s.LogBase != 0 && *v <= 0 {
			return fmt.Errorf("chart.scale logarithmic limits and crossing must be positive")
		}
	}
	if s.Min != nil && s.Max != nil && *s.Min >= *s.Max {
		return fmt.Errorf("chart.scale.min must be less than max")
	}
	if kind != "line" && (s.Min != nil && *s.Min > 0 || s.Max != nil && *s.Max < 0 || s.Crossing != nil && *s.Crossing != 0) {
		return fmt.Errorf("chart.scale must retain a zero baseline for filled marks")
	}
	if s.Crossing != nil && (s.Min != nil && *s.Crossing < *s.Min || s.Max != nil && *s.Crossing > *s.Max) {
		return fmt.Errorf("chart.scale.crossing must be inside the axis bounds")
	}
	switch s.Format {
	case "", "number", "percent", "currency", "scientific":
	default:
		return fmt.Errorf("chart.scale.format must be number, percent, currency or scientific")
	}
	if s.Decimals != nil && (*s.Decimals < 0 || *s.Decimals > 6) {
		return fmt.Errorf("chart.scale.decimals must be between 0 and 6")
	}
	switch s.Grid {
	case "", "auto", "on", "off":
	default:
		return fmt.Errorf("chart.scale.grid must be auto, on or off")
	}
	return nil
}

// Resolve runs against the original observations, before any SVG positioning.
// A bounded or logarithmic scale must never silently hide a real observation.
func (s *ChartScale) Resolve(kind, stacking string, p *ChartPreview) (*ResolvedChartScale, error) {
	if s == nil {
		return nil, nil
	}
	if err := s.Validate(kind, stacking); err != nil {
		return nil, err
	}
	if p == nil || p.Min == nil || p.Max == nil {
		return nil, fmt.Errorf("chart.scale needs numeric values")
	}
	for _, c := range p.columns {
		for i, v := range c.values {
			if c.gaps[i] != "" {
				continue
			}
			if s.LogBase != 0 && v <= 0 {
				return nil, fmt.Errorf("%s: logarithmic scale requires positive values", p.sourceCell(p.firstRow+i, c.col))
			}
			if s.Min != nil && v < *s.Min || s.Max != nil && v > *s.Max {
				return nil, fmt.Errorf("%s: chart.scale bounds would hide a value", p.sourceCell(p.firstRow+i, c.col))
			}
		}
	}
	lo, hi := *p.Min, *p.Max
	if s.LogBase == 0 {
		lo, hi = min(0, lo), max(0, hi)
	} else if lo <= 0 {
		return nil, fmt.Errorf("logarithmic scale requires positive values")
	}
	if s.Min != nil {
		lo = *s.Min
	}
	if s.Max != nil {
		hi = *s.Max
	}
	if lo > *p.Min || hi < *p.Max {
		return nil, fmt.Errorf("chart.scale bounds would hide a value")
	}
	// Expand only an automatic endpoint for a constant series. At floating
	// point extremes only one direction may be representable.
	if lo == hi {
		if s.LogBase != 0 {
			if s.Max == nil && !math.IsInf(hi*s.LogBase, 0) {
				hi *= s.LogBase
			} else if s.Min == nil {
				lo /= s.LogBase
			}
		} else if s.Max == nil {
			hi += max(1, math.Abs(hi)*0.1)
		} else if s.Min == nil {
			lo -= max(1, math.Abs(lo)*0.1)
		}
	}
	if !(lo < hi) || math.IsInf(lo, 0) || math.IsInf(hi, 0) || s.LogBase != 0 && lo <= 0 {
		return nil, fmt.Errorf("chart.scale has no representable span, adjust the limits")
	}
	a := &ResolvedChartScale{Min: lo, Max: hi, LogBase: s.LogBase, Grid: s.Grid != "off", format: s.Format, decimals: 2}
	if s.Decimals != nil {
		a.decimals = *s.Decimals
		if a.format == "" {
			a.format = "number"
		}
	}
	if s.LogBase == 0 && s.Min == nil && s.Max == nil {
		a.Ticks = chartTicks(lo, hi)
		a.Min, a.Max = min(lo, a.Ticks[0]), max(hi, a.Ticks[len(a.Ticks)-1])
	} else {
		a.Ticks = a.boundedTicks()
	}
	a.Crossing = min(a.Max, max(a.Min, 0))
	if s.Crossing != nil {
		a.Crossing = *s.Crossing
		if a.Crossing < a.Min || a.Crossing > a.Max {
			return nil, fmt.Errorf("chart.scale.crossing must be inside the axis bounds")
		}
	}
	zero := a.Label(0)
	for i, tick := range a.Ticks {
		if a.format == "percent" && math.IsInf(tick*100, 0) {
			return nil, fmt.Errorf("chart.scale percent conversion overflows, use scientific format")
		}
		label := a.Label(tick)
		if len(label) > 16 {
			return nil, fmt.Errorf("chart.scale tick label is too long, reduce decimals or use scientific format")
		}
		if i > 0 && label == a.Labels[i-1] {
			return nil, fmt.Errorf("chart.scale tick labels coincide, increase decimals or change the format")
		}
		if tick != 0 && label == zero {
			return nil, fmt.Errorf("chart.scale nonzero tick rounds to zero, increase decimals or use scientific format")
		}
		a.Labels = append(a.Labels, label)
	}
	return a, nil
}

// Position maps the domain to [0,1]. Use local differences on narrow domains
// and normalize opposite signs before subtracting if their span overflows.
func (a *ResolvedChartScale) Position(v float64) float64 {
	if v == a.Min {
		return 0
	}
	if v == a.Max {
		return 1
	}
	if a.LogBase != 0 {
		return scaleLogRatio(v, a.Min) / scaleLogRatio(a.Max, a.Min)
	}
	if math.IsInf(a.Max-a.Min, 0) {
		return (v/2 - a.Min/2) / (a.Max/2 - a.Min/2)
	}
	return (v - a.Min) / (a.Max - a.Min)
}

func scaleLogRatio(v, lo float64) float64 {
	if v == lo {
		return 0
	}
	if v > lo && v-lo <= lo {
		return math.Log1p((v - lo) / lo)
	}
	// Separate mantissa and exponent so subnormal bounds (e.g. 5e-324) produce
	// identical results across amd64 and arm64 without losing precision.
	fv, ev := math.Frexp(v)
	fl, el := math.Frexp(lo)
	return math.Log(fv/fl) + float64(ev-el)*math.Ln2
}

func (a *ResolvedChartScale) boundedTicks() []float64 {
	ticks := []float64{a.Min}
	if a.LogBase == 0 {
		for i := 1; i < 5; i++ {
			f := float64(i) / 5
			v := a.Min + f*(a.Max-a.Min)
			if math.IsInf(a.Max-a.Min, 0) {
				v = (1-f)*a.Min + f*a.Max
			}
			if v > ticks[len(ticks)-1] && v < a.Max {
				ticks = append(ticks, v)
			}
		}
	} else {
		// Iterate integer powers, never repeatedly multiply a rounded tick.
		// At base 2 the entire float64 domain spans at most 2098 powers.
		base := math.Log(a.LogBase)
		start := int(math.Floor(math.Log(a.Min) / base))
		end := int(math.Ceil(math.Log(a.Max) / base))
		last := 0.
		for n := start; n <= end; n++ {
			v := math.Pow(a.LogBase, float64(n))
			if v > a.Min && v < a.Max {
				pos := a.Position(v)
				if pos-last >= .12 && pos <= .88 {
					ticks = append(ticks, v)
					last = pos
				}
			}
		}
	}
	return append(ticks, a.Max)
}

func (a *ResolvedChartScale) Label(v float64) string {
	if v == 0 {
		v = 0 // discard negative zero
	}
	switch a.format {
	case "":
		return strconv.FormatFloat(v, 'g', 6, 64)
	case "scientific":
		return strconv.FormatFloat(v, 'e', a.decimals, 64)
	default:
		return formatNumberValue(v, Style{Format: a.format, Decimals: &a.decimals})
	}
}
