package spreadsheets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"edzet/internal/spreadsheets/geomaps"
)

// MaxMapPageBytes keeps every encoded map scene page strictly below
// MaxChartPageBytes (248 KiB) and app.maxChartResponse (224 KiB).
const (
	MaxMapPageBytes      = 220 << 10
	defaultMapWidth      = 720
	defaultMapHeight     = 420
	defaultClusterRadius = 12.0
	maxClusterRadius     = 128.0
	maxMapCategories     = 32
	maxClusterRefs       = 32
	maxMarkChunkPoints   = 1500
	maxMapDatasetEntries = 16
	maxMapDatasetBytes   = 32 << 20
)

// MapAssetLoader reads an authorized project-relative local GeoJSON asset
// without giving internal/spreadsheets direct filesystem access.
type MapAssetLoader func(ctx context.Context, assetPath string) ([]byte, error)

type mapAssetLoaderKey struct{}

// WithMapAssetLoader attaches a workspace-confined GeoJSON loader to ctx.
func WithMapAssetLoader(ctx context.Context, loader MapAssetLoader) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, mapAssetLoaderKey{}, loader)
}

func mapAssetLoaderFromContext(ctx context.Context) MapAssetLoader {
	if ctx == nil {
		return nil
	}
	loader, _ := ctx.Value(mapAssetLoaderKey{}).(MapAssetLoader)
	return loader
}

// MapOptions configures offline geometry, column role bindings, camera view,
// and styling for geomap, markermap, and arcmap charts.
type MapOptions struct {
	// Offline geometry source. Preset and AssetPath are mutually exclusive.
	Preset         string `json:"preset,omitempty" yaml:"preset,omitempty"`
	AssetPath      string `json:"assetPath,omitempty" yaml:"assetPath,omitempty"`
	AssetHash      string `json:"assetHash,omitempty" yaml:"assetHash,omitempty"`
	DatasetVersion string `json:"datasetVersion,omitempty" yaml:"datasetVersion,omitempty"`
	Attribution    string `json:"attribution,omitempty" yaml:"attribution,omitempty"`
	License        string `json:"license,omitempty" yaml:"license,omitempty"`
	Source         string `json:"source,omitempty" yaml:"source,omitempty"`
	IDProperty     string `json:"idProperty,omitempty" yaml:"idProperty,omitempty"`
	NameProperty   string `json:"nameProperty,omitempty" yaml:"nameProperty,omitempty"`

	// Role bindings (uppercase column letters inside chart.range).
	Key      string `json:"key,omitempty" yaml:"key,omitempty"`
	Value    string `json:"value,omitempty" yaml:"value,omitempty"`
	Category string `json:"category,omitempty" yaml:"category,omitempty"`
	Label    string `json:"label,omitempty" yaml:"label,omitempty"`
	Lat      string `json:"lat,omitempty" yaml:"lat,omitempty"`
	Lon      string `json:"lon,omitempty" yaml:"lon,omitempty"`
	Size     string `json:"size,omitempty" yaml:"size,omitempty"`
	FromKey  string `json:"fromKey,omitempty" yaml:"fromKey,omitempty"`
	ToKey    string `json:"toKey,omitempty" yaml:"toKey,omitempty"`
	FromLat  string `json:"fromLat,omitempty" yaml:"fromLat,omitempty"`
	FromLon  string `json:"fromLon,omitempty" yaml:"fromLon,omitempty"`
	ToLat    string `json:"toLat,omitempty" yaml:"toLat,omitempty"`
	ToLon    string `json:"toLon,omitempty" yaml:"toLon,omitempty"`
	Weight   string `json:"weight,omitempty" yaml:"weight,omitempty"`
	Directed bool   `json:"directed,omitempty" yaml:"directed,omitempty"`

	// Persisted camera and projection settings.
	Projection    string  `json:"projection,omitempty" yaml:"projection,omitempty"`
	CenterLon     float64 `json:"centerLon,omitempty" yaml:"centerLon,omitempty"`
	CenterLat     float64 `json:"centerLat,omitempty" yaml:"centerLat,omitempty"`
	Zoom          float64 `json:"zoom,omitempty" yaml:"zoom,omitempty"`
	Width         int     `json:"width,omitempty" yaml:"width,omitempty"`
	Height        int     `json:"height,omitempty" yaml:"height,omitempty"`
	Tolerance     float64 `json:"tolerance,omitempty" yaml:"tolerance,omitempty"`
	ScaleMode     string  `json:"scaleMode,omitempty" yaml:"scaleMode,omitempty"`
	ClusterRadius float64 `json:"clusterRadius,omitempty" yaml:"clusterRadius,omitempty"`
}

func (m *MapOptions) Clone() *MapOptions {
	if m == nil {
		return nil
	}
	out := *m
	return &out
}

// HasBindingOrSource reports whether m carries a geometry source or column role
// binding (as opposed to a camera-only patch).
func (m *MapOptions) HasBindingOrSource() bool {
	if m == nil {
		return false
	}
	return m.Preset != "" || m.AssetPath != "" || m.AssetHash != "" ||
		m.IDProperty != "" || m.NameProperty != "" ||
		m.Key != "" || m.Value != "" || m.Category != "" || m.Label != "" ||
		m.Lat != "" || m.Lon != "" || m.Size != "" ||
		m.FromKey != "" || m.ToKey != "" ||
		m.FromLat != "" || m.FromLon != "" || m.ToLat != "" || m.ToLon != "" ||
		m.Weight != "" || m.Directed
}

// MapDiagnostic reports exact key join or source row mismatches.
type MapDiagnostic struct {
	Code    string   `json:"code"`
	ID      string   `json:"id,omitempty"`
	Indices []int    `json:"indices,omitempty"`
	Refs    []string `json:"refs,omitempty"`
}

// MapSummary is the compact, bounded metadata returned inside ChartPreview.
type MapSummary struct {
	Kind                  string          `json:"kind"`
	Projection            string          `json:"projection"`
	Width                 int             `json:"width"`
	Height                int             `json:"height"`
	CenterLon             float64         `json:"centerLon"`
	CenterLat             float64         `json:"centerLat"`
	Zoom                  float64         `json:"zoom"`
	Tolerance             float64         `json:"tolerance"`
	ScaleMode             string          `json:"scaleMode,omitempty"`
	Preset                string          `json:"preset,omitempty"`
	AssetPath             string          `json:"assetPath,omitempty"`
	AssetHash             string          `json:"assetHash,omitempty"`
	DatasetVersion        string          `json:"datasetVersion,omitempty"`
	Attribution           string          `json:"attribution,omitempty"`
	Source                string          `json:"source,omitempty"`
	License               string          `json:"license,omitempty"`
	FeatureCount          int             `json:"featureCount"`
	MatchedCount          int             `json:"matchedCount"`
	UnmatchedFeatureCount int             `json:"unmatchedFeatureCount,omitempty"`
	UnmatchedRowCount     int             `json:"unmatchedRowCount,omitempty"`
	DuplicateCount        int             `json:"duplicateCount,omitempty"`
	MissingRowCount       int             `json:"missingRowCount,omitempty"`
	MissingValueCount     int             `json:"missingValueCount,omitempty"`
	ZeroValueCount        int             `json:"zeroValueCount,omitempty"`
	TinyPolygonCount      int             `json:"tinyPolygonCount,omitempty"`
	MarkerCount           int             `json:"markerCount,omitempty"`
	MarkerClusterCount    int             `json:"markerClusterCount,omitempty"`
	ArcCount              int             `json:"arcCount,omitempty"`
	SelfLinkCount         int             `json:"selfLinkCount,omitempty"`
	DatelineSplitCount    int             `json:"datelineSplitCount,omitempty"`
	Directed              bool            `json:"directed,omitempty"`
	ValueMin              *float64        `json:"valueMin,omitempty"`
	ValueMax              *float64        `json:"valueMax,omitempty"`
	Categories            []string        `json:"categories,omitempty"`
	DiagnosticCount       int             `json:"diagnosticCount,omitempty"`
	Diagnostics           []MapDiagnostic `json:"diagnostics,omitempty"`
}

// MapRegionMark is one projected GeoJSON region mark (or one chunk of a very
// large polygon ring when PointTotal > 0).
type MapRegionMark struct {
	Feature     int               `json:"feature"`
	Part        int               `json:"part"`
	Kind        string            `json:"kind"`
	ID          string            `json:"id"`
	Name        string            `json:"name,omitempty"`
	Label       string            `json:"label,omitempty"`
	Row         int               `json:"row"`
	Ref         string            `json:"ref,omitempty"`
	HasValue    bool              `json:"hasValue,omitempty"`
	Value       *float64          `json:"value,omitempty"`
	Category    string            `json:"category,omitempty"`
	Tiny        bool              `json:"tiny,omitempty"`
	Locator     *geomaps.Point    `json:"locator,omitempty"`
	Paths       [][]geomaps.Point `json:"paths"`
	PathOffset  int               `json:"pathOffset,omitempty"`
	PointOffset int               `json:"pointOffset,omitempty"`
	PointTotal  int               `json:"pointTotal,omitempty"`
	Continued   bool              `json:"continued,omitempty"`
}

// MapMarkerCluster is one projected marker or overlapping coordinate cluster.
type MapMarkerCluster struct {
	ID       string   `json:"id"`
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Lon      float64  `json:"lon"`
	Lat      float64  `json:"lat"`
	Count    int      `json:"count"`
	Label    string   `json:"label,omitempty"`
	Category string   `json:"category,omitempty"`
	HasValue bool     `json:"hasValue,omitempty"`
	Value    *float64 `json:"value,omitempty"`
	Size     *float64 `json:"size,omitempty"`
	Refs     []string `json:"refs,omitempty"`
}

// MapArc is one projected origin-to-destination flow arc, split cleanly across
// the antimeridian when crossing ±180° and tagged explicitly for self-links.
type MapArc struct {
	ID            string            `json:"id"`
	Ref           string            `json:"ref,omitempty"`
	From          string            `json:"from,omitempty"`
	To            string            `json:"to,omitempty"`
	Label         string            `json:"label,omitempty"`
	Category      string            `json:"category,omitempty"`
	Weight        float64           `json:"weight"`
	Directed      bool              `json:"directed,omitempty"`
	SelfLink      bool              `json:"selfLink,omitempty"`
	DatelineSplit bool              `json:"datelineSplit,omitempty"`
	Anchor        *geomaps.Point    `json:"anchor,omitempty"`
	Segments      [][]geomaps.Point `json:"segments,omitempty"`
}

// MapScenePage transfers one byte-bounded slice of a projected map scene.
// Items are ordered: marks, clusters, arcs, diagnostics.
type MapScenePage struct {
	Sequence    int                `json:"sequence"`
	Offset      int                `json:"offset"`
	NextOffset  *int               `json:"nextOffset,omitempty"`
	TotalItems  int                `json:"totalItems"`
	Summary     MapSummary         `json:"summary"`
	Marks       []MapRegionMark    `json:"marks,omitempty"`
	Clusters    []MapMarkerCluster `json:"clusters,omitempty"`
	Arcs        []MapArc           `json:"arcs,omitempty"`
	Diagnostics []MapDiagnostic    `json:"diagnostics,omitempty"`
}

type mapSceneData struct {
	kind        string
	options     *MapOptions
	view        geomaps.View
	marks       []MapRegionMark
	pagedMarks  []MapRegionMark // marks with large rings split into <= maxMarkChunkPoints chunks
	clusters    []MapMarkerCluster
	arcs        []MapArc
	diagnostics []MapDiagnostic
}

