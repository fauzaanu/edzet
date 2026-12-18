package spreadsheets

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	MaxRadarSpokes = 64
	MaxRadarSeries = 12
)

func (p *ChartPreview) prepareRadar(c Chart) error {
	if c.Type != "radar" || c.Orientation == "rows" || len(p.Fields) < 2 || p.Fields[0].Role != "category" {
		return fmt.Errorf("radar needs a leading label column followed by numeric series")
	}
	switch c.Radar {
	case "", "plain", "markers", "filled":
	default:
		return fmt.Errorf("radar style must be plain, markers or filled")
	}
	if p.Rows < 3 || p.Rows > MaxRadarSpokes || p.Rows != len(p.labels) {
		return fmt.Errorf("radar needs 3 to %d spokes, including gaps", MaxRadarSpokes)
	}
	if len(p.columns) < 1 || len(p.columns) > MaxRadarSeries {
		return fmt.Errorf("radar needs 1 to %d series", MaxRadarSeries)
	}
	if c.Radar == "filled" && p.Included < p.Rows*len(p.columns) {
		p.Warnings = append(p.Warnings, "Radar series with missing values are drawn without a fill.")
	}
	return nil
}

// Share one linear domain across all series. Keep zero halfway out for
// signed data, and leave space inside the first ring for distinct minima.
func radarScale(columns []chartColumn) ResolvedChartScale {
	var magnitude float64
	signed := false
	for _, col := range columns {
		for i, v := range col.values {
			if col.gaps[i] == "" {
				signed = signed || v < 0
				magnitude = max(magnitude, math.Abs(v))
			}
		}
	}
	if magnitude == 0 {
		magnitude = 1
	}
	scale := ResolvedChartScale{Max: magnitude}
	if signed {
		scale.Min = -magnitude
	}
	for i := range 5 {
		f := float64(i) / 4
		if signed {
			f = 2*f - 1
		}
		scale.Ticks = append(scale.Ticks, f*magnitude)
	}
	return scale
}

func radarPoint(i, n int, radius float64) (float64, float64) {
	sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
	return 420 + radius*sin, 261 - radius*cos
}

// Start after a gap so the last and first spokes remain connected when
// both are present. Closing or filling any incomplete shape invents data.
func radarPath(points []string) (string, bool) {
	gap := slices.Index(points, "")
	if gap < 0 {
		return "M" + strings.Join(points, " L") + " Z", true
	}
	var path strings.Builder
	command := "M"
	for offset := 1; offset < len(points); offset++ {
		point := points[(gap+offset)%len(points)]
		if point == "" {
			command = "M"
			continue
		}
		path.WriteString(command)
		path.WriteString(point)
		command = " L"
	}
	return path.String(), false
}
