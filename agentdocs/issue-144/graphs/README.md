# Edzet Native Graph Charts (`network`, `sankey`, `alluvial`, `chord`)

Backend integration of `edzet/internal/spreadsheets/graphlayout` into Edzet's spreadsheet chart model, preview/job cache, static SVG exporter, XLSX loss reporter, desktop bridge, and MCP toolset (Issue #144).

## Chart Types and Input Roles

All four graph types live in `ChartCapabilities()` under family `"graph"` with `GraphChart(kind)` as the capability helper. Graph charts are column-oriented (`orientation: "rows"` is rejected) and support contiguous or disjoint A1 column spans (`A1:C20` or `A1:B20,E1:E20`), `sourceSheet`, `extend`, and `theme`.

| Type | Label | Variant | Roles | `GraphOptions` Fields |
| --- | --- | --- | --- | --- |
| `network` | Network | `network` | `source`, `target`, `weight?` | `source`, `target`, `weight` (optional; omitted = `1`), `nodeRange`, `nodeSheet`, `nodeId`, `nodeLabel`, `layout` (`force` default, `radial`, `packed`), `seed` (`0..uint32 max`), `iterations` (`0` -> `64` or `1..200` for `force`; `0` for `radial`/`packed`), `directed` |
| `sankey` | Sankey | `flow` | `source`, `target`, `weight` | `source`, `target`, `weight` (required), `nodeRange`, `nodeSheet`, `nodeId`, `nodeLabel` |
| `alluvial` | Alluvial | `stages` | `stage+`, `weight` | `stages` (2–64 ordered uppercase column letters), `weight` (required) |
| `chord` | Chord | `chord` | `source`, `target`, `weight` | `source`, `target`, `weight` (required), `nodeRange`, `nodeSheet`, `nodeId`, `nodeLabel`, `directed` |

## Strict Validation Rules (`chart_contract.go` / `graph.go`)

- Non-graph charts reject any non-nil `chart.Graph`.
- Graph charts require a non-nil `chart.Graph` and reject `orientation: "rows"`, `scale`, `stacking`, `spacing`, `hideMarkers`, `points`, `series`, `primaryTitle`, `secondaryTitle`, `radar`, `market`, `subtotals`, `distribution`, and `extra["graph"]`.
- Every bound column (`source`, `target`, `weight`, `stages[i]`) must be a canonical uppercase column letter inside `chart.Range` with no overlapping roles.
- `alluvial` rejects `source`, `target`, `nodeRange`, `nodeSheet`, `nodeId`, `nodeLabel`, `layout`, `seed`, `iterations`, and `directed`.
- `sankey` and `chord` reject `layout`, `seed`, and `iterations`; `sankey` also rejects `directed`.
- `network` validates `layout` in `{"", "force", "radial", "packed"}`, `seed <= math.MaxUint32`, `iterations` in `0..200` for force and `0` for radial/packed.
- `nodeRange` must be a single contiguous A1 rectangle (optional `nodeSheet` validated as a sheet name); `nodeId` defaults to the first column of `nodeRange`; `nodeLabel` (optional) must lie inside `nodeRange` and be distinct from `nodeId`.
- `#REF!` repairable cards survive `Workbook.Validate()` after a source sheet deletion.

## Data Semantics: Exclusions, Imbalance, Dangling IDs, and Cycles