// ValidateMapAssetPath checks that assetPath is a clean project-relative
// GeoJSON file path before any filesystem lookup.
func ValidateMapAssetPath(assetPath string) error {
	if assetPath == "" || len(assetPath) > 512 || !utf8.ValidString(assetPath) {
		return fmt.Errorf("map.assetPath must be 1 to 512 UTF-8 bytes")
	}
	if strings.TrimSpace(assetPath) != assetPath || strings.IndexFunc(assetPath, unicode.IsControl) >= 0 {
		return fmt.Errorf("map.assetPath cannot contain leading/trailing whitespace or control characters")
	}
	if strings.Contains(assetPath, "://") || strings.Contains(assetPath, "\\") || strings.HasPrefix(assetPath, "/") || strings.HasPrefix(assetPath, "~") {
		return fmt.Errorf("map.assetPath must be a project-relative local path without URLs or backslashes")
	}
	if len(assetPath) >= 2 && assetPath[1] == ':' {
		return fmt.Errorf("map.assetPath must be relative to the project root")
	}
	for _, seg := range strings.Split(assetPath, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("map.assetPath cannot contain empty, '.' or '..' segments")
		}
	}
	cleaned := path.Clean(assetPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return fmt.Errorf("map.assetPath escapes the project root")
	}
	ext := strings.ToLower(path.Ext(cleaned))
	if ext != ".geojson" && ext != ".json" {
		return fmt.Errorf("map.assetPath must end in .geojson or .json")
	}
	return nil
}

func validMapText(s string, limit int) bool {
	return s != "" && len(s) <= limit && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.ContainsRune(s, utf8.RuneError)
}

func validSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func mapFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func (m *MapOptions) resolvedView() geomaps.View {
	w, h := defaultMapWidth, defaultMapHeight
	if m.Width > 0 {
		w = m.Width
	}
	if m.Height > 0 {
		h = m.Height
	}
	proj := m.Projection
	if proj == "" {
		proj = geomaps.Equirectangular
	}
	return geomaps.View{
		Width:      w,
		Height:     h,
		Longitude:  m.CenterLon,
		Latitude:   m.CenterLat,
		Zoom:       m.Zoom,
		Projection: proj,
		Tolerance:  m.Tolerance,
	}
}

func (m *MapOptions) effectiveScaleMode() string {
	if m.ScaleMode == "" {
		return "continuous"
	}
	return m.ScaleMode
}

func (m *MapOptions) effectiveClusterRadius() float64 {
	if m.ClusterRadius > 0 {
		return m.ClusterRadius
	}
	return defaultClusterRadius
}

