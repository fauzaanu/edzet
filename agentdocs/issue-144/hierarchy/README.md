# Issue 144 — M2 Hierarchy Charts (`treemap`, `sunburst`)

Acceptance tracking for `gates.md` L84, L111, and L140.

## Supported Chart Types & Roles

Registered in `internal/spreadsheets/chart_registry.go` (`HierarchyChart(kind string) bool`):

| Type | Label | Family | Variant | Roles |
|---|---|---|---|---|
| `treemap` | Treemap | `hierarchy` | `treemap` | `id`, `parent?`, `value`, `label?` |
| `sunburst` | Sunburst | `hierarchy` | `sunburst` | `id`, `parent?`, `value`, `label?` |

`Chart.Hierarchy` (`HierarchyOptions`):
- `id`: required uppercase column letter for stable node identity (≤ 256 UTF-8 bytes).
- `parent`: optional uppercase column letter for parent ID (blank marks root); mutually exclusive with `pathSep`.
- `value`: required uppercase column letter for finite nonnegative numeric values.
- `label`: optional uppercase column letter for display labels (≤ 1,024 UTF-8 bytes); repeated display labels remain distinct because identity is keyed by `id`.
- `sort`: `"source"` (default), `"descending"`, or `"ascending"` (stable tie-break by source order).
- `rootId`: optional drill-down root node ID; root-to-node `path` slices stay invariant across sort orders.
- `pathSep`: optional delimiter (≤ 16 UTF-8 bytes) when `parent == ""` to construct stable ancestor IDs from path strings.

## Invariants & Tolerances

- **Capacity caps:** max 2,048 nodes (`MaxHierarchyNodes`), max depth 16 (`MaxHierarchyDepth`), 256-byte IDs (`MaxHierarchyIDBytes`), 1,024-byte labels (`MaxHierarchyLabelBytes`).
- **Cycle rejection:** self-loops and multi-node cycles are rejected with the exact offending node ID, cycle chain, and worksheet cell `Ref`.
- **Missing parent & duplicate ID diagnostics:** missing parents fail with exact parent cell `Ref` and unknown parent ID; duplicate IDs fail citing both worksheet cell `Ref`s.
- **Parent total reconciliation:** blank internal node values are aggregated bottom-up with compensated summation (`graphSum`). Explicit internal node values are reconciled against the sum of children within `1e-9 * max(1, max(|explicit|, |childSum|))` or rejected with exact cell `Ref`.
- **Zero values & exclusions:** zero values are preserved (`ZeroCount`); negative/nonfinite values are rejected; blank leaves, errors, booleans, and non-numeric text are tracked in `Excluded` and `Diagnostics`.
- **Geometry exactness:**
  - `treemap`: Bruls–Huizing–van Wijk squarified rectangles in `[0, 1] × [0, 1]` with exact area proportionality `|W*H - value/total| ≤ 1e-12` and zero pairwise overlap.
  - `sunburst`: clockwise-from-top radial sectors with exact angular span `|(EndAngle - StartAngle) - 2π*(value/total)| ≤ 1e-12`.
- **Desktop IPC paging:** `ChartPreview.HierarchyPage` / `ChartJobs.HierarchyPage` / `SpreadsheetService.ReadChartHierarchyPage` strictly enforce `≤ 220 KiB` (`MaxHierarchyPageBytes < 224 KiB` bridge budget) with context cancellation.
- **SVG & XLSX:** `hierarchy_svg.go` produces XML-escaped, bidi-isolated (`unicode-bidi="isolate"`) Thaana/English SVG without external resources; `xlsx_chart_write.go` records explicit `hierarchy_chart` omission losses while retaining source cells.

## Verification Commands & Benchmarks

```bash
go test -race -count=1 ./internal/spreadsheets/... ./internal/app ./internal/desktop ./internal/mcp \
  -run 'Hierarchy|Treemap|Sunburst|Chart'
go vet ./internal/spreadsheets/... ./internal/app ./internal/desktop ./internal/mcp
go test -run='^$' -bench='BenchmarkHierarchy' -benchmem ./internal/spreadsheets
```

Measured on Apple M4 (`darwin/arm64`, 2,048 nodes across 16 branches):
- `BenchmarkHierarchyTreemap2048`: `3.03 ms/op`, `2.44 MiB/op`, `84,661 allocs/op`
- `BenchmarkHierarchySunburst2048`: `2.96 ms/op`, `2.31 MiB/op`, `83,435 allocs/op`
