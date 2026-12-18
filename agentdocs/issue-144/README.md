# Edzet chart coverage · revision 1

Track [issue 144](https://github.com/fauzaanu/edzet/issues/144) against the 18 December 2026 snapshot. The ledger covers Sheets development. A milestone stays open until all its exit tests pass. A CSV row records the state of the comparison test, so an untested interchange route says nothing about whether a vendor supports the feature.

[Chart editing and tool examples](../../docs/SPREADSHEET_CHARTS.md) · [Generated native options](native.md)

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

## M1 evidence

| Change | Evidence and remaining limits |
|---|---|
| e1605406, e6b9890f, 5624514e | Grouped and signed stacks, independent positive and negative percent denominators, stepped area and doughnut. The [interchange checks](xlsx/README.md) record unsupported conversions. |
| cef22162, 02703a6d | In-cell line, column, win/loss and bar calculations, print rendering, native XLSX sparkline groups where available. |
| fbd92723, d3fd1a96, 6866054f | Independent numeric X, Y and size fields, path and marker settings. Headless inspection covered 24 inspector states and five static exports. |
| 9ea17afb, 256a37f7, 3a9b69f7, b6284a64 | TestChartDisjointSource, 21 inspector and follow states, static column and pie exports. Same rows and ascending distinct columns only. The first span is highlighted. XY uses explicit role bindings within one rectangle. |
| 9bc4319d | Revision-bound job handles and pages, dirty cells, cancellation and eviction. M4, 30 samples. BenchmarkChartJobDesktop median 20.86 ms for 10,000 rows by five columns including SQLite, 2,048-row first page, JSON and release. The 78,427-byte response excludes native IPC. BenchmarkChartPage median 743.1 μs, 77,618 bytes. Fifty smaller cycles retained 59,856 live Go heap bytes. Cache admission is estimated and individual formulas cannot be interrupted mid-evaluation. |
| 205cd602, e8b9a846 | TestChartElapsed and four inspected SVG states. Date ties preserve row order. Connected line markers can be hidden while isolated points stay visible. Elapsed dates use days from 1899-12-30 starting at 1900-03-01. Independent day-axis and cache checks include repeated dates and missing values. |
| a766cb22, fc53573e, 6c220940 | Inspected 29 elapsed-axis and 24 desktop job states. The headless harness uses real compiled Go preview and page functions behind a simulated Wails transport. The inspector compares totals, headers and exclusions plus each viewed page with the grid before saving. Rendering stays local. Unopened pages are not individually compared. |
| ffabbcdb, ed501a27, 50b5ef73 | Palette, series and category colors. TestChartPointIdentity, TestChartPatchTheme, five structural change cases and the save/reopen harness. Reviewed five SVG and 22 inspector or card states. Category colors apply only to unique labels in bar, column, pie and doughnut charts. |
| dd52166a, d9be1887 | Independent readers verify native style IDs, RGB series and point fills. On reimport a fill equal to a generated palette color can become inherited. |
| 2e33da27 | TestChartValueAxisExport, TestChartPatchScale and numeric scale tests cover explicit bounds, positive log lines, ticks, overflow and clipping refusal. Four SVG states inspected. Applies to unstacked lines, areas, columns and bars. |
| 47515c0f, 449bc62f | Independent axis fixtures and 35 inspected UI states including rounding in the editor, saved card and print. Explicit scales on formula-dependent ranges receive an XLSX warning. |
| fc6ce4e0 | TestChartImageChromium and TestChartToolsFullStdio exercise 2× PNG and PDF with EDZET_TEST_CHART_RENDER=1 and EDZET_PDF_BROWSER pointing to a local headless Chromium shell. Six chart pairs inspected with pdftoppm and PNG, including RTL. Text extracted with pdftotext, no embedded raster images reported by pdfimages. Chromium page height rounding reached 0.12 pt. Eight export UI states reviewed using mock native save dialogs. |
| 84866dfe, d996fc38, 4b4c3ce3 | TestComboStackedAreas and independent XLSX groups, three SVG exports and 24 inspector states. Stacked areas accumulate by axis and sign, preserving the original values for lookup. Stacked area trends and errors are refused. |
| 8dd73865, a2369424, 6f4a7630 | TestChartCrossSheetLifecycle, hybrid permission and follow tests, 22 inspector states. A dirty third-tab precedent updates the chart. Native tab deletion survives name reuse as a broken reference. |
| 07f9571e, f30ed892, 1734d043 | TestChartOrientationRowDrillAndReopen and four other row-mode tests including XFD and physical source errors. Inspected ten SVG exports. A row series requires a contiguous rectangle. |
| 693d835e | TestChartGrowth, TestChartGrowthXY and TestXLSXMaterializesOnlyResolvedExtent. Nine independent fixture suites verified 37 editable conversions from shortened ranges. Strict XLSX refuses to discard future growth. |

The row inspector in a5df78f8 passed 64 targeted tests with the spreadsheet engine, job client and structural editor. The 35 inspected states include keyboard navigation to H8 on a second tab and to an error at B3 locally.

The native L79 case uses TestSignedChartStacks and TestChartStackOverflow, L81 uses TestComboScalesAndExport, TestPatchOnlyRateMark and TestComboStackedAreas, and L82 uses TestXYBindingsAndArea and TestXYMissingRolesHaveExactReferences. The platform ledger stays separate.

The chooser rows marked partial link to family-level fixtures. They record native operations and keep exact starter parity open. Office platform tests remain unknown until tested in those environments.

## M2 verified increments

- 88493733 and 5aebf282 add the paged desktop bridge, saved recipes, history and analysis inspector. Reviewed 46 inspector states under _analysis and three history states under _history. The desktop tests used a simulated bridge backed by the compiled Go engine.
- 15625c7a adds scoped read tools, atomic recipe operations and live follow. TestSavedAnalysisStdio and TestChartToolsHybridAccessAndFollow cover discovery, access and bounded range events.
- 23ac97b2 adds grouped simple regression. The [regression checks](regression/README.md) include R fits, log probabilities, NIST Norris and degenerate data. Reviewed 42 states under _regression. Multiple predictors, robust alternatives, model plots and prediction remain open.
- 5de57039 covers the native L86 case. [Distribution checks](distribution/README.md) include 26 independent examples, ties, tails and 100,000 observations. The Go spreadsheet, app and MCP packages passed and 78 focused frontend tests passed. Reviewed 51 inspector and card states, including refreshed print views under _distribution_ui. XLSX reports loss. Platform parity remains open.

- 6697165e covers native L85. [Hand-calculated balances](stages/README.md), TestWaterfallBatchWithSubtotal, and cross-tab structural tests verify opening levels, subtotal reconciliation, non-monotone funnels, sort and deletion behavior. Reviewed 38 inspector states, seven live cards and nine SVG cases. The limit is 128 observations.

## Resuming

The M1 checkpoint through 4189b403 passed the full Go run with local Chromium rendering, frontend check, 731 frontend tests, Vite production build, make package-macos and strict signature verification in the prepared checkout. Reviewed 27 expanding-range states headlessly. The subsequent 0d79a2df adds the empty source tab regression and passed the focused app checks.

M2 now includes 06119cda. The [pivot reference](pivot/README.md) checks 600 Python results including provenance. The [summary and correlation reference](stats/README.md) checks 13 R cases and NIST accuracy. The full spreadsheet package passed. Analysis-only history, mixed edits and cell-only history were inspected in the local _history screenshots. Structural tests cover dropped fields and moved calculation operands. The app lifecycle test covers a mixed chart and recipe transaction, stale preview rejection, reopen, source change, refresh, delete and restore.

M1 and M2 remain open. Remaining office work includes reusable named tables, hidden records, cumulative labels, broader formatting, dedicated layouts and specialty variants. Independent Excel and Sheets platform tests and physical screen reader checks remain pending. Keep M2 through M5 and the cross-cutting gates open. The native registry in internal/spreadsheets/chart_registry.go feeds validation and MCP enumeration. Run go generate ./internal/spreadsheets after changing the registry and make bindings after a Go contract edit. Evidence from an individual module cannot establish full platform parity.