func (c Chart) validateMap() error {
	if !MapChart(c.Type) {
		if c.Map != nil {
			return fmt.Errorf("map options require a geomap, markermap or arcmap chart")
		}
		return nil
	}
	if c.Orientation == "rows" {
		return fmt.Errorf("map roles require columns")
	}
	m := c.Map
	if m == nil {
		return fmt.Errorf("map charts require explicit map options and role bindings")
	}
	if m.Preset != "" && m.AssetPath != "" {
		return fmt.Errorf("map.preset and map.assetPath are mutually exclusive")
	}
	if m.Preset != "" {
		if _, ok := lookupMapPreset(m.Preset); !ok {
			return fmt.Errorf("unknown map.preset %q", m.Preset)
		}
	}
	if m.AssetPath != "" {
		if err := ValidateMapAssetPath(m.AssetPath); err != nil {
			return err
		}
	}
	if m.AssetHash != "" && !validSHA256Hex(m.AssetHash) {
		return fmt.Errorf("map.assetHash must be a 64-character lowercase SHA-256 hex digest")
	}
	for _, field := range []struct {
		name, val string
		limit     int
	}{
		{"source", m.Source, 1024},
		{"license", m.License, 1024},
		{"datasetVersion", m.DatasetVersion, 1024},
		{"attribution", m.Attribution, 1024},
		{"idProperty", m.IDProperty, 256},
		{"nameProperty", m.NameProperty, 256},
	} {
		if field.val != "" && !validMapText(field.val, field.limit) {
			return fmt.Errorf("map.%s must be trimmed valid UTF-8 up to %d bytes without control characters", field.name, field.limit)
		}
	}
	switch m.Projection {
	case "", geomaps.Equirectangular, geomaps.Mercator:
	default:
		return fmt.Errorf("map.projection must be equirectangular or mercator")
	}
	if !mapFinite(m.CenterLon) || math.Abs(m.CenterLon) > 180 {
		return fmt.Errorf("map.centerLon must be finite within [-180, 180]")
	}
	if !mapFinite(m.CenterLat) || math.Abs(m.CenterLat) > 90 {
		return fmt.Errorf("map.centerLat must be finite within [-90, 90]")
	}
	if !mapFinite(m.Zoom) || m.Zoom < 0 || m.Zoom > 22 {
		return fmt.Errorf("map.zoom must be finite within [0, 22]")
	}
	if m.Width < 0 || m.Width > 16384 || m.Height < 0 || m.Height > 16384 {
		return fmt.Errorf("map.width and map.height must be 0 (default) or 1 to 16384")
	}
	if !mapFinite(m.Tolerance) || m.Tolerance < 0 || m.Tolerance > 8 {
		return fmt.Errorf("map.tolerance must be finite within [0, 8]")
	}
	switch m.ScaleMode {
	case "", "continuous", "diverging", "categorical":
	default:
		return fmt.Errorf("map.scaleMode must be continuous, diverging or categorical")
	}
	if !mapFinite(m.ClusterRadius) || m.ClusterRadius < 0 || m.ClusterRadius > maxClusterRadius {
		return fmt.Errorf("map.clusterRadius must be finite within [0, %g]", maxClusterRadius)
	}

	_, cols, _, err := c.chartLayout()
	if err != nil {
		return err
	}
	used := map[int]string{}
	claim := func(col, role string) error {
		if col == "" {
			return fmt.Errorf("map.%s is required", role)
		}
		idx := ColumnIndex(col)
		if idx < 0 || ColumnName(idx) != col || !slices.Contains(cols, idx) {
			return fmt.Errorf("map.%s column %q must be an uppercase column inside %s", role, col, c.Range)
		}
		if prev, exists := used[idx]; exists {
			return fmt.Errorf("map.%s column %q overlaps with %s", role, col, prev)
		}
		used[idx] = role
		return nil
	}
	claimOpt := func(col, role string) error {
		if col == "" {
			return nil
		}
		return claim(col, role)
	}
	hasGeo := m.Preset != "" || m.AssetPath != ""

	switch c.Type {
	case "geomap":
		if !hasGeo {
			return fmt.Errorf("geomap requires map.preset or map.assetPath")
		}
		if m.Lat != "" || m.Lon != "" || m.Size != "" || m.FromKey != "" || m.ToKey != "" ||
			m.FromLat != "" || m.FromLon != "" || m.ToLat != "" || m.ToLon != "" ||
			m.Weight != "" || m.Directed || m.ClusterRadius != 0 {
			return fmt.Errorf("geomap does not accept marker or arc role options")
		}
		if err := claim(m.Key, "key"); err != nil {
			return err
		}
		for _, pair := range [][2]string{{m.Value, "value"}, {m.Category, "category"}, {m.Label, "label"}} {
			if err := claimOpt(pair[0], pair[1]); err != nil {
				return err
			}
		}
	case "markermap":
		if m.FromKey != "" || m.ToKey != "" || m.FromLat != "" || m.FromLon != "" ||
			m.ToLat != "" || m.ToLon != "" || m.Weight != "" || m.Directed {
			return fmt.Errorf("markermap does not accept arc role options")
		}
		hasCoords := m.Lat != "" || m.Lon != ""
		hasKey := m.Key != ""
		if hasCoords == hasKey {
			return fmt.Errorf("markermap requires either lat and lon columns or a region key column")
		}
		if hasCoords {
			if err := claim(m.Lat, "lat"); err != nil {
				return err
			}
			if err := claim(m.Lon, "lon"); err != nil {
				return err
			}
		} else {
			if !hasGeo {
				return fmt.Errorf("markermap with key column requires map.preset or map.assetPath")
			}
			if err := claim(m.Key, "key"); err != nil {
				return err
			}
		}
		for _, pair := range [][2]string{{m.Value, "value"}, {m.Category, "category"}, {m.Label, "label"}, {m.Size, "size"}} {
			if err := claimOpt(pair[0], pair[1]); err != nil {
				return err
			}
		}
	case "arcmap":
		if m.Key != "" || m.Value != "" || m.Lat != "" || m.Lon != "" || m.Size != "" || m.ClusterRadius != 0 {
			return fmt.Errorf("arcmap does not accept geomap or marker role options")
		}
		hasCoords := m.FromLat != "" || m.FromLon != "" || m.ToLat != "" || m.ToLon != ""
		hasKeys := m.FromKey != "" || m.ToKey != ""
		if hasCoords == hasKeys {
			return fmt.Errorf("arcmap requires either fromLat/fromLon/toLat/toLon or fromKey/toKey columns")
		}
		if hasCoords {
			for _, pair := range [][2]string{
				{m.FromLat, "fromLat"}, {m.FromLon, "fromLon"},
				{m.ToLat, "toLat"}, {m.ToLon, "toLon"},
			} {
				if err := claim(pair[0], pair[1]); err != nil {
					return err
				}
			}
		} else {
			if !hasGeo {
				return fmt.Errorf("arcmap with fromKey/toKey requires map.preset or map.assetPath")
			}
			if err := claim(m.FromKey, "fromKey"); err != nil {
				return err
			}
			if err := claim(m.ToKey, "toKey"); err != nil {
				return err
			}
		}
		for _, pair := range [][2]string{{m.Weight, "weight"}, {m.Category, "category"}, {m.Label, "label"}} {
			if err := claimOpt(pair[0], pair[1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// Bounded in-memory LRU cache for parsed geomaps.Dataset values so camera/zoom
// changes reuse immutable decoded geometry without re-parsing GeoJSON.
type mapDatasetCacheKey struct {
	assetHash    string
	idProperty   string
	nameProperty string
	source       string
	license      string
	version      string
}

type cachedMapDataset struct {
	key          mapDatasetCacheKey
	ds           *geomaps.Dataset
	featureIDs   []string
	featureNames []string
	centroids    []geomaps.Point
	bytes        int64
}

type mapDatasetCache struct {
	mu      sync.Mutex
	entries []*cachedMapDataset // MRU at front
	bytes   int64
}

var globalMapDatasetCache mapDatasetCache

func (c *mapDatasetCache) get(key mapDatasetCacheKey) *cachedMapDataset {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key == key {
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[0:i])
				c.entries[0] = e
			}
			return e
		}
	}
	return nil
}

func (c *mapDatasetCache) put(entry *cachedMapDataset) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.key == entry.key {
			c.bytes -= e.bytes
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	c.entries = append([]*cachedMapDataset{entry}, c.entries...)
	c.bytes += entry.bytes
	for len(c.entries) > maxMapDatasetEntries || (len(c.entries) > 1 && c.bytes > maxMapDatasetBytes) {
		last := c.entries[len(c.entries)-1]
		c.bytes -= last.bytes
		c.entries = c.entries[:len(c.entries)-1]
	}
}

type loadedMapAsset struct {
	entry       *cachedMapDataset
	assetHash   string
	attribution geomaps.Attribution
	creditLine  string
}

func loadMapAsset(ctx context.Context, m *MapOptions) (*loadedMapAsset, error) {
	var raw []byte
	var attr geomaps.Attribution
	var creditLine string
	var expectedHash string

	if m.Preset != "" {
		preset, ok := lookupMapPreset(m.Preset)
		if !ok {
			return nil, fmt.Errorf("unknown map.preset %q", m.Preset)
		}
		raw = preset.data
		attr = preset.attribution()
		creditLine = preset.info.Attribution
		expectedHash = preset.info.AssetHash
	} else if m.AssetPath != "" {
		if err := ValidateMapAssetPath(m.AssetPath); err != nil {
			return nil, err
		}
		loader := mapAssetLoaderFromContext(ctx)
		if loader == nil {
			return nil, fmt.Errorf("local map asset %q requires an authorized workspace loader", m.AssetPath)
		}
		var err error
		raw, err = loader(ctx, m.AssetPath)
		if err != nil {
			return nil, err
		}
		if len(raw) > geomaps.MaxBytes {
			return nil, fmt.Errorf("map asset exceeds %d MiB limit", geomaps.MaxBytes>>20)
		}
		attr = geomaps.Attribution{
			Source:  m.Source,
			License: m.License,
			Version: m.DatasetVersion,
		}
		if attr.Source == "" {
			if m.Attribution != "" {
				attr.Source = m.Attribution
			} else {
				attr.Source = "Local GeoJSON: " + m.AssetPath
			}
		}
		if attr.License == "" {
			attr.License = "User-supplied local dataset"
		}
		if attr.Version == "" {
			attr.Version = "1"
		}
	} else {
		return nil, nil
	}

	if m.Source != "" {
		attr.Source = m.Source
	}
	if m.License != "" {
		attr.License = m.License
	}
	if m.DatasetVersion != "" {
		attr.Version = m.DatasetVersion
	}
	if m.Attribution != "" {
		creditLine = m.Attribution
	} else if creditLine == "" {
		creditLine = fmt.Sprintf("%s · %s · v%s", attr.Source, attr.License, attr.Version)
	}

	sum := sha256.Sum256(raw)
	actualHash := hex.EncodeToString(sum[:])
	if expectedHash != "" && actualHash != expectedHash {
		return nil, fmt.Errorf("map preset %q hash mismatch", m.Preset)
	}
	if m.AssetHash != "" && m.AssetHash != actualHash {
		return nil, fmt.Errorf("map.assetHash mismatch: expected %s, got %s", m.AssetHash, actualHash)
	}

	nameProp := m.NameProperty
	if nameProp == "" {
		nameProp = "name"
	}
	key := mapDatasetCacheKey{
		assetHash:    actualHash,
		idProperty:   m.IDProperty,
		nameProperty: nameProp,
		source:       attr.Source,
		license:      attr.License,
		version:      attr.Version,
	}
	if entry := globalMapDatasetCache.get(key); entry != nil {
		return &loadedMapAsset{entry: entry, assetHash: actualHash, attribution: attr, creditLine: creditLine}, nil
	}

	ds, err := geomaps.Import(ctx, raw, geomaps.Options{
		Attribution:  attr,
		IDProperty:   m.IDProperty,
		NameProperty: nameProp,
	})
	if err != nil {
		return nil, err
	}
	ids, names, centroids, err := extractFeatureMetadata(ctx, raw, m.IDProperty, nameProp)
	if err != nil {
		return nil, err
	}
	estBytes := int64(len(raw))*2 + int64(len(ids))*64 + 4096
	entry := &cachedMapDataset{
		key:          key,
		ds:           ds,
		featureIDs:   ids,
		featureNames: names,
		centroids:    centroids,
		bytes:        estBytes,
	}
	globalMapDatasetCache.put(entry)
	return &loadedMapAsset{entry: entry, assetHash: actualHash, attribution: attr, creditLine: creditLine}, nil
}

// extractFeatureMetadata computes stable feature IDs, names, and unwrapped
// WGS84 representative points (centroids) once per cached GeoJSON dataset.
func extractFeatureMetadata(ctx context.Context, raw []byte, idProp, nameProp string) ([]string, []string, []geomaps.Point, error) {
	var fc struct {
		Features []struct {
			ID         json.RawMessage            `json:"id"`
			Properties map[string]json.RawMessage `json:"properties"`
			Geometry   struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, nil, nil, err
	}
	ids := make([]string, len(fc.Features))
	names := make([]string, len(fc.Features))
	centroids := make([]geomaps.Point, len(fc.Features))
	for i, f := range fc.Features {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, nil, nil, err
			}
		}
		keyRaw := f.ID
		if idProp != "" {
			keyRaw = f.Properties[idProp]
		}
		var id string
		if err := json.Unmarshal(keyRaw, &id); err != nil {
			if n, e := strconv.ParseInt(strings.TrimSpace(string(keyRaw)), 10, 64); e == nil {
				id = strconv.FormatInt(n, 10)
			}
		}
		ids[i] = id
		if nameRaw := f.Properties[nameProp]; len(nameRaw) > 0 && string(nameRaw) != "null" {
			var nm string
			if json.Unmarshal(nameRaw, &nm) == nil {
				names[i] = nm
			}
		}
		centroids[i] = geometryCentroid(f.Geometry.Type, f.Geometry.Coordinates)
	}
	return ids, names, centroids, nil
}

func normalizeLon(lon float64) float64 {
	for lon > 180 {
		lon -= 360
	}
	for lon < -180 {
		lon += 360
	}
	return lon
}

func unwrapRing(ring [][]float64) []geomaps.Point {
	if len(ring) == 0 {
		return nil
	}
	out := make([]geomaps.Point, len(ring))
	shift := 0.0
	for i, pos := range ring {
		if len(pos) < 2 {
			continue
		}
		if i > 0 {
			delta := pos[0] - ring[i-1][0]
			if delta > 180 {
				shift -= 360
			} else if delta < -180 {
				shift += 360
			}
		}
		out[i] = geomaps.Point{X: pos[0] + shift, Y: pos[1]}
	}
	return out
}

func ringCentroidAndArea(ring [][]float64) (geomaps.Point, float64) {
	pts := unwrapRing(ring)
	if len(pts) < 3 {
		if len(pts) == 0 {
			return geomaps.Point{}, 0
		}
		return geomaps.Point{X: normalizeLon(pts[0].X), Y: pts[0].Y}, 0
	}
	minX, maxX := pts[0].X, pts[0].X
	minY, maxY := pts[0].Y, pts[0].Y
	for _, p := range pts {
		minX, maxX = min(minX, p.X), max(maxX, p.X)
		minY, maxY = min(minY, p.Y), max(maxY, p.Y)
	}
	// Translate by first point for numerical stability on tiny islands.
	ox, oy := pts[0].X, pts[0].Y
	var a2, cx, cy float64
	for i := 0; i < len(pts)-1; i++ {
		x0, y0 := pts[i].X-ox, pts[i].Y-oy
		x1, y1 := pts[i+1].X-ox, pts[i+1].Y-oy
		cross := x0*y1 - x1*y0
		a2 += cross
		cx += (x0 + x1) * cross
		cy += (y0 + y1) * cross
	}
	absArea := math.Abs(a2) / 2
	if absArea > 1e-12 {
		return geomaps.Point{
			X: normalizeLon(ox + cx/(3*a2)),
			Y: max(-90, min(90, oy+cy/(3*a2))),
		}, absArea
	}
	return geomaps.Point{X: normalizeLon((minX + maxX) / 2), Y: (minY + maxY) / 2}, (maxX - minX) * (maxY - minY)
}

func geometryCentroid(kind string, coords json.RawMessage) geomaps.Point {
	switch kind {
	case "Point":
		var pos []float64
		if json.Unmarshal(coords, &pos) == nil && len(pos) >= 2 {
			return geomaps.Point{X: normalizeLon(pos[0]), Y: pos[1]}
		}
	case "MultiPoint", "LineString":
		var pts [][]float64
		if json.Unmarshal(coords, &pts) == nil && len(pts) > 0 {
			u := unwrapRing(pts)
			if kind == "LineString" {
				mid := u[len(u)/2]
				return geomaps.Point{X: normalizeLon(mid.X), Y: mid.Y}
			}
			var sx, sy float64
			for _, p := range u {
				sx += p.X
				sy += p.Y
			}
			return geomaps.Point{X: normalizeLon(sx / float64(len(u))), Y: sy / float64(len(u))}
		}
	case "MultiLineString":
		var lines [][][]float64
		if json.Unmarshal(coords, &lines) == nil && len(lines) > 0 {
			best := lines[0]
			for _, l := range lines[1:] {
				if len(l) > len(best) {
					best = l
				}
			}
			u := unwrapRing(best)
			if len(u) > 0 {
				mid := u[len(u)/2]
				return geomaps.Point{X: normalizeLon(mid.X), Y: mid.Y}
			}
		}
	case "Polygon":
		var rings [][][]float64
		if json.Unmarshal(coords, &rings) == nil && len(rings) > 0 {
			c, _ := ringCentroidAndArea(rings[0])
			return c
		}
	case "MultiPolygon":
		var polys [][][][]float64
		if json.Unmarshal(coords, &polys) == nil && len(polys) > 0 {
			bestC := geomaps.Point{}
			bestArea := -1.0
			for _, poly := range polys {
				if len(poly) == 0 {
					continue
				}
				c, a := ringCentroidAndArea(poly[0])
				if a > bestArea {
					bestArea = a
					bestC = c
				}
			}
			return bestC
		}
	}
	return geomaps.Point{}
}

func previewMapChart(ctx context.Context, wb *Workbook, sheet *Sheet, index int, chart Chart, r Range, columns []int, ref, seed string) (*ChartPreview, error) {
	m := chart.Map
	view := m.resolvedView()

	loaded, err := loadMapAsset(ctx, m)
	if err != nil {
		return nil, err
	}

	// Build role column map for header detection and ChartField reporting.
	roleMap := map[int]string{}
	var roleCols []int
	addRole := func(colName, role string) {
		if colName == "" {
			return
		}
		idx := ColumnIndex(colName)
		roleMap[idx] = role
		roleCols = append(roleCols, idx)
	}
	switch chart.Type {
	case "geomap":
		addRole(m.Key, "key")
		addRole(m.Value, "value")
		addRole(m.Category, "category")
		addRole(m.Label, "label")
	case "markermap":
		addRole(m.Key, "key")
		addRole(m.Lat, "lat")
		addRole(m.Lon, "lon")
		addRole(m.Value, "value")
		addRole(m.Category, "category")
		addRole(m.Label, "label")
		addRole(m.Size, "size")
	case "arcmap":
		addRole(m.FromKey, "fromKey")
		addRole(m.ToKey, "toKey")
		addRole(m.FromLat, "fromLat")
		addRole(m.FromLon, "fromLon")
		addRole(m.ToLat, "toLat")
		addRole(m.ToLon, "toLon")
		addRole(m.Weight, "weight")
		addRole(m.Category, "category")
		addRole(m.Label, "label")
	}

	p := &ChartPreview{
		SeedRange: seed,
		Range:     ref,
		Series:    len(roleCols),
		Cells:     r.Rows() * len(columns),
		kind:      chart.Type,
		headers:   chart.Headers,
		Excluded:  map[string]int{},
	}
	if chart.SourceSheet != "" {
		p.SourceSheet = sheet.Name
	}

	eval := NewEvaluator(wb)
	read := func(cell Cell) (string, Value) {
		raw := sheet.Cells[cell.String()]
		if IsFormula(raw) {
			return raw, eval.Value(index, cell)
		}
		return raw, ParseInput(raw)
	}

	first := r.Start.Row
	header := chart.Headers == "first"
	if (chart.Headers == "" || chart.Headers == "auto") && r.Rows() > 1 {
		header = true
		for _, col := range roleCols {
			_, v := read(Cell{first, col})
			if v.Kind != KindText || strings.TrimSpace(v.Text) == "" {
				header = false
				break
			}
		}
	}
	if header {
		first++
	}
	p.Header, p.firstRow, p.Rows = header, first, r.End.Row-first+1

	// Fingerprint covers sheet, range, chart type, resolved asset hash & attribution,
	// camera/projection settings, role bindings, and every cell in the source range.
	h := sha256.New()
	chartHashText(h, sheet.Name)
	chartHashText(h, p.Range)
	chartHashText(h, chart.Type)
	chartHashText(h, chart.Headers)
	chartHashText(h, m.Preset)
	chartHashText(h, m.AssetPath)
	if loaded != nil {
		chartHashText(h, loaded.assetHash)
		chartHashText(h, loaded.attribution.Source)
		chartHashText(h, loaded.attribution.License)
		chartHashText(h, loaded.attribution.Version)
		chartHashText(h, loaded.creditLine)
	}
	for _, s := range []string{
		m.IDProperty, m.NameProperty,
		m.Key, m.Value, m.Category, m.Label, m.Lat, m.Lon, m.Size,
		m.FromKey, m.ToKey, m.FromLat, m.FromLon, m.ToLat, m.ToLon, m.Weight,
		view.Projection, m.effectiveScaleMode(),
	} {
		chartHashText(h, s)
	}
	var camBuf [57]byte
	binary.LittleEndian.PutUint64(camBuf[0:8], math.Float64bits(view.Longitude))
	binary.LittleEndian.PutUint64(camBuf[8:16], math.Float64bits(view.Latitude))
	binary.LittleEndian.PutUint64(camBuf[16:24], math.Float64bits(view.Zoom))
	binary.LittleEndian.PutUint64(camBuf[24:32], math.Float64bits(view.Tolerance))
	binary.LittleEndian.PutUint64(camBuf[32:40], math.Float64bits(m.ClusterRadius))
	binary.LittleEndian.PutUint64(camBuf[40:48], uint64(view.Width))
	binary.LittleEndian.PutUint64(camBuf[48:56], uint64(view.Height))
	if m.Directed {
		camBuf[56] = 1
	}
	h.Write(camBuf[:])

	for _, col := range columns {
		role := roleMap[col]
		if role == "" {
			role = "unused"
		}
		field := ChartField{Column: ColumnName(col), Role: role, Types: map[string]int{}}
		distinct := make(map[Value]struct{})
		for row := r.Start.Row; row <= r.End.Row; row++ {
			if (row-r.Start.Row)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			cell := Cell{row, col}
			raw, v := read(cell)
			hashCellValue(h, raw, v)
			if row < first {
				continue
			}
			kind := chartValueType(raw, v)
			field.Types[kind]++
			if kind != "error" && kind != "blank" && kind != "formulaEmpty" {
				distinct[v] = struct{}{}
			}
		}
		field.Distinct = len(distinct)
		p.Fields = append(p.Fields, field)
	}
	p.Fingerprint = hex.EncodeToString(h.Sum(nil))

	summary := MapSummary{
		Kind:       chart.Type,
		Projection: view.Projection,
		Width:      view.Width,
		Height:     view.Height,
		CenterLon:  view.Longitude,
		CenterLat:  view.Latitude,
		Zoom:       view.Zoom,
		Tolerance:  view.Tolerance,
		ScaleMode:  m.effectiveScaleMode(),
		Preset:     m.Preset,
		AssetPath:  m.AssetPath,
		Directed:   m.Directed,
	}
	if loaded != nil {
		summary.AssetHash = loaded.assetHash
		summary.Source = loaded.attribution.Source
		summary.License = loaded.attribution.License
		summary.DatasetVersion = loaded.attribution.Version
		summary.Attribution = loaded.creditLine
		summary.FeatureCount = len(loaded.entry.featureIDs)
	} else {
		summary.Source = m.Source
		if summary.Source == "" {
			summary.Source = "Workbook WGS84 coordinates"
		}
		summary.License = m.License
		if summary.License == "" {
			summary.License = "Workbook data"
		}
		summary.DatasetVersion = m.DatasetVersion
		if summary.DatasetVersion == "" {
			summary.DatasetVersion = "1"
		}
		if m.Attribution != "" {
			summary.Attribution = m.Attribution
		} else {
			summary.Attribution = fmt.Sprintf("%s · v%s", summary.Source, summary.DatasetVersion)
		}
	}

	recordExclusion := func(cellRef, reason, errText string) {
		p.Excluded[reason]++
		if len(p.Diagnostics) < maxChartDiagnostics {
			d := ChartDiagnostic{Ref: cellRef, Reason: reason}
			if reason == "error" {
				d.Error = errText
			}
			p.Diagnostics = append(p.Diagnostics, d)
		}
	}

	sceneData := &mapSceneData{
		kind:    chart.Type,
		options: m.Clone(),
		view:    view,
	}

	var categories []string
	seenCat := map[string]bool{}
	trackCategory := func(cat string) {
		if cat == "" || seenCat[cat] {
			return
		}
		seenCat[cat] = true
		if len(categories) < maxMapCategories {
			categories = append(categories, cat)
		}
	}

	switch chart.Type {
	case "geomap":
		if err := buildGeoMapScene(ctx, p, m, loaded, view, r, first, read, recordExclusion, trackCategory, &summary, sceneData); err != nil {
			return nil, err
		}
	case "markermap":
		if err := buildMarkerMapScene(ctx, p, m, loaded, view, r, first, read, recordExclusion, trackCategory, &summary, sceneData); err != nil {
			return nil, err
		}
	case "arcmap":
		if err := buildArcMapScene(ctx, p, m, loaded, view, r, first, read, recordExclusion, trackCategory, &summary, sceneData); err != nil {
			return nil, err
		}
	}

	if p.Min != nil && p.Max != nil {
		lo, hi := *p.Min, *p.Max
		summary.ValueMin = &lo
		summary.ValueMax = &hi
	}
	if len(categories) > 0 {
		summary.Categories = categories
	}
	sceneData.diagnostics = chunkMapDiagnostics(sceneData.diagnostics)
	summary.DiagnosticCount = len(sceneData.diagnostics)
	if len(sceneData.diagnostics) > 0 {
		capN := min(len(sceneData.diagnostics), maxChartDiagnostics)
		summary.Diagnostics = slices.Clone(sceneData.diagnostics[:capN])
	}
	sceneData.pagedMarks = chunkMapMarks(sceneData.marks)

	p.Map = &summary
	p.geoMap = sceneData
	finishMapPreview(p, len(columns))
	return p, ctx.Err()
}

func buildGeoMapScene(
	ctx context.Context,
	p *ChartPreview,
	m *MapOptions,
	loaded *loadedMapAsset,
	view geomaps.View,
	r Range,
	first int,
	read func(Cell) (string, Value),
	recordExclusion func(string, string, string),
	trackCategory func(string),
	summary *MapSummary,
	sceneData *mapSceneData,
) error {
	keyCol := ColumnIndex(m.Key)
	valCol := -1
	if m.Value != "" {
		valCol = ColumnIndex(m.Value)
	}
	catCol := -1
	if m.Category != "" {
		catCol = ColumnIndex(m.Category)
	}
	lblCol := -1
	if m.Label != "" {
		lblCol = ColumnIndex(m.Label)
	}

	nRows := max(0, r.End.Row-first+1)
	keys := make([]string, nRows)
	rowRefs := make([]string, nRows)
	rowVals := make([]*float64, nRows)
	rowCats := make([]string, nRows)
	rowLabels := make([]string, nRows)

	for row := first; row <= r.End.Row; row++ {
		i := row - first
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		kCell := Cell{row, keyCol}
		rowRefs[i] = kCell.String()
		rawK, vK := read(kCell)
		kKind := chartValueType(rawK, vK)
		if kKind == "error" {
			recordExclusion(kCell.String(), "error", vK.Text)
			keys[i] = ""
		} else if kKind == "blank" || kKind == "formulaEmpty" {
			keys[i] = ""
		} else {
			keyStr := vK.String()
			if !validMapText(keyStr, 256) {
				return fmt.Errorf("%s: invalid map lookup key (must be trimmed valid UTF-8 up to 256 bytes without control characters)", kCell)
			}
			keys[i] = keyStr
		}

		if valCol >= 0 {
			vCell := Cell{row, valCol}
			rawV, vV := read(vCell)
			vKind := chartValueType(rawV, vV)
			switch vKind {
			case "number":
				if !mapFinite(vV.Num) {
					return fmt.Errorf("%s: expected a finite numeric map value", vCell)
				}
				val := vV.Num
				rowVals[i] = &val
				p.include(val)
			case "blank", "formulaEmpty":
				// Preserved distinctly as missing (rowVals[i] == nil), NEVER turned into 0.
			case "text":
				if m.effectiveScaleMode() == "categorical" {
					rowCats[i] = vV.Text
					trackCategory(vV.Text)
				} else {
					recordExclusion(vCell.String(), "text", "")
				}
			default:
				recordExclusion(vCell.String(), vKind, vV.Text)
			}
		}

		if catCol >= 0 {
			cCell := Cell{row, catCol}
			rawC, vC := read(cCell)
			cKind := chartValueType(rawC, vC)
			if cKind == "error" {
				recordExclusion(cCell.String(), "error", vC.Text)
			} else if cKind != "blank" && cKind != "formulaEmpty" {
				rowCats[i] = vC.String()
				trackCategory(rowCats[i])
			}
		}

		if lblCol >= 0 {
			lCell := Cell{row, lblCol}
			rawL, vL := read(lCell)
			lKind := chartValueType(rawL, vL)
			if lKind == "error" {
				recordExclusion(lCell.String(), "error", vL.Text)
			} else if lKind != "blank" && lKind != "formulaEmpty" {
				rowLabels[i] = vL.String()
			}
		}
	}

	joined, err := loaded.entry.ds.Join(ctx, keys)
	if err != nil {
		return err
	}
	applyJoinStats(joined, rowRefs, rowVals, rowCats, valCol >= 0 || catCol >= 0, summary, sceneData)

	scene, err := loaded.entry.ds.Project(ctx, view)
	if err != nil {
		return err
	}
	marks := make([]MapRegionMark, 0, len(scene.Marks))
	for _, mk := range scene.Marks {
		reg := joined.Regions[mk.Feature]
		out := MapRegionMark{
			Feature: mk.Feature,
			Part:    mk.Part,
			Kind:    mk.Kind,
			ID:      reg.ID,
			Name:    reg.Name,
			Row:     reg.Row,
			Tiny:    mk.Tiny,
			Paths:   mk.Paths,
		}
		if mk.Tiny {
			summary.TinyPolygonCount++
			if len(mk.Paths) > 0 && len(mk.Paths[0]) > 0 {
				pt := mk.Paths[0][0]
				out.Locator = &pt
			}
		}
		if reg.Row >= 0 && reg.Row < nRows {
			out.Ref = rowRefs[reg.Row]
			out.Label = rowLabels[reg.Row]
			out.Category = rowCats[reg.Row]
			if rowVals[reg.Row] != nil {
				v := *rowVals[reg.Row]
				out.HasValue = true
				out.Value = &v
			}
		}
		marks = append(marks, out)
	}
	sceneData.marks = marks
	return nil
}

func applyJoinStats(
	joined geomaps.JoinResult,
	rowRefs []string,
	rowVals []*float64,
	rowCats []string,
	hasValueOrCat bool,
	summary *MapSummary,
	sceneData *mapSceneData,
) {
	summary.FeatureCount = len(joined.Regions)
	for _, reg := range joined.Regions {
		if reg.Row >= 0 {
			summary.MatchedCount++
			if hasValueOrCat {
				hasVal := rowVals != nil && reg.Row < len(rowVals) && rowVals[reg.Row] != nil
				hasCat := rowCats != nil && reg.Row < len(rowCats) && rowCats[reg.Row] != ""
				if hasVal {
					if *rowVals[reg.Row] == 0 {
						summary.ZeroValueCount++
					}
				} else if !hasCat {
					summary.MissingValueCount++
				}
			}
		}
	}
	for _, d := range joined.Diagnostics {
		md := MapDiagnostic{
			Code:    d.Code,
			ID:      d.ID,
			Indices: slices.Clone(d.Indices),
		}
		switch d.Code {
		case "duplicate-feature":
			summary.DuplicateCount += len(d.Indices)
		case "duplicate-row":
			summary.DuplicateCount += len(d.Indices)
			md.Refs = mapRowRefs(d.Indices, rowRefs)
		case "unmatched-feature":
			summary.UnmatchedFeatureCount += len(d.Indices)
		case "unmatched-row":
			summary.UnmatchedRowCount += len(d.Indices)
			md.Refs = mapRowRefs(d.Indices, rowRefs)
		case "missing-row":
			summary.MissingRowCount += len(d.Indices)
			md.Refs = mapRowRefs(d.Indices, rowRefs)
		}
		sceneData.diagnostics = append(sceneData.diagnostics, md)
	}
}

func mapRowRefs(indices []int, rowRefs []string) []string {
	refs := make([]string, 0, min(len(indices), maxClusterRefs))
	for _, idx := range indices {
		if idx >= 0 && idx < len(rowRefs) {
			refs = append(refs, rowRefs[idx])
			if len(refs) >= maxClusterRefs {
				break
			}
		}
	}
	return refs
}

func projectBasemapMarks(ctx context.Context, loaded *loadedMapAsset, view geomaps.View, summary *MapSummary) ([]MapRegionMark, error) {
	if loaded == nil {
		return nil, nil
	}
	scene, err := loaded.entry.ds.Project(ctx, view)
	if err != nil {
		return nil, err
	}
	marks := make([]MapRegionMark, 0, len(scene.Marks))
	for _, mk := range scene.Marks {
		out := MapRegionMark{
			Feature: mk.Feature,
			Part:    mk.Part,
			Kind:    mk.Kind,
			ID:      loaded.entry.featureIDs[mk.Feature],
			Name:    loaded.entry.featureNames[mk.Feature],
			Row:     -1,
			Tiny:    mk.Tiny,
			Paths:   mk.Paths,
		}
		if mk.Tiny {
			summary.TinyPolygonCount++
			if len(mk.Paths) > 0 && len(mk.Paths[0]) > 0 {
				pt := mk.Paths[0][0]
				out.Locator = &pt
			}
		}
		marks = append(marks, out)
	}
	return marks, nil
}

type rawMarker struct {
	lon      float64
	lat      float64
	ref      string
	label    string
	category string
	val      *float64
	size     *float64
}

func buildMarkerMapScene(
	ctx context.Context,
	p *ChartPreview,
	m *MapOptions,
	loaded *loadedMapAsset,
	view geomaps.View,
	r Range,
	first int,
	read func(Cell) (string, Value),
	recordExclusion func(string, string, string),
	trackCategory func(string),
	summary *MapSummary,
	sceneData *mapSceneData,
) error {
	if loaded != nil {
		baseMarks, err := projectBasemapMarks(ctx, loaded, view, summary)
		if err != nil {
			return err
		}
		sceneData.marks = baseMarks
	}

	valCol, catCol, lblCol, sizeCol := -1, -1, -1, -1
	if m.Value != "" {
		valCol = ColumnIndex(m.Value)
	}
	if m.Category != "" {
		catCol = ColumnIndex(m.Category)
	}
	if m.Label != "" {
		lblCol = ColumnIndex(m.Label)
	}
	if m.Size != "" {
		sizeCol = ColumnIndex(m.Size)
	}

	nRows := max(0, r.End.Row-first+1)
	var markers []rawMarker

	readExtras := func(row int) (*float64, string, string, *float64, error) {
		var val *float64
		var cat, lbl string
		var sz *float64
		if valCol >= 0 {
			c := Cell{row, valCol}
			rawV, vV := read(c)
			vKind := chartValueType(rawV, vV)
			switch vKind {
			case "number":
				if !mapFinite(vV.Num) {
					return nil, "", "", nil, fmt.Errorf("%s: expected a finite numeric map value", c)
				}
				v := vV.Num
				val = &v
				p.include(v)
				if v == 0 {
					summary.ZeroValueCount++
				}
			case "blank", "formulaEmpty":
				summary.MissingValueCount++
			case "text":
				if m.effectiveScaleMode() == "categorical" {
					cat = vV.Text
					trackCategory(cat)
				} else {
					recordExclusion(c.String(), "text", "")
				}
			default:
				recordExclusion(c.String(), vKind, vV.Text)
			}
		}
		if catCol >= 0 {
			c := Cell{row, catCol}
			rawC, vC := read(c)
			cKind := chartValueType(rawC, vC)
			if cKind == "error" {
				recordExclusion(c.String(), "error", vC.Text)
			} else if cKind != "blank" && cKind != "formulaEmpty" {
				cat = vC.String()
				trackCategory(cat)
			}
		}
		if lblCol >= 0 {
			c := Cell{row, lblCol}
			rawL, vL := read(c)
			lKind := chartValueType(rawL, vL)
			if lKind == "error" {
				recordExclusion(c.String(), "error", vL.Text)
			} else if lKind != "blank" && lKind != "formulaEmpty" {
				lbl = vL.String()
			}
		}
		if sizeCol >= 0 {
			c := Cell{row, sizeCol}
			rawS, vS := read(c)
			sKind := chartValueType(rawS, vS)
			if sKind == "number" {
				if !mapFinite(vS.Num) || vS.Num < 0 {
					return nil, "", "", nil, fmt.Errorf("%s: marker size must be finite and nonnegative", c)
				}
				s := vS.Num
				sz = &s
			} else if sKind != "blank" && sKind != "formulaEmpty" {
				recordExclusion(c.String(), sKind, vS.Text)
			}
		}
		return val, cat, lbl, sz, nil
	}

	if m.Key != "" {
		// Joined GeoJSON region centroid mode.
		keyCol := ColumnIndex(m.Key)
		keys := make([]string, nRows)
		rowRefs := make([]string, nRows)
		rowVals := make([]*float64, nRows)
		rowCats := make([]string, nRows)
		rowLabels := make([]string, nRows)
		rowSizes := make([]*float64, nRows)

		for row := first; row <= r.End.Row; row++ {
			i := row - first
			if i%256 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			kCell := Cell{row, keyCol}
			rowRefs[i] = kCell.String()
			rawK, vK := read(kCell)
			kKind := chartValueType(rawK, vK)
			if kKind == "error" {
				recordExclusion(kCell.String(), "error", vK.Text)
			} else if kKind != "blank" && kKind != "formulaEmpty" {
				ks := vK.String()
				if !validMapText(ks, 256) {
					return fmt.Errorf("%s: invalid map lookup key", kCell)
				}
				keys[i] = ks
			}
			val, cat, lbl, sz, err := readExtras(row)
			if err != nil {
				return err
			}
			rowVals[i], rowCats[i], rowLabels[i], rowSizes[i] = val, cat, lbl, sz
		}
		// Reset zero/missing counters so applyJoinStats counts strictly from matched join records.
		summary.ZeroValueCount = 0
		summary.MissingValueCount = 0
		joined, err := loaded.entry.ds.Join(ctx, keys)
		if err != nil {
			return err
		}
		applyJoinStats(joined, rowRefs, rowVals, rowCats, valCol >= 0 || catCol >= 0, summary, sceneData)
		for fIdx, reg := range joined.Regions {
			if reg.Row < 0 || reg.Row >= nRows {
				continue
			}
			c := loaded.entry.centroids[fIdx]
			lbl := rowLabels[reg.Row]
			if lbl == "" {
				lbl = reg.Name
			}
			if lbl == "" {
				lbl = reg.ID
			}
			markers = append(markers, rawMarker{
				lon:      c.X,
				lat:      c.Y,
				ref:      rowRefs[reg.Row],
				label:    lbl,
				category: rowCats[reg.Row],
				val:      rowVals[reg.Row],
				size:     rowSizes[reg.Row],
			})
		}
	} else {
		// Direct WGS84 coordinate mode.
		latCol := ColumnIndex(m.Lat)
		lonCol := ColumnIndex(m.Lon)
		for row := first; row <= r.End.Row; row++ {
			if (row-first)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			latCell := Cell{row, latCol}
			lonCell := Cell{row, lonCol}
			rawLat, vLat := read(latCell)
			rawLon, vLon := read(lonCell)
			latKind := chartValueType(rawLat, vLat)
			lonKind := chartValueType(rawLon, vLon)
			if (latKind == "blank" || latKind == "formulaEmpty") && (lonKind == "blank" || lonKind == "formulaEmpty") {
				recordExclusion(latCell.String(), latKind, "")
				continue
			}
			if latKind == "error" {
				recordExclusion(latCell.String(), "error", vLat.Text)
				continue
			}
			if lonKind == "error" {
				recordExclusion(lonCell.String(), "error", vLon.Text)
				continue
			}
			if latKind != "number" || !mapFinite(vLat.Num) || math.Abs(vLat.Num) > 90 {
				return fmt.Errorf("%s: latitude must be a finite number in [-90, 90]", latCell)
			}
			if lonKind != "number" || !mapFinite(vLon.Num) || math.Abs(vLon.Num) > 180 {
				return fmt.Errorf("%s: longitude must be a finite number in [-180, 180]", lonCell)
			}
			val, cat, lbl, sz, err := readExtras(row)
			if err != nil {
				return err
			}
			if lbl == "" {
				lbl = fmt.Sprintf("%.4f, %.4f", vLat.Num, vLon.Num)
			}
			markers = append(markers, rawMarker{
				lon:      vLon.Num,
				lat:      vLat.Num,
				ref:      latCell.String(),
				label:    lbl,
				category: cat,
				val:      val,
				size:     sz,
			})
		}
		summary.MatchedCount = len(markers)
	}

	summary.MarkerCount = len(markers)
	if len(markers) == 0 {
		return nil
	}

	// Project all markers through geomaps for consistent wrapping and Mercator clamping.
	projected, err := projectPointsViaGeomaps(ctx, markers, view)
	if err != nil {
		return err
	}
	clusters := clusterProjectedMarkers(projected, markers, m.effectiveClusterRadius())
	summary.MarkerClusterCount = len(clusters)
	sceneData.clusters = clusters
	return nil
}

type projectedMarker struct {
	idx int
	pt  geomaps.Point
}

func projectPointsViaGeomaps(ctx context.Context, markers []rawMarker, view geomaps.View) ([]projectedMarker, error) {
	if len(markers) == 0 {
		return nil, nil
	}
	var buf bytes.Buffer
	buf.WriteString(`{"type":"FeatureCollection","features":[`)
	for i, mk := range markers {
		if i > 0 {
			buf.WriteByte(',')
		}
		fmt.Fprintf(&buf, `{"type":"Feature","id":"m%d","geometry":{"type":"Point","coordinates":[%s,%s]}}`,
			i, strconv.FormatFloat(mk.lon, 'g', 12, 64), strconv.FormatFloat(mk.lat, 'g', 12, 64))
	}
	buf.WriteString(`]}`)
	ds, err := geomaps.Import(ctx, buf.Bytes(), geomaps.Options{
		Attribution: geomaps.Attribution{Source: "markers", License: "internal", Version: "1"},
	})
	if err != nil {
		return nil, err
	}
	scene, err := ds.Project(ctx, view)
	if err != nil {
		return nil, err
	}
	out := make([]projectedMarker, 0, len(scene.Marks))
	for _, mk := range scene.Marks {
		if len(mk.Paths) > 0 && len(mk.Paths[0]) > 0 {
			out = append(out, projectedMarker{idx: mk.Feature, pt: mk.Paths[0][0]})
		}
	}
	return out, nil
}

func wrapDeltaLon(d float64) float64 {
	for d > 180 {
		d -= 360
	}
	for d <= -180 {
		d += 360
	}
	return d
}

// clusterProjectedMarkers groups overlapping or nearby projected markers
// deterministically in source order using a spatial hash grid of cell size radius.
func clusterProjectedMarkers(projected []projectedMarker, markers []rawMarker, radius float64) []MapMarkerCluster {
	if len(projected) == 0 {
		return nil
	}
	type clusterAcc struct {
		anchorX, anchorY float64
		anchorLon        float64
		sumX, sumY       float64
		sumLonDelta      float64
		sumLat           float64
		count            int
		firstLabel       string
		category         string
		mixedCat         bool
		hasVal           bool
		valSum           float64
		valOverflow      bool
		hasSize          bool
		sizeSum          float64
		sizeOverflow     bool
		refs             []string
	}
	cellSize := max(1.0, radius)
	r2 := radius * radius
	grid := map[[2]int][]int{}
	var accs []clusterAcc

	for _, pm := range projected {
		mk := markers[pm.idx]
		gx := int(math.Floor(pm.pt.X / cellSize))
		gy := int(math.Floor(pm.pt.Y / cellSize))
		best := -1
		bestD2 := r2 + 1
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				for _, cid := range grid[[2]int{gx + dx, gy + dy}] {
					a := &accs[cid]
					ddx := pm.pt.X - a.anchorX
					ddy := pm.pt.Y - a.anchorY
					d2 := ddx*ddx + ddy*ddy
					if d2 <= r2 && (best < 0 || d2 < bestD2 || (d2 == bestD2 && cid < best)) {
						best = cid
						bestD2 = d2
					}
				}
			}
		}
		if best < 0 {
			cid := len(accs)
			acc := clusterAcc{
				anchorX:     pm.pt.X,
				anchorY:     pm.pt.Y,
				anchorLon:   mk.lon,
				sumX:        pm.pt.X,
				sumY:        pm.pt.Y,
				sumLonDelta: 0,
				sumLat:      mk.lat,
				count:       1,
				firstLabel:  mk.label,
				category:    mk.category,
				refs:        []string{mk.ref},
			}
			if mk.val != nil {
				acc.hasVal = true
				acc.valSum = *mk.val
			}
			if mk.size != nil {
				acc.hasSize = true
				acc.sizeSum = *mk.size
			}
			accs = append(accs, acc)
			grid[[2]int{gx, gy}] = append(grid[[2]int{gx, gy}], cid)
			continue
		}
		a := &accs[best]
		a.sumX += pm.pt.X
		a.sumY += pm.pt.Y
		a.sumLonDelta += wrapDeltaLon(mk.lon - a.anchorLon)
		a.sumLat += mk.lat
		a.count++
		if mk.category != "" {
			if a.category == "" {
				a.category = mk.category
			} else if a.category != mk.category {
				a.mixedCat = true
			}
		}
		if mk.val != nil {
			a.hasVal = true
			nextVal := a.valSum + *mk.val
			if math.IsNaN(nextVal) || math.IsInf(nextVal, 0) {
				a.valOverflow = true
			} else {
				a.valSum = nextVal
			}
		}
		if mk.size != nil {
			a.hasSize = true
			nextSize := a.sizeSum + *mk.size
			if math.IsNaN(nextSize) || math.IsInf(nextSize, 0) {
				a.sizeOverflow = true
			} else {
				a.sizeSum = nextSize
			}
		}
		if len(a.refs) < maxClusterRefs {
			a.refs = append(a.refs, mk.ref)
		}
	}

	out := make([]MapMarkerCluster, len(accs))
	for i, a := range accs {
		n := float64(a.count)
		label := a.firstLabel
		if a.count > 1 {
			label = fmt.Sprintf("%s (+%d)", a.firstLabel, a.count-1)
		}
		cat := a.category
		if a.mixedCat {
			cat = "mixed"
		}
		hasVal := a.hasVal && !a.valOverflow && !math.IsNaN(a.valSum) && !math.IsInf(a.valSum, 0)
		cl := MapMarkerCluster{
			ID:       fmt.Sprintf("c%d", i),
			X:        a.sumX / n,
			Y:        a.sumY / n,
			Lon:      normalizeLon(a.anchorLon + a.sumLonDelta/n),
			Lat:      a.sumLat / n,
			Count:    a.count,
			Label:    label,
			Category: cat,
			HasValue: hasVal,
			Refs:     a.refs,
		}
		if hasVal {
			v := a.valSum
			cl.Value = &v
		}
		if a.hasSize && !a.sizeOverflow && !math.IsNaN(a.sizeSum) && !math.IsInf(a.sizeSum, 0) {
			s := a.sizeSum
			cl.Size = &s
		}
		out[i] = cl
	}
	return out
}