- **Formulas and fingerprints:** All edge/path and optional node-table cells are evaluated with a single `Evaluator` snapshot; raw inputs, evaluated formula values, and all `GraphOptions` fields feed `ChartPreview.Fingerprint`.
- **Real zeros vs. exclusions:** Numeric `0` weights are retained in topology and provenance. Blanks, empty formulas, text, booleans, and formula errors in edge/stage/weight cells are excluded with counts in `ChartPreview.Excluded` and cell-referenced entries in `ChartPreview.Diagnostics`.
- **Hard failures with cell references:** Negative or nonfinite weights fail immediately with their A1 cell reference. Overflowing totals, >512 nodes, >4,096 edges/transitions, and duplicate node IDs fail the request.
- **Explicit node tables & dangling endpoints:** When `nodeRange` is set, isolated nodes (`degree == 0`) are retained and counted in `GraphSummary.IsolatedCount`; any edge referencing an ID absent from `nodeRange` fails with the offending edge cell reference and missing node ID. When `nodeRange` is omitted, distinct nodes are derived deterministically from valid endpoints with first-occurrence cell references.
- **Sankey cycles:** Any cycle—including a zero-weight cycle—fails with the offending edge ID and cell reference (`cycle through edge "row:..." at "..."`).
- **Imbalance disclosure:** Internal Sankey/alluvial nodes where `|in - out| > 1e-12 * max(in, out)` are counted in `GraphSummary.ImbalancedCount`, reported in `ChartPreview.Warnings`, and highlighted in SVG with an explicit `Δ` (incoming − outgoing) callout and warning banner. No synthetic balancing links are ever added.

## Byte-Paged Scene Transfer and Bridge Bounds

- `ChartPreview.ProfileOnly()` strips the internal `graphSceneData` while retaining the compact, label-free `GraphSummary` (never exposing raw node labels in profiles).
- `ChartPreview.CacheBytes()` accounts for retained node/edge/link/sector memory under `app.ChartJobs`'s 32 MiB cache budget.
- `(p *ChartPreview) GraphPage(ctx, sequence, offset)` streams nodes `[0, NodeCount)` followed by edges/links `[NodeCount, NodeCount+EdgeCount)` as `GraphScenePage` copies strictly capped at **`MaxGraphPageBytes = 220 KiB`** (below `app.maxChartResponse = 224 KiB` and `MaxChartPageBytes = 248 KiB`), guaranteeing lossless multi-page reassembly across the desktop bridge (`SpreadsheetService.OpenChartJob` → `ReadChartGraphPage` → `ReleaseChartJob`).

## Static SVG & XLSX Export

- `graph_svg.go` renders self-contained, XML-valid, XSS-escaped SVG for all four graph types with `unicode-bidi="plaintext"` and `<tspan unicode-bidi="isolate">` for Thaana/RTL labels, uniform unit-square mapping and dashed isolated rings for `network`, cubic ribbons and imbalance callouts for `sankey`/`alluvial`, and clockwise-from-top annular sectors with directional tips for `chord`.
- `ChartSVG` verifies that `chart.Graph` matches the previewed options before exporting.
- `xlsx_chart_write.go` omits graph charts from editable XLSX drawings with a machine-readable `graph_chart` loss entry while preserving all source cells.

## Verification & Benchmarks

Measured with `go test -run '^$' -bench 'BenchmarkGraph' -benchmem ./internal/spreadsheets` on `darwin/arm64` (Apple M4), covering full workbook extraction, `graphlayout` computation, and complete byte-paged JSON serialization across all pages:

| Benchmark | Workload | Latency | Pages / Op | Max Encoded Page | Budget Limit | Allocs / Op |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| `network-force-512x4096` | 512 nodes, 4,096 edges (64 iters) | 65.1 ms | 6 | 173,405 B (169 KiB) | 220 KiB | 145,946 |
| `network-radial-512x4096` | 512 nodes, 4,096 edges | 17.6 ms | 6 | 173,112 B (169 KiB) | 220 KiB | 145,909 |
| `sankey-512x4096` | 512 nodes, 4,096 edges | 14.7 ms | 5 | 182,724 B (178 KiB) | 220 KiB | 147,096 |
| `chord-512x4096` | 512 nodes, 4,096 edges | 14.2 ms | 5 | 179,789 B (176 KiB) | 220 KiB | 145,802 |
| `alluvial-1024x5` | 1,024 rows × 5 stages (4,096 links) | 15.7 ms | 5 | 182,748 B (178 KiB) | 220 KiB | 99,614 |
