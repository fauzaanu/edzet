# Issue #144 · M4 Interactive Dashboards, Cross-Filtering & Story Steps (Go Backend)

This document records the Go backend contracts, safety invariants, and benchmark baselines for Edzet's interactive dashboards, slicers/timelines, cross-filtering, and narrative stories (issue #144 gates L36, L92, L98, L127, L139, L147, L239).

## Portable Schema & Persistence

`Sheet` (`internal/spreadsheets/model.go`) and `SheetMeta` (`internal/spreadsheets/format.go`) persist two versioned arrays in `.edzet` YAML frontmatter and stored workbook JSON headers:

- **`DashboardSpec` (`Schema: 1`)**: `ID`, `Title`, `Description`, `Panels`, `Controls`, `Links`, `Defaults`, and `Extra` (`yaml:",inline"` so unknown vendor/future extensions round-trip losslessly).
- **`StorySpec` (`Schema: 1`)**: `ID`, `Title`, `Description`, `Steps`, and `Extra` (`yaml:",inline"`).
- **Schema guard**: `Workbook.CheckDashboardVersions()` refuses writes when a saved dashboard or story uses an unsupported future schema version.
- **Workbook diffs (`internal/spreadsheets/diff.go`)**: `DiffWorkbooks` compares `Dashboards` and `Stories` explicitly, populating `ChangedDashboards`/`DashboardIDs`, `ChangedStories`/`StoryIDs`, and `TotalChangedDashboards`/`TotalChangedStories`, and marking dashboard-only or story-only edits as `"modified"` so they are never silently dropped.

### Panel & Control Kinds

| Construct | Supported Kinds | Key Semantics |
| --- | --- | --- |
| `DashboardPanel` | `chart`, `analysis`, `scorecard`, `gauge`, `table` | Grid coordinates (`Col`, `Row`, `ColSpan`, `RowSpan`), optional `AnalysisID` on `chart` for pivot-backed charts (including XY), explicit `RefitModels` flag. |
| `DashboardControl` | `slicer`, `timeline`, `range`, `measure` | Typed filter controls with optional `TargetPanelIDs`, `MultiSelect` enforcement, and `Private` session isolation. |
| `CrossFilterLink` | `oneWay`, `bidirectional` | Propagates brushed values, entity IDs, or source row refs across linked panels. |
| `StoryStep` | Ordered narrative frames | `DashboardID`, `TargetChartIDs`, `Selection`, `Camera` (`MapCameraStep` for offline map tours), `HighlightIDs`, `Caption`, `AltText`, `DurationMs`, `ReducedMotion`. |

## Feedback-Loop Cycle Prevention

`validateCrossFilterLinks` (`internal/spreadsheets/dashboard.go`) models every link edge `(u -> v, edgeID)` (adding both `(u -> v, edgeID)` and `(v -> u, edgeID)` for `"bidirectional"` links) and runs an exact polynomial-time BFS cycle check:

- Rejects self-loops (`A -> A`) immediately.
- Rejects opposing one-way pairs (`A -> B` + `B -> A`), duplicate/re-triggering bidirectional pairs (`A <-> B` + `B -> A`), and multi-hop cycles (`A -> B -> C -> A`, including bidirectional triangles) with an actionable error naming the exact cycle path (e.g., `cross-filter feedback loop detected: A -> B -> C -> A`).
- Allows valid DAGs (fan-out, diamond) and non-cyclic bidirectional links (`A <-> B`). At evaluation time, brush propagation uses visited-panel BFS strictly from explicit `SelectionState.Brushes` so a panel never re-triggers its own source.

## Evaluation, Formula Immutability & Refit Semantics

`EvaluateDashboard` evaluates all panels against a single read-only `NewEvaluator(wb)` snapshot and **never mutates any worksheet cell, formula, or saved `DashboardSpec.Defaults`**:

- **Session vs. defaults**: `activeSelection` overlays `spec.Defaults`; controls marked `Private: true` report active overrides in `SessionPrivateControlIDs` without writing back to `Defaults`. Setting `SelectionState.Reset = true` restores `spec.Defaults` (`UsingDefaults: true`).
- **Typed filtering**: Slicers match exact typed values (`text`, `number`, `bool`, `empty`); timelines filter UTC date serials (`StartSerial`/`EndSerial` or ISO `StartDate`/`EndDate`); numeric ranges filter `[Min, Max]`.
- **Transient filtered views**: Filtered charts (including XY scatter/bubble and pivot-backed charts) and filtered pivots/refit analyses run over ephemeral in-memory sheets populated with already-evaluated scalar values. Unrelated worksheet formulas remain untouched.
- **Explicit `RefitModels` contract**:
  - Every `DashboardPanelResult` discloses `FiltersApplied`, `RefitModels`, and `RefitApplied`.
  - Statistical/model analyses (`regression`, `model`, `forecast`, `hypothesis`, `summary`, `correlation`, `crosstab`) refit on filtered rows **only** when `RefitModels: true` (`RefitApplied: true`). When `RefitModels: false`, full-population estimates are preserved (`RefitApplied: false`) with an explicit warning while displayed group rows are filtered.
  - `pivot` analyses aggregate over the filtered rows dynamically.
- **Scorecard zero-baseline guard**: When baseline equals `0`, `ZeroBaseline: true` is set, `PercentDelta` stays `nil` (never `Inf`/`NaN`), and a warning is recorded.
- **Gauge status distinction**: Distinguishes `Status: "missing"` (no valid numeric observations, `Value: nil`) from `"over_limit"` (`value > max`), `"under_limit"` (`value < min`), and `"ok"`, alongside ordered threshold band resolution.
- **Table stability & paging**: Uses `slices.SortStableFunc` with typed `compareValues` ordering, preserves 1-based `SourceRow` references on every row after sorting, and enforces the `224 KiB` JSON envelope cap (`MaxDashboardResponseBytes`).

## Offline Export & Privacy Audit Guarantees

`RenderStorySequence` (`internal/spreadsheets/dashboard_export.go`) produces deterministic offline static SVG sequences and static HTML bundles:

- **Hidden & unselected column stripping**: Columns hidden via `sheet.Cols[col] <= 0` and columns omitted from panel/chart selections are stripped prior to rendering and enumerated in `ExportDataAudit.StrippedFields` (`HiddenColsClean: true`).
- **Zero scripts & zero remote fetches**: Emits strict `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:;">`, passes all dynamic text through XML/HTML escaping, uses `dir="auto"` / `<bdi>` for Thaana + English BiDi support, includes `@media (prefers-reduced-motion: reduce)` and `@media print` rules, and runs a tag/attribute static verifier (`verifySafeStaticExport`) confirming `ZeroScripts: true` and `ZeroRemoteURLs: true`.

## Service, Desktop & MCP Wiring

- **App (`internal/app/dashboards.go`)**: `ListDashboards`, `EvaluateDashboard`, `PreviewDashboard`, `ApplyDashboardChanges`, `RenderStoryFile`, and `Exports.ExportStory` with optimistic version checks, 64-char SHA-256 `previewHash`, atomic SQLite `dashboardReceipts` idempotency journal, before-snapshot undo revisions, and vault `.edzet` persistence.
- **Desktop (`internal/desktop/dashboards.go`)**: Exposes `ListDashboards`, `EvaluateDashboard`, `PreviewDashboard`, `ApplyDashboardChanges`, and `ExportStory` on `SpreadsheetService` (ready for `make bindings` after Wave 5 merges).
- **MCP (`internal/mcp/dashboards.go`, `follow.go`, `server.go`)**: Exposes `edzet_list_dashboards`, `edzet_evaluate_dashboard`, `edzet_preview_dashboard` (read-only), `edzet_apply_dashboard_changes`, and `edzet_export_story` (write/export, denied on read-only grants) with project-scope enforcement and coordinate-only live main-view follow.

## Measured Benchmarks

Measured on `darwin/arm64` (Apple M4) via `go test -bench='BenchmarkEvaluateDashboard' -benchmem -count=1 ./internal/spreadsheets -run '^$'`:

| Benchmark | Iterations | Latency | Memory / op | Allocs / op |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkEvaluateDashboard-10` | 38,587 | 29,474 ns/op (~0.03 ms) | 24,418 B/op | 562 allocs/op |