type rawArc struct {
	id            string
	ref           string
	fromName      string
	toName        string
	fromLon       float64
	fromLat       float64
	toLon         float64
	toLat         float64
	weight        float64
	category      string
	label         string
	directed      bool
	selfLink      bool
	datelineSplit bool
}

func buildArcMapScene(
	ctx context.Context,
	p *ChartPreview,
	m *MapOptions,
	loaded *loadedMapAsset,
	view geomaps.View,
	r Range,
	first int,
	read func(Cell) (string, Value),
	recordExclusion func(string, string, string),
	trackCategory func(string),
	summary *MapSummary,
	sceneData *mapSceneData,
) error {
	if loaded != nil {
		baseMarks, err := projectBasemapMarks(ctx, loaded, view, summary)
		if err != nil {
			return err
		}
		sceneData.marks = baseMarks
	}

	// Build exact feature ID -> index lookup when using key mode, honoring
	// geomaps duplicate-feature exclusion rules.
	featureIndex := map[string]int{}
	if m.FromKey != "" && loaded != nil {
		counts := map[string][]int{}
		for i, id := range loaded.entry.featureIDs {
			counts[id] = append(counts[id], i)
		}
		for i, id := range loaded.entry.featureIDs {
			idxs := counts[id]
			if len(idxs) > 1 {
				if i == idxs[0] {
					summary.DuplicateCount += len(idxs)
					sceneData.diagnostics = append(sceneData.diagnostics, MapDiagnostic{
						Code:    "duplicate-feature",
						ID:      id,
						Indices: slices.Clone(idxs),
					})
				}
				continue
			}
			featureIndex[id] = i
		}
	}

	wCol, catCol, lblCol := -1, -1, -1
	if m.Weight != "" {
		wCol = ColumnIndex(m.Weight)
	}
	if m.Category != "" {
		catCol = ColumnIndex(m.Category)
	}
	if m.Label != "" {
		lblCol = ColumnIndex(m.Label)
	}

	var arcs []rawArc
	for row := first; row <= r.End.Row; row++ {
		if (row-first)%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		weight := 1.0
		if wCol >= 0 {
			wCell := Cell{row, wCol}
			rawW, vW := read(wCell)
			wKind := chartValueType(rawW, vW)
			if wKind == "number" {
				if !mapFinite(vW.Num) || vW.Num < 0 {
					return fmt.Errorf("%s: arc weight must be finite and nonnegative", wCell)
				}
				weight = vW.Num
				p.include(weight)
				if weight == 0 {
					summary.ZeroValueCount++
				}
			} else if wKind == "blank" || wKind == "formulaEmpty" {
				summary.MissingValueCount++
				recordExclusion(wCell.String(), wKind, "")
				continue
			} else {
				recordExclusion(wCell.String(), wKind, vW.Text)
				continue
			}
		}
		var cat, lbl string
		if catCol >= 0 {
			c := Cell{row, catCol}
			rawC, vC := read(c)
			cKind := chartValueType(rawC, vC)
			if cKind == "error" {
				recordExclusion(c.String(), "error", vC.Text)
			} else if cKind != "blank" && cKind != "formulaEmpty" {
				cat = vC.String()
				trackCategory(cat)
			}
		}
		if lblCol >= 0 {
			c := Cell{row, lblCol}
			rawL, vL := read(c)
			lKind := chartValueType(rawL, vL)
			if lKind == "error" {
				recordExclusion(c.String(), "error", vL.Text)
			} else if lKind != "blank" && lKind != "formulaEmpty" {
				lbl = vL.String()
			}
		}

		var a rawArc
		a.id = fmt.Sprintf("a%d", row+1)
		a.weight = weight
		a.category = cat
		a.label = lbl
		a.directed = m.Directed

		if m.FromKey != "" {
			fCell := Cell{row, ColumnIndex(m.FromKey)}
			tCell := Cell{row, ColumnIndex(m.ToKey)}
			a.ref = fCell.String()
			rawF, vF := read(fCell)
			rawT, vT := read(tCell)
			fKind := chartValueType(rawF, vF)
			tKind := chartValueType(rawT, vT)
			if fKind == "error" || tKind == "error" {
				if fKind == "error" {
					recordExclusion(fCell.String(), "error", vF.Text)
				}
				if tKind == "error" {
					recordExclusion(tCell.String(), "error", vT.Text)
				}
				continue
			}
			fKey, tKey := "", ""
			if fKind != "blank" && fKind != "formulaEmpty" {
				fKey = vF.String()
			}
			if tKind != "blank" && tKind != "formulaEmpty" {
				tKey = vT.String()
			}
			if fKey == "" || tKey == "" {
				summary.MissingRowCount++
				refs := []string{}
				if fKey == "" {
					refs = append(refs, fCell.String())
				}
				if tKey == "" {
					refs = append(refs, tCell.String())
				}
				sceneData.diagnostics = append(sceneData.diagnostics, MapDiagnostic{
					Code:    "missing-row",
					Indices: []int{row - first},
					Refs:    refs,
				})
				continue
			}
			fIdx, okF := featureIndex[fKey]
			tIdx, okT := featureIndex[tKey]
			if !okF || !okT {
				if !okF {
					summary.UnmatchedRowCount++
					sceneData.diagnostics = append(sceneData.diagnostics, MapDiagnostic{
						Code:    "unmatched-row",
						ID:      fKey,
						Indices: []int{row - first},
						Refs:    []string{fCell.String()},
					})
				}
				if !okT {
					summary.UnmatchedRowCount++
					sceneData.diagnostics = append(sceneData.diagnostics, MapDiagnostic{
						Code:    "unmatched-row",
						ID:      tKey,
						Indices: []int{row - first},
						Refs:    []string{tCell.String()},
					})
				}
				continue
			}
			fc, tc := loaded.entry.centroids[fIdx], loaded.entry.centroids[tIdx]
			a.fromLon, a.fromLat = fc.X, fc.Y
			a.toLon, a.toLat = tc.X, tc.Y
			a.fromName = loaded.entry.featureNames[fIdx]
			if a.fromName == "" {
				a.fromName = fKey
			}
			a.toName = loaded.entry.featureNames[tIdx]
			if a.toName == "" {
				a.toName = tKey
			}
			a.selfLink = fIdx == tIdx
		} else {
			fLatCell := Cell{row, ColumnIndex(m.FromLat)}
			fLonCell := Cell{row, ColumnIndex(m.FromLon)}
			tLatCell := Cell{row, ColumnIndex(m.ToLat)}
			tLonCell := Cell{row, ColumnIndex(m.ToLon)}
			a.ref = fLatCell.String()

			coords := [4]struct {
				cell Cell
				isLat bool
			}{
				{fLatCell, true}, {fLonCell, false}, {tLatCell, true}, {tLonCell, false},
			}
			var vals [4]float64
			allBlank := true
			hasErr := false
			for _, spec := range coords {
				rawV, vV := read(spec.cell)
				kind := chartValueType(rawV, vV)
				if kind != "blank" && kind != "formulaEmpty" {
					allBlank = false
				}
				if kind == "error" {
					recordExclusion(spec.cell.String(), "error", vV.Text)
					hasErr = true
				}
			}
			if allBlank {
				recordExclusion(fLatCell.String(), "blank", "")
				continue
			}
			if hasErr {
				continue
			}
			for ci, spec := range coords {
				rawV, vV := read(spec.cell)
				kind := chartValueType(rawV, vV)
				limit := 180.0
				name := "longitude"
				if spec.isLat {
					limit = 90.0
					name = "latitude"
				}
				if kind != "number" || !mapFinite(vV.Num) || math.Abs(vV.Num) > limit {
					return fmt.Errorf("%s: %s must be a finite number in [-%g, %g]", spec.cell, name, limit, limit)
				}
				vals[ci] = vV.Num
			}
			a.fromLat, a.fromLon, a.toLat, a.toLon = vals[0], vals[1], vals[2], vals[3]
			a.fromName = fmt.Sprintf("%.2f,%.2f", a.fromLat, a.fromLon)
			a.toName = fmt.Sprintf("%.2f,%.2f", a.toLat, a.toLon)
			a.selfLink = math.Abs(a.fromLat-a.toLat) < 1e-9 && math.Abs(normalizeLon(a.toLon-a.fromLon)) < 1e-9
		}
		if !a.selfLink && math.Abs(a.toLon-a.fromLon) > 180 {
			a.datelineSplit = true
		}
		if wCol < 0 {
			p.include(weight)
		}
		arcs = append(arcs, a)
	}

	summary.ArcCount = len(arcs)
	summary.MatchedCount = len(arcs)
	for _, a := range arcs {
		if a.selfLink {
			summary.SelfLinkCount++
		}
		if a.datelineSplit {
			summary.DatelineSplitCount++
		}
	}
	if len(arcs) == 0 {
		return nil
	}

	projectedArcs, err := projectArcsViaGeomaps(ctx, arcs, view)
	if err != nil {
		return err
	}
	sceneData.arcs = projectedArcs
	return nil
}

