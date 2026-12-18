package spreadsheets

// DistributionOptions stores the user's bin or box convention, never
// materialized observations, fitted edges or derived outlier coordinates.
type DistributionOptions struct {
	Bins         int       `json:"bins,omitempty" yaml:"bins,omitempty"`
	Width        float64   `json:"width,omitempty" yaml:"width,omitempty"`
	Edges        []float64 `json:"edges,omitempty" yaml:"edges,omitempty"`
	Underflow    *float64  `json:"underflow,omitempty" yaml:"underflow,omitempty"`
	Overflow     *float64  `json:"overflow,omitempty" yaml:"overflow,omitempty"`
	Binning      string    `json:"binning,omitempty" yaml:"binning,omitempty"`
	Quartiles    string    `json:"quartiles,omitempty" yaml:"quartiles,omitempty"`
	HideOutliers bool      `json:"hideOutliers,omitempty" yaml:"hideOutliers,omitempty"`
	ShowMean     bool      `json:"showMean,omitempty" yaml:"showMean,omitempty"`
	MeanLine     bool      `json:"meanLine,omitempty" yaml:"meanLine,omitempty"`
}

type DistributionProfile struct {
	Bins      []DistributionBin `json:"bins,omitempty"`
	Boxes     []DistributionBox `json:"boxes,omitempty"`
	Binning   string            `json:"binning,omitempty"`
	Quartiles string            `json:"quartiles,omitempty"`
}
type DistributionBin struct {
	Lower      *float64 `json:"lower,omitempty"`
	Upper      *float64 `json:"upper,omitempty"`
	Label      string   `json:"label"`
	Count      int      `json:"count"`
	Share      float64  `json:"share"`
	Cumulative float64  `json:"cumulative"`
}

// DistributionBox has a stable shape for the bridge. At Count == 0 only
// Column, Count and Missing are meaningful. Skip its box and numeric labels.
type DistributionBox struct {
	Column   string  `json:"column"`
	Count    int     `json:"count"`
	Missing  int     `json:"missing"`
	Min      float64 `json:"min"`
	Max      float64 `json:"max"`
	Low      float64 `json:"low"`
	High     float64 `json:"high"`
	Q1       float64 `json:"q1"`
	Median   float64 `json:"median"`
	Q3       float64 `json:"q3"`
	Mean     float64 `json:"mean"`
	Outliers int     `json:"outliers"`
}
type distributionData struct {
	refs     [][]Cell
	outliers [][]distributionPoint
}
type distributionPoint struct {
	value float64
	cell  Cell
}
