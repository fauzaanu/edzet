# Edzet chart coverage · revision 1

Track [issue 144](https://github.com/fauzaanu/edzet/issues/144) against the 18 December 2026 snapshot. The ledger covers Sheets development. A milestone stays open until all its exit tests pass. A CSV row records the state of the comparison test, so an untested interchange route says nothing about whether a vendor supports the feature.

## Inventory

- [Acceptance checks](gates.md) retain the issue line numbers, including statistical validation, performance, offline maps, accessibility and export checks.
- [Variant ledger](variants.csv) keys rows by catalog, family, variant and platform. The [public chooser](https://app.flourish.studio/templates) yielded 572 labeled starter cards across 44 groups including 268 projection maps. Count only visible blueprint popup entries, including those inside expanded groups. Exclude unrelated template records. The roles are provisional family mappings from the issue. Every geography still needs independent provenance, rights and join evidence.
- The office comparison uses 80 variants across six target environments, from the [Excel](https://support.microsoft.com/en-us/excel/available-chart-types-in-office) and [Sheets](https://support.google.com/docs/answer/190718?hl=en) scope in the issue. Untested platforms stay unknown. Each route needs an independent producer, version, original fixture, expected semantics, observed losses and a negative test. Static export cannot establish editability.

## M0 evidence

| Change | Evidence | Outstanding |
|---|---|---|
| 0f154ea9 · schema 2, legacy bar migration, unknown chart keys, bounded history | TestChartMigration, TestChartOnlyHistory, TestChartValidation, TestChartOrderAndBoundedHistory, TestChartOnlyVaultResyncAndRestore | Older readers discard unfamiliar chart keys on write. Use a current Edzet build to edit schema 2. TestFutureChartCannotBeDroppedByOlderClient checks replacement and range writes. |
| 91438791 · full input profile | TestPreviewChartMixed reads internal/spreadsheets/testdata/chart_mixed.json. The RTL source ends at O203 with a spike of 90000. TestPreviewChartHeaderAndFingerprint exercises a precedent outside the source. | TestChartSVGDenseSpike and the last page of the source table cover this source. |

Ranges above 100,000 cells or 256 value columns receive a refusal before allocation. The profile reports all exclusion counts and up to 16 cell diagnostics. Gaps retain their reason. A pie uses the first value series and rejects negative weights. Filtering in the grid is temporary and does not change chart totals.

## Initial measurements

Apple M4 arm64, warm extraction only. The dense 203 × 15 Go profile took 0.820 ms/op with 160,223 B/op and 14,071 allocations. At 10,000 × 4 the profile took 12.095 ms/op with 2,161,230 B/op and 209,668 allocations. Reproduce with go test -bench Chart -benchmem ./internal/spreadsheets.

Node 26.0.0 with a cached evaluator, ten warmups and 30 repetitions. At 203 × 15, p95 rose from 0.114 ms to 0.143 ms and observed heap delta from 166,704 B to 249,104 B. At 10,001 × 5 p95 rose from 0.061 ms to 2.250 ms and heap delta from 63,744 B to 4,375,736 B. The previous implementation omitted the spike in both workloads. These figures exclude rendering, bridge and resident memory. The [renderer comparison](benchmark/README.md) retains Svelte SVG for the initial slice. Release budgets remain open.

## Integrated changes

| Revision | Scope | Evidence |
|---|---|---|
| c8bbc72d and 0bf10bdb | Static SVG, legend and exclusion references, revision history | ChartSVG tests validate hostile text, mixed errors and complete categories. History screenshots cover chart-only, mixed and cell-only diffs. |
| 5817294e and f977804f | Wails, hybrid and full MCP, scoped chart CRUD, authorization and live navigation | TestChartBindingsShareWorkspace, TestChartToolsFullStdio, TestChartToolsHybridAccessAndFollow, TestChartCatalogMatchesRegistry, TestChartAgentTurn. A batch follows its first target. |
| b1d39463 and c2391a3f | Manual edits, data table, repair, print, concurrent replay and rollback | 22 spreadsheet tests, 25 inspected browser states, TestChartConcurrentRetry, TestChartWriteRollsBackWithVault. App tests use a temporary real vault. The Chromium UI harness simulates the Wails boundary. |
| e3d9636c | SVG, Canvas, ECharts and Vega trials | 30 repetitions and 50 disposal cycles per case in headless Chromium and WebKit. The two external libraries remain confined to the comparison. |
| d94bf436 and bfb29531 | Combo axes, colors, linear trends and constant absolute errors | TestPatchOnlyRateMark, TestComboScalesAndExport, TestComboRefusesInvalidOverrides. Headless review of 17 inspector states and three static exports. Manual and tool cases both preserve the untouched axis. |

The first wave passed go test ./..., 685 frontend tests, Svelte checks, the Vite production build, macOS packaging and strict signing verification. Desktop chart navigation was exercised through a simulated bridge. Hardware and assistive technology measurements remain pending. No portal or online publishing is involved.

## Resuming

M1 is in progress. Check editable workbook interchange with independent fixtures, grouped and signed stacks, sparklines, multi-range binding, typed axes and the remaining office variants. Keep M2 through M5 and the cross-cutting gates open. The native registry in internal/spreadsheets/chart_registry.go feeds validation and MCP enumeration. Run go generate ./internal/spreadsheets after changing the registry and make bindings after a Go contract edit. Evidence from an individual module cannot establish full platform parity.