// buildArcSubPolylines builds ordered curved WGS84 polylines along the shortest
// longitude path, splitting cleanly at the viewport antimeridian seam so
// traversal order (origin -> destination) is always preserved and arcs never
// slash across the entire map.
func buildArcSubPolylines(a rawArc, view geomaps.View) [][]geomaps.Point {
	dLon := a.toLon - a.fromLon
	if dLon > 180 {
		dLon -= 360
	} else if dLon < -180 {
		dLon += 360
	}
	dLat := a.toLat - a.fromLat
	chord := math.Hypot(dLon, dLat)
	latLimit := 89.5
	if view.Projection == geomaps.Mercator {
		latLimit = 84.5
	}
	archAmp := min(chord*0.14, 18.0)
	archSign := 1.0
	if (a.fromLat+a.toLat)/2 > 45 {
		archSign = -1.0
	}

	const steps = 16
	pts := make([]geomaps.Point, steps+1)
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		uLon := a.fromLon + t*dLon
		lat := a.fromLat + t*dLat + archSign*archAmp*math.Sin(math.Pi*t)
		lat = max(-latLimit, min(latLimit, lat))
		pts[i] = geomaps.Point{X: uLon, Y: lat}
	}

	// Shift unwrapped polyline into the viewport center's 360° window so we can
	// test exact crossings of the viewport antimeridian (centerLon ± 180°).
	seamLo := view.Longitude - 180.0
	seamHi := view.Longitude + 180.0
	baseShift := 360.0 * math.Round((view.Longitude-pts[0].X)/360.0)
	for i := range pts {
		pts[i].X += baseShift
	}

	var subs [][]geomaps.Point
	cur := []geomaps.Point{{X: normalizeLon(pts[0].X), Y: pts[0].Y}}
	for i := 1; i < len(pts); i++ {
		prev := pts[i-1]
		next := pts[i]
		// Check crossing seamHi (eastward) or seamLo (westward).
		if prev.X <= seamHi && next.X > seamHi {
			t := (seamHi - prev.X) / (next.X - prev.X)
			cLat := prev.Y + t*(next.Y-prev.Y)
			cur = append(cur, geomaps.Point{X: normalizeLon(seamHi - 1e-6), Y: cLat})
			if len(cur) >= 2 {
				subs = append(subs, cur)
			}
			// Shift remaining points by -360 so next enters from seamLo.
			for j := i; j < len(pts); j++ {
				pts[j].X -= 360.0
			}
			next = pts[i]
			cur = []geomaps.Point{
				{X: normalizeLon(seamLo + 1e-6), Y: cLat},
				{X: normalizeLon(next.X), Y: next.Y},
			}
			continue
		}
		if prev.X >= seamLo && next.X < seamLo {
			t := (seamLo - prev.X) / (next.X - prev.X)
			cLat := prev.Y + t*(next.Y-prev.Y)
			cur = append(cur, geomaps.Point{X: normalizeLon(seamLo + 1e-6), Y: cLat})
			if len(cur) >= 2 {
				subs = append(subs, cur)
			}
			for j := i; j < len(pts); j++ {
				pts[j].X += 360.0
			}
			next = pts[i]
			cur = []geomaps.Point{
				{X: normalizeLon(seamHi - 1e-6), Y: cLat},
				{X: normalizeLon(next.X), Y: next.Y},
			}
			continue
		}
		cur = append(cur, geomaps.Point{X: normalizeLon(next.X), Y: next.Y})
	}
	if len(cur) >= 2 {
		subs = append(subs, cur)
	}
	return subs
}

