# Edzet Offline Maps (Issue #144 · M3)

Edzet ships three native, strictly offline map chart types built on `internal/spreadsheets/geomaps`:

| Type | Label | Family | Variant | Role Bindings |
| --- | --- | --- | --- | --- |
| `geomap` | Projection map | `map` | `choropleth` | `key`, `value?`, `category?`, `label?` |
| `markermap` | Marker map | `map` | `markers` | (`lat`, `lon`) or `key`, plus `value?`, `category?`, `label?`, `size?` |
| `arcmap` | Arc map | `map` | `arcs` | (`fromLat`, `fromLon`, `toLat`, `toLon`) or (`fromKey`, `toKey`), plus `weight?`, `category?`, `label?`, `directed` |

All map rendering, joining, projection, clustering, dateline splitting, and SVG export run 100% offline with zero network requests, tile services, or external geocoders.

---

## Offline Presets & License / Attribution Ledger

Edzet never bundles proprietary or unlicensed political boundaries. Built-in presets in `internal/spreadsheets/geomap_presets.go` are original synthetic WGS84 GeoJSON fixtures licensed under Edzet's repository license (`AGPL-3.0-only`).

| Preset ID | Version | Features | Size | License | Source Notice | SHA-256 (`assetHash`) |
| --- | --- | --- | --- | --- | --- | --- |
| `edzet-islands-v1` (default) | `1` | 8 | 1,660 B | `AGPL-3.0-only (Edzet repository license)` | Edzet synthetic island archipelago fixture (not surveyed boundaries) | `39f0e8116c6c9030086a43bffc5c8f4260ea96ab53d03b5b4894da670246e0f2` |
| `edzet-regions-v1` | `1` | 8 | 1,421 B | `AGPL-3.0-only (Edzet repository license)` | Edzet synthetic world regions fixture (not surveyed boundaries) | `31c5cd2b1671108cc881f32fead7582a423c3187abdb3d291517d64e41dc7429` |

- `edzet-islands-v1` exercises exact leading-zero string IDs (`"001"`–`"008"`), mixed Thaana/English names (`"ރަށް A"`, `"Harbour މާލެ"`, `"އައްޑޫ South"`, `"Tiny Reef ކުޑަ"`), duplicate display names (`"ރަށް A"` on `"001"` and `"002"`), inner lagoon holes (even-odd fill), sub-pixel tiny islands (`<1px` at low zoom), and antimeridian-crossing/adjacent polygons.
- `edzet-regions-v1` covers wide longitudes, high latitudes (for Mercator clamping), and an antimeridian corridor for world choropleth, marker, and trans-Pacific arc maps.
- Attribution, license, source, dataset version, and SHA-256 `assetHash` are recorded in `MapSummary` on preview and rendered in every exported SVG footer.

---

## Local GeoJSON Authorization & Confinement

`internal/spreadsheets` performs zero filesystem I/O. Local GeoJSON files (`map.assetPath`) are resolved exclusively through an injected `spreadsheets.MapAssetLoader` provided by `internal/app/geomap.go`:

1. **Path validation before I/O (`ValidateMapAssetPath`)**: Rejects empty paths, absolute paths, Windows drive letters, backslashes, `..` / `.` segments, control characters, URL schemes (`://`), and extensions other than `.geojson` / `.json`.
2. **Project & sidebar confinement**: Requires the spreadsheet's project to be an open folder in the Edzet sidebar (`Workspace.SidebarFolder`) and enforces AI run project grants (`ai.GrantOptionsFromContext`). Unbound projects cannot read arbitrary disk paths (presets remain available).
3. **OS-level directory confinement (`os.OpenRoot`)**: Opens the project root with `os.OpenRoot(folder.Path)`, blocking path traversal and symlinks escaping the project root at the OS boundary.
4. **Regular file & 8 MiB size cap**: Rejects non-regular files and files exceeding `MaxMapAssetBytes` (`8 MiB = geomaps.MaxBytes`) via both `Stat()` and `io.LimitReader(..., MaxMapAssetBytes+1)`.
5. **Provenance verification**: Computes the SHA-256 digest of the loaded bytes. If `map.assetHash` is specified in the recipe, loading fails on mismatch; otherwise the digest is populated into `MapSummary.AssetHash`.
6. **Bounded in-memory dataset cache**: Parsed `*geomaps.Dataset` instances and unwrapped WGS84 feature centroids are cached in an LRU bounded to 16 entries / 32 MiB keyed by `(assetHash, idProperty, nameProperty, source, license, version)`, so interactive zoom/pan camera changes reuse decoded geometry without re-parsing GeoJSON.

---

## Join Diagnostics & True Zero vs. Missing Semantics

All region joins run through `geomaps.Dataset.Join`:

- **Exact key matching**: No trimming, case folding, display-name fallback, or fuzzy matching. Leading zeros in string keys (`"001"`) remain significant.
- **Counts from join, never visible marks**: `FeatureCount`, `MatchedCount`, `ZeroValueCount`, and `MissingValueCount` are computed strictly from `JoinResult.Regions`, independent of viewport clipping or zoom level.
- **True zero vs. missing values**: Blank or empty-formula value cells remain `HasValue: false, Value: nil` (`MissingValueCount`) and render in muted dashed no-data styling (`#e8edf2`). Numeric `0` cells preserve `HasValue: true, *Value == 0` (`ZeroValueCount`) and render on the active data scale with a solid border.
- **Full diagnostics**: Every `duplicate-feature`, `duplicate-row`, `unmatched-feature`, `unmatched-row`, and `missing-row` diagnostic is recorded with exact zero-based indices and A1 cell refs (capped at 16 in `MapSummary` and streamed in full through `MapScenePage`, with large index lists chunked to stay within page byte limits).

---

## Tiny-Island, Clustering & Antimeridian / Dateline Rules

- **Tiny polygons (`<1px`)**: Whenever `geomaps.Project` marks a clipped polygon `Tiny: true` (both projected dimensions `< 1px`), Edzet preserves the actual polygon outline `<path>` AND attaches an explicit visible vertex `Locator` (`*geomaps.Point`) rendered with a dashed target ring + dot so tiny islands remain visible and inspectable at low zoom, transitioning automatically to full unflagged outlines at higher zoom.
- **Even-odd polygon fill**: Multi-ring polygons (exterior + inner holes) render as a single `<path fill-rule="evenodd">`.
- **Thaana / mixed-script SVG labels**: Every text label uses `unicode-bidi="plaintext"` with `<tspan unicode-bidi="isolate">` and full XML escaping.
- **Marker clustering (`markermap`)**: All valid WGS84 coordinates (or joined region centroids) are projected through `geomaps` for consistent wrapping and Mercator clamping (`±85.05113°`). Invalid coordinates (`|lat| > 90`, `|lon| > 180`, nonfinite, non-numeric) are rejected with their exact A1 cell ref. Overlapping/nearby projected markers within `clusterRadius` (default `12px`) are grouped deterministically in source order via a spatial hash grid into `MapMarkerCluster` badges carrying exact `Count` and member cell `Refs`.
- **Antimeridian splitting & self-links (`arcmap`)**:
  - Shortest longitude delta wraps across `±180°` (`|toLon - fromLon| > 180` sets `DatelineSplit: true` and increments `DatelineSplitCount`).
  - Curved polylines split cleanly at the viewport antimeridian seam into ordered sub-polylines (`Segments[0]` origin → seam, `Segments[1]` seam → destination) and project through `geomaps`, never drawing a line across the interior of the map (e.g., Tokyo `139.7°E` → Honolulu `-157.8°W` exits the eastern edge and enters the western edge).
  - Self-links (`from == to`) are explicitly tagged `SelfLink: true`, counted in `SelfLinkCount`, and rendered as anchored loops.

---

## Camera Persistence, Byte-Paged Scenes & XLSX Loss

- **Camera persistence**: `Chart.Map` stores `projection`, `centerLon`, `centerLat`, `zoom`, `width`, `height`, `tolerance`, `scaleMode`, and `clusterRadius` in workbook YAML/JSON. `ChartChange` (`op: "patch"`) supports both full `MapOptions` replacement and camera-only partial patches without re-sending geometry source or column bindings.
- **Byte-paged bridge scenes (`MapScenePage`)**:
  - `ChartPreview.MapPage(ctx, sequence, offset)` (exposed via `app.ChartJobs.MapPage` and `desktop.SpreadsheetService.ReadChartMapPage`) guarantees every JSON-encoded page is strictly `<= MaxMapPageBytes` (`220 KiB < 224 KiB` desktop bridge cap).
  - Large single polygon rings (`> 1,500` projected positions) are pre-chunked via `(PathOffset, PointOffset, PointTotal, Continued)` so even 10k–100k-position polygons stream cleanly under `220 KiB` and reassemble bit-for-bit.
- **XLSX export**: `xlsx_chart_write.go` omits `geomap`, `markermap`, and `arcmap` with machine-readable loss code `map_chart` while preserving all workbook source cells intact.

---

## Verification & Benchmarks

Verified headlessly on macOS (`darwin/arm64`, Apple M4) with Go race detector enabled:

- **Tests**: `go test -race -count=1 ./internal/spreadsheets/... ./internal/app ./internal/desktop ./internal/mcp -run 'Map|Geo|Chart'` — **PASS**
- **Vet**: `go vet ./internal/spreadsheets/... ./internal/app ./internal/desktop ./internal/mcp` — **PASS**
- **Large polygon byte-paging test** (`10,000`-position ring at `tolerance=0` + `1,500` features): streamed `8` pages, max page JSON `196,573 B` (strictly `< 225,280 B` / `220 KiB` cap), exact ring & diagnostic reassembly verified.
- **Benchmark (`BenchmarkMapPreviewAndPage`, `10,000`-position polygon + `2,000` features, `tolerance=0.25`, preview + full byte-paged JSON streaming)**:

```text
goos: darwin
goarch: arm64
pkg: edzet/internal/spreadsheets
cpu: Apple M4
BenchmarkMapPreviewAndPage-10    205    7350242 ns/op    127845 max-page-bytes    7.000 pages/op    7765928 B/op    46938 allocs/op
```