func projectArcsViaGeomaps(ctx context.Context, arcs []rawArc, view geomaps.View) ([]MapArc, error) {
	type featureTag struct {
		arcIdx int
		isSelf bool
	}
	var tags []featureTag
	var buf bytes.Buffer
	buf.WriteString(`{"type":"FeatureCollection","features":[`)

	for i, a := range arcs {
		if a.selfLink {
			if len(tags) > 0 {
				buf.WriteByte(',')
			}
			fmt.Fprintf(&buf, `{"type":"Feature","id":"f%d","geometry":{"type":"Point","coordinates":[%s,%s]}}`,
				len(tags), strconv.FormatFloat(a.fromLon, 'g', 12, 64), strconv.FormatFloat(a.fromLat, 'g', 12, 64))
			tags = append(tags, featureTag{arcIdx: i, isSelf: true})
			continue
		}
		subs := buildArcSubPolylines(a, view)
		for _, sub := range subs {
			if len(tags) > 0 {
				buf.WriteByte(',')
			}
			fmt.Fprintf(&buf, `{"type":"Feature","id":"f%d","geometry":{"type":"LineString","coordinates":[`, len(tags))
			for j, pt := range sub {
				if j > 0 {
					buf.WriteByte(',')
				}
				fmt.Fprintf(&buf, `[%s,%s]`, strconv.FormatFloat(pt.X, 'g', 12, 64), strconv.FormatFloat(pt.Y, 'g', 12, 64))
			}
			buf.WriteString(`]}}`)
			tags = append(tags, featureTag{arcIdx: i, isSelf: false})
		}
	}
	buf.WriteString(`]}`)

	out := make([]MapArc, len(arcs))
	for i, a := range arcs {
		out[i] = MapArc{
			ID:            a.id,
			Ref:           a.ref,
			From:          a.fromName,
			To:            a.toName,
			Label:         a.label,
			Category:      a.category,
			Weight:        a.weight,
			Directed:      a.directed,
			SelfLink:      a.selfLink,
			DatelineSplit: a.datelineSplit,
		}
	}
	if len(tags) == 0 {
		return out, nil
	}
	ds, err := geomaps.Import(ctx, buf.Bytes(), geomaps.Options{
		Attribution: geomaps.Attribution{Source: "arcs", License: "internal", Version: "1"},
	})
	if err != nil {
		return nil, err
	}
	scene, err := ds.Project(ctx, view)
	if err != nil {
		return nil, err
	}
	for _, mk := range scene.Marks {
		tag := tags[mk.Feature]
		dst := &out[tag.arcIdx]
		if tag.isSelf {
			if dst.Anchor == nil && len(mk.Paths) > 0 && len(mk.Paths[0]) > 0 {
				pt := mk.Paths[0][0]
				dst.Anchor = &pt
			}
			continue
		}
		for _, pathPts := range mk.Paths {
			if len(pathPts) >= 2 {
				dst.Segments = append(dst.Segments, pathPts)
			}
		}
	}
	return out, nil
}

func finishMapPreview(p *ChartPreview, colCount int) {
	scope := p.Range
	if len(scope) > 32 {
		scope = fmt.Sprintf("%d selected columns", colCount)
	}
	ms := p.Map
	switch ms.Kind {
	case "geomap":
		p.Summary = fmt.Sprintf("%s · %d of %d features matched · %s zoom %.1f", scope, ms.MatchedCount, ms.FeatureCount, ms.Projection, ms.Zoom)
	case "markermap":
		p.Summary = fmt.Sprintf("%s · %d markers in %d clusters · %s zoom %.1f", scope, ms.MarkerCount, ms.MarkerClusterCount, ms.Projection, ms.Zoom)
	case "arcmap":
		p.Summary = fmt.Sprintf("%s · %d arcs · %s zoom %.1f", scope, ms.ArcCount, ms.Projection, ms.Zoom)
		if ms.DatelineSplitCount > 0 {
			p.Summary += fmt.Sprintf(" · %d dateline-split", ms.DatelineSplitCount)
		}
		if ms.SelfLinkCount > 0 {
			p.Summary += fmt.Sprintf(" · %d self-links", ms.SelfLinkCount)
		}
	}
	if p.Header {
		p.Summary += " · first row is a header"
	}
	if ms.DuplicateCount > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d duplicate keys excluded from map join.", ms.DuplicateCount))
	}
	if ms.UnmatchedRowCount > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d source rows did not match any map feature.", ms.UnmatchedRowCount))
	}
	if ms.UnmatchedFeatureCount > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d map features have no matching row.", ms.UnmatchedFeatureCount))
	}
	if ms.TinyPolygonCount > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d sub-pixel polygons shown with locator targets.", ms.TinyPolygonCount))
	}
	if ms.DiagnosticCount > len(ms.Diagnostics) {
		p.Warnings = append(p.Warnings, fmt.Sprintf("First %d map diagnostics shown in summary. Read scene pages for all %d.", len(ms.Diagnostics), ms.DiagnosticCount))
	}
}

func chunkMapDiagnostics(diags []MapDiagnostic) []MapDiagnostic {
	const maxDiagIndices = 2048
	if len(diags) == 0 {
		return nil
	}
	out := make([]MapDiagnostic, 0, len(diags))
	for _, d := range diags {
		if len(d.Indices) <= maxDiagIndices {
			out = append(out, d)
			continue
		}
		for start := 0; start < len(d.Indices); start += maxDiagIndices {
			end := min(len(d.Indices), start+maxDiagIndices)
			chunk := MapDiagnostic{
				Code:    d.Code,
				ID:      d.ID,
				Indices: slices.Clone(d.Indices[start:end]),
			}
			if start == 0 && len(d.Refs) > 0 {
				chunk.Refs = slices.Clone(d.Refs)
			}
			out = append(out, chunk)
		}
	}
	return out
}

func chunkMapMarks(marks []MapRegionMark) []MapRegionMark {
	if len(marks) == 0 {
		return nil
	}
	out := make([]MapRegionMark, 0, len(marks))
	for _, mk := range marks {
		totalPts := 0
		for _, pathPts := range mk.Paths {
			totalPts += len(pathPts)
		}
		if totalPts <= maxMarkChunkPoints {
			out = append(out, mk)
			continue
		}
		// Split large polygons ring-by-ring and point-chunk-by-point-chunk so
		// every single item fits comfortably below MaxMapPageBytes.
		for rIdx, ring := range mk.Paths {
			if len(ring) <= maxMarkChunkPoints {
				chunk := mk
				chunk.Paths = [][]geomaps.Point{ring}
				chunk.PathOffset = rIdx
				chunk.PointOffset = 0
				chunk.PointTotal = len(ring)
				chunk.Continued = rIdx < len(mk.Paths)-1
				out = append(out, chunk)
				continue
			}
			for start := 0; start < len(ring); start += maxMarkChunkPoints {
				end := min(len(ring), start+maxMarkChunkPoints)
				chunk := mk
				chunk.Paths = [][]geomaps.Point{ring[start:end]}
				chunk.PathOffset = rIdx
				chunk.PointOffset = start
				chunk.PointTotal = len(ring)
				chunk.Continued = end < len(ring) || rIdx < len(mk.Paths)-1
				out = append(out, chunk)
			}
		}
	}
	return out
}

func (m *mapSceneData) cacheBytes() int64 {
	if m == nil {
		return 0
	}
	n := int64(4096)
	for _, mk := range m.marks {
		n += int64(160 + len(mk.ID) + len(mk.Name) + len(mk.Label) + len(mk.Ref) + len(mk.Category))
		for _, pathPts := range mk.Paths {
			n += int64(32 + len(pathPts)*16)
		}
	}
	n += int64(len(m.pagedMarks) * 128)
	for _, cl := range m.clusters {
		n += int64(160 + len(cl.ID) + len(cl.Label) + len(cl.Category) + len(cl.Refs)*16)
	}
	for _, arc := range m.arcs {
		n += int64(180 + len(arc.ID) + len(arc.Ref) + len(arc.From) + len(arc.To) + len(arc.Label) + len(arc.Category))
		for _, seg := range arc.Segments {
			n += int64(24 + len(seg)*16)
		}
	}
	for _, d := range m.diagnostics {
		n += int64(96 + len(d.Code) + len(d.ID) + len(d.Indices)*8 + len(d.Refs)*16)
	}
	return n
}

func (m *mapSceneData) totalItems() int {
	return len(m.pagedMarks) + len(m.clusters) + len(m.arcs) + len(m.diagnostics)
}

func (m *mapSceneData) itemByteEstimate(idx int) int {
	nMarks := len(m.pagedMarks)
	if idx < nMarks {
		mk := m.pagedMarks[idx]
		est := 220 + len(mk.ID) + len(mk.Name) + len(mk.Label) + len(mk.Ref) + len(mk.Category)
		for _, pathPts := range mk.Paths {
			est += 8 + len(pathPts)*36
		}
		return est
	}
	idx -= nMarks
	if idx < len(m.clusters) {
		cl := m.clusters[idx]
		return 240 + len(cl.ID) + len(cl.Label) + len(cl.Category) + len(cl.Refs)*12
	}
	idx -= len(m.clusters)
	if idx < len(m.arcs) {
		a := m.arcs[idx]
		est := 240 + len(a.ID) + len(a.Ref) + len(a.From) + len(a.To) + len(a.Label) + len(a.Category)
		for _, seg := range a.Segments {
			est += 8 + len(seg)*36
		}
		return est
	}
	idx -= len(m.arcs)
	d := m.diagnostics[idx]
	return 120 + len(d.Code) + len(d.ID) + len(d.Indices)*8 + len(d.Refs)*12
}

func cloneMapMark(mk MapRegionMark) MapRegionMark {
	out := mk
	if mk.Value != nil {
		v := *mk.Value
		out.Value = &v
	}
	if mk.Locator != nil {
		pt := *mk.Locator
		out.Locator = &pt
	}
	if len(mk.Paths) > 0 {
		out.Paths = make([][]geomaps.Point, len(mk.Paths))
		for i, p := range mk.Paths {
			out.Paths[i] = slices.Clone(p)
		}
	}
	return out
}

func cloneMapCluster(cl MapMarkerCluster) MapMarkerCluster {
	out := cl
	if cl.Value != nil {
		v := *cl.Value
		out.Value = &v
	}
	if cl.Size != nil {
		s := *cl.Size
		out.Size = &s
	}
	out.Refs = slices.Clone(cl.Refs)
	return out
}

func cloneMapArc(a MapArc) MapArc {
	out := a
	if a.Anchor != nil {
		pt := *a.Anchor
		out.Anchor = &pt
	}
	if len(a.Segments) > 0 {
		out.Segments = make([][]geomaps.Point, len(a.Segments))
		for i, seg := range a.Segments {
			out.Segments[i] = slices.Clone(seg)
		}
	}
	return out
}

func cloneMapDiagnostic(d MapDiagnostic) MapDiagnostic {
	out := d
	out.Indices = slices.Clone(d.Indices)
	out.Refs = slices.Clone(d.Refs)
	return out
}

func (p *ChartPreview) matchesMapOptions(c Chart) bool {
	if p == nil || p.geoMap == nil || p.Map == nil {
		return false
	}
	if p.geoMap.kind != c.Type {
		return false
	}
	return reflect.DeepEqual(p.geoMap.options, c.Map)
}

// MapPage returns a byte-bounded, independent copy of the computed map scene
// starting at offset in [0, TotalItems]. Every returned page marshals strictly
// within MaxMapPageBytes (220 KiB < 224 KiB bridge cap).
func (p *ChartPreview) MapPage(ctx context.Context, sequence, offset int) (MapScenePage, error) {
	if err := ctx.Err(); err != nil {
		return MapScenePage{}, err
	}
	if p == nil || p.geoMap == nil || p.Map == nil {
		return MapScenePage{}, fmt.Errorf("chart preview does not contain a map scene")
	}
	totalItems := p.geoMap.totalItems()
	if sequence < 0 || offset < 0 || offset > totalItems {
		return MapScenePage{}, fmt.Errorf("expected a nonnegative sequence and valid map offset")
	}
	baseSummary := *p.Map
	// Keep page envelope lean: full diagnostics stream at the end of TotalItems,
	// so omit duplicated diagnostics from each page's Summary copy when offset > 0.
	if offset > 0 {
		baseSummary.Diagnostics = nil
	} else if len(baseSummary.Diagnostics) > 0 {
		baseSummary.Diagnostics = slices.Clone(baseSummary.Diagnostics)
	}
	baseSummary.Categories = slices.Clone(baseSummary.Categories)

	base := MapScenePage{
		Sequence:   sequence,
		Offset:     offset,
		TotalItems: totalItems,
		Summary:    baseSummary,
	}
	if offset == totalItems {
		return base, nil
	}

	headerRaw, err := json.Marshal(base)
	if err != nil {
		return MapScenePage{}, err
	}
	budget := MaxMapPageBytes - len(headerRaw) - 512
	end := offset
	for end < totalItems {
		est := p.geoMap.itemByteEstimate(end)
		if end > offset && budget-est < 0 {
			break
		}
		budget -= est
		end++
		if end-offset >= 512 {
			break
		}
	}

	nMarks := len(p.geoMap.pagedMarks)
	nClusters := len(p.geoMap.clusters)
	nArcs := len(p.geoMap.arcs)

	for {
		if err := ctx.Err(); err != nil {
			return MapScenePage{}, err
		}
		page := base
		if end < totalItems {
			next := end
			page.NextOffset = &next
		}

		// Slice marks [0, nMarks)
		mStart := min(offset, nMarks)
		mEnd := min(end, nMarks)
		if mStart < mEnd {
			page.Marks = make([]MapRegionMark, mEnd-mStart)
			for i := mStart; i < mEnd; i++ {
				page.Marks[i-mStart] = cloneMapMark(p.geoMap.pagedMarks[i])
			}
		}
		// Slice clusters [nMarks, nMarks+nClusters)
		cStart := max(0, min(offset-nMarks, nClusters))
		cEnd := max(0, min(end-nMarks, nClusters))
		if cStart < cEnd {
			page.Clusters = make([]MapMarkerCluster, cEnd-cStart)
			for i := cStart; i < cEnd; i++ {
				page.Clusters[i-cStart] = cloneMapCluster(p.geoMap.clusters[i])
			}
		}
		// Slice arcs [nMarks+nClusters, nMarks+nClusters+nArcs)
		arcBase := nMarks + nClusters
		aStart := max(0, min(offset-arcBase, nArcs))
		aEnd := max(0, min(end-arcBase, nArcs))
		if aStart < aEnd {
			page.Arcs = make([]MapArc, aEnd-aStart)
			for i := aStart; i < aEnd; i++ {
				page.Arcs[i-aStart] = cloneMapArc(p.geoMap.arcs[i])
			}
		}
		// Slice diagnostics [arcBase+nArcs, totalItems)
		diagBase := arcBase + nArcs
		dStart := max(0, offset-diagBase)
		dEnd := max(0, end-diagBase)
		if dStart < dEnd {
			page.Diagnostics = make([]MapDiagnostic, dEnd-dStart)
			for i := dStart; i < dEnd; i++ {
				page.Diagnostics[i-dStart] = cloneMapDiagnostic(p.geoMap.diagnostics[i])
			}
		}

		raw, err := json.Marshal(page)
		if err != nil {
			return MapScenePage{}, err
		}
		if err := ctx.Err(); err != nil {
			return MapScenePage{}, err
		}
		if len(raw) <= MaxMapPageBytes {
			return page, nil
		}
		if end-offset <= 1 {
			return MapScenePage{}, fmt.Errorf("map item %d exceeds the page byte limit", offset)
		}
		end = offset + (end-offset)/2
	}
}
