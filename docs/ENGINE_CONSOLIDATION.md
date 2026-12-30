# Go / TypeScript Engine Consolidation Plan

**Status:** Architectural audit & phased migration roadmap (Issue #171, Wave 3 Item 10)  
**Scope:** `internal/docmodel` vs `frontend/src/lib/docmodel` and `internal/spreadsheets` vs `frontend/src/lib/spreadsheets`  
**Runtime Context:** Electron desktop shell + loopback Go core (post–Wave 1–3 upgrades: WebSocket-multiplexed RPC and code-generated typed Go dispatcher)

---

## 1. Executive Summary

Edzet currently maintains two full dual-language engine pairs across Go (authoritative backend, exports, MCP, remote) and TypeScript (interactive desktop renderer):

| Engine Pair | Go Prod (files / LOC) | Go Test (files / LOC) | TS Engine `.ts` (files / LOC) | TS UI `.svelte` (files / LOC) | TS Tests (files / LOC) | Estimated Duplicated TS Compute | All-Time Dual-Engine Commits |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| **Rich Documents (`docmodel`)** | 18 / **9,681** | 7 / **1,290** | 18 / **6,823** | — *(in `lib/editor/`)* | 7 / **1,242** | **~6,669 LOC** (97.7% of `lib/docmodel`) | **5 / 6** (83.3%) |
| **Spreadsheets (`spreadsheets`)** | 122 / **55,115** | 77 / **17,343** | 49 / **24,713** | 49 / **19,220** | 23 / **6,855** | **~13,500–14,500 LOC** (55–59% of `.ts`) | **22** (incl. 19 in last 200 commits) |
| **Combined** | **140 / 64,796** | **84 / 18,633** | **67 / 31,536** | **49 / 19,220** | **30 / 8,097** | **~20,200–21,200 LOC** | **27** |

### Core Recommendation

Do **not** apply a one-size-fits-all consolidation model. The two engines have fundamentally different churn rates, duplication footprints, and keystroke latency constraints:

1. **Spreadsheets → Go Single Source of Truth over WS-Multiplexed RPC (Option A primary) + Thin TS Interactive Shell (Option C secondary).**
   - Move stateful workbook recalculation (221 functions, dynamic-array spills, incremental dependency invalidation) and **all** unsaved chart previews (including graph, hierarchy, and offline geomap layouts) to an in-memory Go workbook session over WS-multiplexed RPC.
   - Keep a thin synchronous TS shell (~3,500–4,500 LOC vs today's 24,713 LOC `.ts`): grid state/selection/layout/undo (`controller.svelte.ts`, `selection.ts`, `layout.ts`, `history.ts`), lightweight formula tokenizer & reference shifter (`refs.ts`, formula bar syntax/range highlighting), code-generated `formulaCatalog.ts` and `chartRegistry.ts`, display formatting (`format.ts`), and SVG/DOM rendering of Go-computed scene payloads.
   - **Target reduction:** **~13,500–14,500 LOC** of duplicated TS compute deleted, eliminating the highest-churn double-implementation cost in the repository.

2. **Rich Documents (`docmodel`) → Hardened Parity & Codegen (Option C primary) + Surgical Go-RPC Offload of Non-Keystroke Operations (Option A secondary).**
   - Retain the synchronous TS parse/resolve/HTML/CSS kernel (~5,200–5,500 LOC) for zero-jitter 60–120 Hz keystroke rendering, RTL Dhivehi (Thaana) IME safety, and inline caret/popover positioning in `ThaanaEditor.svelte`.
   - Immediately delete dead/test-only TS code (`markdown.ts`: 281 LOC; unused mail-merge resolution/expansion in `merge.ts`: ~380 LOC) and move one-shot/non-keystroke operations (`upgrade.ts`: 185 LOC; export-time `renderRich` in `frontend/src/lib/export/pipeline.ts`; paginated full-document `PagePreview.svelte`) onto Go RPC.
   - Expand Go→TS code generation (`assets.ts`) to cover warning codes, schema defaults, and unit tables so schema changes remain single-source.
   - **Target reduction:** **~900–1,100 LOC** deleted immediately with zero keystroke-latency risk, while preserving the 8-fixture + 160-case fuzz parity gate.

3. **WebAssembly (Option B) → Rejected for Electron Desktop.**
   - Edzet already runs a persistent native Go process on loopback. Compiling Go to WASM adds 3.5–12 MiB of bundle/memory overhead, a second non-shrinking GC heap inside Chromium, and `syscall/js` marshaling costs that require the exact same call batching as WS-multiplexed RPC—without native goroutines, warm Python/R pools, or `os.OpenRoot` file access. (For `docmodel`, naive WASM compilation would even bundle `goja` + `temml.min.js`, running a JS interpreter inside WASM inside V8.)

---

## 2. Grounded Codebase Audit

All file counts, line counts, symbol references, and commit statistics below were measured directly from this repository (`HEAD` `eef6b721`).

### 2.1 Pair 1: Rich Documents (`internal/docmodel/` vs `frontend/src/lib/docmodel/`)

#### Exact File & Subsystem Inventory

| Subsystem | Go Files (`internal/docmodel/`) | Go LOC | TS Files (`frontend/src/lib/docmodel/`) | TS LOC | Overlap Class |
| --- | --- | ---: | --- | ---: | --- |
| Types, model, constants & safety | `docmodel.go` | 464 | `types.ts` (148), `index.ts` (63), `safety.ts` (42) | 253 | 1:1 mirror |
| Schema & built-in presets | `assets/schema.json` (190), `assets/builtin.json` (144) | *(data)* | `schema.ts` (145), `assets.ts` (12, generated) | 157 | Codegen (`TestFrontendAssets`) |
| Attribute parser & validator | `attrs.go` | 312 | `attrs.ts` | 228 | 1:1 mirror |
| Value/unit parsers (color, length, border) | `values.go` | 622 | `values.ts` | 441 | 1:1 mirror |
| Block & inline Markdown/dialect-2 parser | `parse.go` (1,465), `inline.go` (814) | 2,279 | `parse.ts` | 1,908 | 1:1 mirror |
| Layout YAML/JSON, merge-patch & profiles | `layout.go` (918), `profile.go` (101) | 1,019 | `layout.ts` | 674 | 1:1 mirror |
| Cascade & style resolution | `resolve.go` | 410 | `resolve.ts` | 283 | 1:1 mirror |
| Layout CSS generation | `css.go` | 352 | `css.ts` | 279 | 1:1 mirror |
| Numbering, counters & RTL direction | `numbering.go` | 486 | `numbering.ts` | 398 | 1:1 mirror |
| HTML rendering & sanitization | `html.go` | 1,240 | `html.ts` | 911 | 1:1 mirror |
| Plain Markdown serialization | `markdown.go` | 399 | `markdown.ts` | 281 | **Dead in TS prod** *(tests only)* |
| TeX math (Temml 0.14.0) | `math.go` *(via `goja` + embedded `temml.min.js`)* | 104 | `math.ts` *(lazy V8 `import('temml')`)* | 74 | Runtime-specific wrapper |
| Mail merge parsing, formatting & resolution | `merge.go` | 931 | `merge.ts` | 672 | Partial overlap *(resolution unused in TS prod)* |
| Dialect 1 → 2 upgrader | `upgrade.go` | 203 | `upgrade.ts` | 185 | 1:1 mirror *(one-shot action)* |
| Canonical AST JSON (test parity only) | *(in `report.go`)* | — | `canonical.ts` | 79 | Parity test helper only |
| Block edit ops, document report, syntax help | `edit.go` (564), `report.go` (206), `syntax.go` (90) | 860 | — | 0 | **Go-only** |
| **Production Code Total** | **18 `.go` files** | **9,681** | **18 `.ts` files** | **6,823** | **8,821 Go / 6,669 TS overlap** |
| **Tests** | **7 `_test.go` files** | **1,290** | **7 `frontend/tests/*.test.mjs`** | **1,242** | Shared golden + fuzz |

Embedded shared assets in `internal/docmodel/assets/`:
- `schema.json` (12,032 B), `builtin.json` (8,956 B), `document.css` (6,790 B), `paginate.js` (45,536 B / 1,104 lines) — mirrored verbatim into `frontend/src/lib/docmodel/assets.ts` via `go test ./internal/docmodel -run TestFrontendAssets -update`.
- `temml.min.js` (167,881 B) — pinned to `TemmlVersion = "0.14.0"` and verified byte-equal against `frontend/node_modules/temml/dist/temml.min.js` in `internal/docmodel/ops_test.go`.

#### Go-Only vs TS-Only Responsibilities (`docmodel`)

- **Go-only:**
  - Atomic block-ref editing (`edit.go`: `Summaries`, `EditBlocks`), diagnostic reports (`report.go`: `Report`), and MCP syntax reference (`syntax.go`) serving `internal/mcp/layout.go` and `internal/app/layout.go`.
  - Downstream converters & exporters: `internal/export/docx*.go` (9 files), `internal/export/rich*.go`, `internal/export/pdf_darwin.go`, `internal/export/markdown.go`, `internal/export/mailmerge.go`, `internal/convert/{docx,html}_layout.go`, `internal/mailmerge/resolve.go`, and `internal/remote/{canvas,catalog,preview}.go`.
- **TS-only (consumers in `frontend/src/lib/editor/`, `modals/`, `stores/`):**
  - Synchronous per-keystroke block parsing & LRU caching (`frontend/src/lib/markdown.ts` `richParse` / `renderRichBlock`), interactive `ThaanaEditor.svelte`, `BlockView.svelte`, `FormatPopover.svelte`, `InlineSlip.svelte`, `PageSheet.svelte`, `PagePreview.svelte`, `RichStyle.svelte`, `attrEdit.ts`, `mergeFields.ts`, `pageStylePatch.ts`, `styleProfiles.ts`, and `stores/editor.svelte.ts`.
  - Export plugin hook rendering in `frontend/src/lib/export/pipeline.ts` (`renderRich`, invoked only when a plugin mutates Markdown or registers a block renderer).

#### Key Finding: Dead & Over-Mirrored TS Code in `docmodel`

1. **`frontend/src/lib/docmodel/markdown.ts` (281 LOC):** `plainMarkdown` and `plainMarkdownWithMerge` have **zero production callers** anywhere in `frontend/src/`. Plain Markdown export runs in Go (`internal/export/markdown.go`). These 281 LOC exist solely to satisfy `frontend/tests/docmodel.test.mjs` and `docmodelMerge.test.mjs`.
2. **`frontend/src/lib/docmodel/merge.ts` (672 LOC):** Production frontend code (`InlineSlip.svelte`, `mergeFields.ts`, `parse.ts`, `upgrade.ts`) only calls token syntax/extraction helpers (`validMergeFieldName`, `formatMergeToken`, `extractMergeFields`, `parseMergeToken`, `mergeTokenEnd`). No production frontend caller ever passes `mergeValues` to `renderHTML` or calls `applyMergeValues`—full mail-merge batch expansion and preview run in Go (`internal/mailmerge/`, `internal/app/mailmerge.go`). Roughly ~350–400 LOC of merge-value resolution/formatting in `merge.ts` is test-only dead weight.
3. **`frontend/src/lib/docmodel/upgrade.ts` (185 LOC):** Only invoked during an explicit user action upgrading a classic dialect-1 document to dialect 2 (`editor.svelte.ts:249`, `attrEdit.ts:237`)—a rare, non-keystroke modal/action transition that does not need a client-side re-implementation.

---

### 2.2 Pair 2: Spreadsheets (`internal/spreadsheets/` vs `frontend/src/lib/spreadsheets/`)

#### Exact File & Subsystem Inventory

| Subsystem | Go Files (`internal/spreadsheets/`) | Go LOC | TS `.ts` Files (`frontend/src/lib/spreadsheets/`) | TS `.ts` LOC | Overlap / Role |
| --- | --- | ---: | --- | ---: | --- |
| **Core workbook, refs, ranges, diff, delimited** | `model.go`, `sheets.go`, `refs.go`, `ranges.go`, `diff.go`, `delimited.go`, `value.go` (7) | 1,876 | `workbook.ts` (1,088), `refs.ts` (119), `preview.ts` (53), `starters.ts` (69), `customLibrary.ts` (22) (5) | 1,351 | Partial overlap *(refs/edit patches needed in UI; validation/preview overlap)* |
| **Formula parser, evaluator & spill engine** | `formula.go` (627), `evaluate.go` (1,471) (2) | 2,098 | `formula.ts` (3,009), `formulaCatalog.ts` (550) (2) | 3,559 | **Full compute duplication** *(`formulaCatalog.ts` is UI assist metadata)* |
| **Formula function library (221 functions)** | 12 `functions*.go` files | 11,557 | 11 `formula*.ts` files | 6,243 | **Full compute duplication** *(217 Excel + 4 script stubs)* |
| **Formatting, display & sparklines** | `format.go` (817), `display.go` (264), `sparkline.go` (94) (3) | 1,175 | `format.ts` (265), `sparkline.ts` (84) (2) | 349 | 1:1 display/format mirror |
| **Basic & extended chart data, scales, stacks, XY, combo, radar, market, stages, distribution** | 21 files (`chart_*.go`, `radar.go`, `market.go`, `stages.go`, `distribution*.go`, `chartgen/main.go`) | 3,138 | 15 files (`chart.ts`, `chartDistribution.ts`, `chartElapsed.ts`, `chartJobs.ts`, `chartLayers.ts`, `chartMarket.ts`, `chartRadar.ts`, `chartRegistry.ts` [491 gen], `chartReview.svelte.ts`, `chartScale.ts`, `chartSource.ts`, `chartStacks.ts`, `chartStages.ts`, `chartStyle.ts`, `chartXY.ts`) | 2,694 | **1,465 LOC duplicated compute** + 491 LOC codegen + 738 LOC RPC/review state |
| **Graph, Hierarchy & Offline Geomap engines** | 13 files (`graph.go`, `hierarchy.go`, `geomap*.go`, `graphlayout/*`, `geomaps/*`) | 6,337 | 3 files (`chartGraph.ts` 1,514, `chartHierarchy.ts` 1,209, `chartMap.ts` 2,305) | 5,028 | **2,793 LOC duplicated local fallback compute** + 2,235 LOC RPC page decoding/SVG geometry |
| **Analysis engines vs UI adapters** | 30 files (`analysis*.go`, `distributionstats/*`, `forecast/*`, `pivotengine/*`, `regressionfit/*`) | 12,833 | 5 files (`analysis.ts`, `analysisForecast.ts`, `analysisInference.ts`, `analysisMatrix.ts`, `analysisSpecialist.ts`) | 3,469 | **Go-only compute**; TS holds option normalizers, validators, paging & plot-scene formatters |
| **Dashboards & offline stories** | `dashboard.go` (2,763), `dashboard_export.go` (806) (2) | 3,569 | `dashboard.ts` (1) | 1,059 | **Go-only eval/export**; TS holds filter state, cycle checks & playback helpers |
| **SVG chart/map/graph/hierarchy renderers** | 10 `*_svg.go` files | 2,521 | — *(rendered via `.svelte` components)* | 0 | **Go-only** *(headless export/MCP)* |
| **Script runtimes, Go interpreter, warm Python/R stdio pools** | 8 files (`runtimes*.go`, `script_exec.go`, `script_go.go`, `script_pool*.go`, `custom_libraries.go`) | 5,826 | — *(TS calls `EvaluateWorkbookScripts` RPC)* | 0 | **Go-only** |
| **XLSX read/write & interop** | 14 `xlsx_*.go` files | 4,185 | — | 0 | **Go-only** |
| **Interactive grid state, selection, geometry, undo, RPC client** | — | 0 | `controller.svelte.ts` (621), `selection.ts` (137), `layout.ts` (141), `history.ts` (40), `api.ts` (22) (5) | 961 | **TS-only** |
| **Interactive Svelte UI components** | — | 0 | 49 `.svelte` files (`Grid.svelte`, `SpreadsheetView.svelte`, `DashboardView.svelte`, `MapView.svelte`, `SpecialistView.svelte`, etc.) | *(19,220)* | **TS/Svelte UI-only** |
| **Production Code Total** | **122 `.go` files** | **55,115** | **49 `.ts` files** (+ 49 `.svelte` = 43,933) | **24,713** | **~13,500–14,500 LOC duplicated TS compute** |
| **Tests** | **77 `_test.go` files** | **17,343** | **2 `.test.ts` (569) + 21 `.test.mjs` (6,286)** | **6,855** | Mixed parity coverage |

#### Detailed Breakdown: Formula Function Duplication (11,557 Go LOC vs 6,243 TS LOC)

| Formula Module | Go File | Go LOC | TS File | TS LOC |
| --- | --- | ---: | --- | ---: |
| Parser, AST, evaluator, dependency/spill engine | `formula.go` + `evaluate.go` | 2,098 | `formula.ts` | 3,009 |
| Core & aggregation (`SUM`, `AVERAGE`, etc.) | `functions.go` | 1,531 | *(inline in `formula.ts`)* | — |
| Text & regex (31 functions) | `functions_text.go` | 1,868 | `formulaText.ts` | 1,138 |
| Date & time (24 functions) | `functions_datetime.go` | 1,445 | `formulaDatetime.ts` | 884 |
| Statistics & distributions (38 functions) | `functions_stats.go` | 1,158 | `formulaStats.ts` | 819 |
| Lookup & reference (15 functions) | `functions_lookup.go` | 1,029 | `formulaLookup.ts` | 635 |
| Dynamic arrays (15 functions) | `functions_array.go` | 1,013 | `formulaArray.ts` | 641 |
| Financial (17 functions) | `functions_financial.go` | 961 | `formulaFinancial.ts` | 569 |
| Script formula dispatch/cache (4 functions) | `functions_script.go` | 732 | `formulaScript.ts` | 451 |
| Criteria aggregation (`SUMIFS`, `COUNTIFS`, etc.) | `functions_criteria.go` | 639 | `formulaCriteria.ts` | 425 |
| Math & trig (32 functions) | `functions_math.go` | 553 | `formulaMath.ts` | 308 |
| Lambda & functional (9 functions) | `functions_lambda.go` | 397 | `formulaLambda.ts` | 239 |
| Logic & info (18 functions) | `functions_logic.go` | 231 | `formulaLogic.ts` | 134 |
| **Subtotal (Formula Engine)** | **14 Go files** | **13,655** | **12 TS files** *(excl. `formulaCatalog.ts`)* | **9,252** |

#### Detailed Breakdown: Hidden Local-Fallback Chart Compute (2,793 LOC)

Edzet's saved charts already stream Go-computed scenes via `SpreadsheetService.OpenChartJob` → `ReadChartPage` / `ReadChartGraphPage` / `ReadChartHierarchyPage` / `ReadChartMapPage` (`internal/desktop/chart_jobs.go`, `frontend/src/lib/spreadsheets/chartJobs.ts`). However, `frontend/src/lib/spreadsheets/chart.ts` (`L158–194`) still invokes three full client-side compute fallback engines for live unsaved chart previews:

- **`chartGraph.ts` (`L726–1514`, 789 LOC):** Re-implements `prepareLocalGraph`, `mulberry32`, `layoutLocalNetwork`, `layoutLocalFlow`, `layoutLocalChord`, and `buildLocalGraphPlot`—mirroring `internal/spreadsheets/graph.go` + `graphlayout/`.
- **`chartHierarchy.ts` (`L310–1209`, 900 LOC):** Re-implements `squarifyPartition`, `layoutTreemapNodes`, `layoutSunburstNodes`, and `buildLocalHierarchyPlot`—mirroring `internal/spreadsheets/hierarchy.go`.
- **`chartMap.ts` (`L1202–2305`, 1,104 LOC):** Re-implements `projectLonLat`, `clipRingRect`, `featureCentroid`, `localJoin`, `buildLocalArcSubPolylines`, and `buildLocalMapPlot`—mirroring `internal/spreadsheets/geomap.go` + `geomaps/`.

In addition, `chart.ts` + `chartDistribution.ts` + `chartMarket.ts` + `chartRadar.ts` + `chartStages.ts` + `chartXY.ts` + `chartStacks.ts` + `chartScale.ts` + `chartLayers.ts` + `chartElapsed.ts` + `chartSource.ts` + `chartStyle.ts` account for another **1,465 LOC** of mirrored chart data extraction and binning.

---

## 3. Historical Double-Fix Costs, Drift Risks & Existing Parity Gates

### 3.1 Measured Historical Double-Fix Cost

Git history confirms that engine duplication imposes a recurring 2× engineering and verification tax on nearly every algorithmic fix or feature addition:

| Commit | Date | Description | Go Files Changed | TS `.ts` Files Changed | Notes on Double-Implementation Cost |
| --- | --- | --- | ---: | ---: | --- |
| `de3f4ecb` | 2026-12-30 | **Wave 1 spill-map optimization:** Skip disjoint spill maps in $O(1)$ instead of $O(M \times S \log S)$ | 2 (`evaluate.go` +344, `spill_bench_test.go` +365) | 2 (`formula.ts` +366, `spill.test.ts` +298) | **1,290 insertions** to implement, verify, and benchmark the exact same bounding-box skip + clipped-region merge twice. |
| `9dc0b1d5` | 2026-12-19 | Expand formula library to 217 Excel functions + dynamic arrays (#151) | 24 | 13 (+ 3 `.svelte`) | Every function family, array broadcast rule, and lambda scope had to be written and debugged in both Go and TS. |
| `110329c3` | 2026-12-19 | Script formulas (`=GO`, `=PYTHON`, `=PY`, `=R`), managed runtimes, trust UI | 15 | 6 (+ 4 `.svelte`) | Content-addressed cache keying (`scriptCache`) and `xl(...)` reference scanning duplicated in `functions_script.go` and `formulaScript.ts`. |
| `3077602a` | 2026-12-18 | Performance wave (indexed `VLOOKUP`/`MATCH`, sparse `SUMIF`, docmodel delimiters) | 17 (6 docmodel, 11 sheets) | 14 (8 docmodel, 6 sheets) | Same optimization pass implemented twice in *both* engine pairs (`perf_bench_test.go` + `perf.test.ts`). |
| `5de57039`, `6697165e`, `b2a19187`, `521498c6` | 2026-12-18 | Distribution, waterfall/funnel, stock, and radar chart families | 10–14 each | 4–5 each | Every chart contract tweak required simultaneous updates across Go preview/SVG and TS local preview. |
| `225cfd58`, `4dcfbf0a` | 2026-12-15 / 17 | Mail merge (#121) and document style profiles | 17–18 each | 7–8 each | **5 of 6 all-time `docmodel` commits** required lockstep Go + TS edits. |

### 3.2 Concrete Divergence & Drift Risks Identified in the Codebase

1. **Regex Engine Mismatch (`REGEXMATCH` / `REGEXEXTRACT` / `REGEXREPLACE`):**
   - `internal/spreadsheets/functions_text.go` (`L1789–1838`) compiles patterns with Go's linear-time **RE2** (`regexp.Compile`), rejecting lookarounds and backreferences with `#VALUE!`.
   - `frontend/src/lib/spreadsheets/formulaText.ts` (`L402`) uses V8's **ECMAScript `new RegExp`**, which accepts lookarounds/backreferences (creating silent save/export vs live-grid divergence) and is susceptible to catastrophic backtracking (ReDoS) on adversarial formulas in the UI thread.
2. **Chart Parity Blind Spots & Capability Gaps:**
   - `internal/spreadsheets/testdata/graph_reference.json` is verified in Go tests, **not** imported by `frontend/tests/chartGraph.test.mjs`, leaving the 789-LOC `layoutLocalNetwork`/`layoutLocalFlow`/`layoutLocalChord` fallback unverified against Go's `graphlayout` reference outputs.
   - `chartMap.ts`'s 1,104-LOC `buildLocalMapPlot` cannot read project-local GeoJSON `assetPath` files (which require Go's `os.OpenRoot`-confined `geomaps` loader), creating divergent behavior between unsaved preview and saved/exported maps.
3. **Float64, Libm & Zero-Sign Subtle Drift:**
   - `round15` (`strconv.FormatFloat(n, 'g', 15, 64)` in Go vs `toPrecision(15)` / custom scaling in TS), negative zero (`-0`), and transcendental / statistical CDF inverse functions (`T.INV`, `NORM.S.INV`, `CHISQ.DIST`, `XIRR` Newton-Raphson convergence) rely on different standard math libraries (Go `math` vs V8 libm), requiring `1e-9` tolerances in shared tests.
4. **UTF-16 vs UTF-8 / Rune Indexing Friction:**
   - `docmodel` block offsets (`Start`/`End`/`ContentStart`/`ContentEnd`) are specified in **UTF-16 code units** for JS `string.slice()` compatibility, forcing Go (`internal/docmodel/parse.go`) to track UTF-16 positions alongside UTF-8 byte indices, while TS (`safety.ts`, `chartHierarchy.ts`, `chartMap.ts`) must manually re-encode UTF-8 byte lengths to match Go's byte caps (`MaxCellText`, 256-byte IDs, 4,000-byte TeX cap).
   - Spreadsheet text functions (`LEN`, `LEFT`, `RIGHT`, `MID`, `FIND`, `SEARCH`, `UNICODE`) must count Unicode code points (`[]rune` in Go vs `[...str]` in TS) rather than JS `.length`, a perennial hazard for emoji and supplementary-plane characters.
5. **Uncovered Volatile & Edge-Case Functions:**
   - `internal/spreadsheets/testdata/formulas.json` contains **27 test cases** exercising **215 of 220** entries in `formulaCatalog.ts` (the 5 excluded are volatile `TODAY`, `NOW`, `RAND`, `RANDBETWEEN`, plus `SPARKLINE` which uses `sparklines.json`). Complex interactions (e.g., `INDIRECT` + dynamic-array spills, cross-sheet `OFFSET`, `LAMBDA` recursion limits, 1904 date-system edge cases) can still drift between Go and TS unless explicitly added to `formulas.json`.
6. **Dual Temml Execution Environments:**
   - Go embeds 167.9 KiB `assets/temml.min.js` and executes it inside a mutex-guarded `github.com/dop251/goja` JS interpreter (`internal/docmodel/math.go`, 2s timeout), while TS lazy-imports `temml` natively in V8 (`frontend/src/lib/docmodel/math.ts`), returning `<code class="ez-math-pending">` until loaded.

### 3.3 Existing Cross-Engine Parity Gates

Edzet already has strong contract gates that any migration must preserve and build upon:

| Parity Gate | Location | What It Verifies |
| --- | --- | --- |
| **`docmodel` Asset Codegen** | `internal/docmodel/frontend_test.go` (`TestFrontendAssets`) | Enforces byte-identical `frontend/src/lib/docmodel/assets.ts` from `internal/docmodel/assets/{schema.json,builtin.json,document.css,paginate.js}` + `TemmlVersion`. |
| **`docmodel` Temml Pin** | `internal/docmodel/ops_test.go` + `frontend/tests/docmodel.test.mjs` | Enforces exact version & file parity between `internal/docmodel/assets/temml.min.js` and `frontend/node_modules/temml`. |
| **`docmodel` Golden Suite** | `internal/docmodel/golden_test.go` + `frontend/tests/docmodel.test.mjs` | 8 `.edzet` fixtures (`classic-d1`, `letter-dv`, `lists-notes-math`, `mail-merge`, `report`, `security`, `tables`, `upgrade-source`) checked for identical canonical AST JSON, normalized HTML+CSS, sorted warning codes, and dialect 1→2 upgrade output. |
| **`docmodel` Fuzz Corpus** | `internal/docmodel/testdata/fuzz.json` (160 cases) | SHA-256 digests of canonical AST, normalized HTML, and warning arrays verified identically in Go and TS. |
| **Chart Registry Codegen** | `internal/spreadsheets/chartgen/main.go` (`//go:generate`) | Generates `frontend/src/lib/spreadsheets/chartRegistry.ts` (491 LOC) from Go's chart capability table. |
| **Shared Formula Fixture** | `internal/spreadsheets/testdata/formulas.json` (27 cases, 58.7 KiB) | Run in both forward and reverse evaluation order across Go (`formula_test.go`) and TS (`frontend/tests/spreadsheets.test.mjs`), covering 215/220 cataloged functions + `scriptCache`. |
| **Shared Chart/Sparkline Fixtures** | `internal/spreadsheets/testdata/{sparklines,distribution_reference,market_reference,radar_reference,stages_reference,chart_mixed,custom_libraries}.json` | Loaded by both Go tests and corresponding `frontend/tests/{sparklines,chartDistribution,chartMarket,chartRadar,chartStages,spreadsheets}.test.mjs`. |
| **Go Internal Pivot Parity** | `internal/spreadsheets/pivot_parity_test.go` | Verifies production `runPivot` against extracted `pivotengine.Run` across sparse types, date bins, top-N, totals, underflow, and limits. |
| **Go-Only Reference Fixtures** | `analysis_{forecast,pivot_reference,regression_r,stats_r}.json`, `graph_reference.json`, `inference_reference.json`, `m5_reference.json` | Verified in Go only (because analysis engines are already Go-only—except `graph_reference.json`, which exposes a gap with `chartGraph.ts`). |

---

## 4. Consolidation Architecture Evaluation

### 4.1 Transport Baseline: Impact of Electron + Wave 1–3 RPC Upgrades

Historically (under Wails v3 and early Electron HTTP/1.1 loopback), delegating interactive spreadsheet recalculation to Go was unattractive because:
- `POST /edzet-rpc/call` (`internal/desktop/rpc/dispatcher.go`) used HTTP/1.1 per-call framing subject to Chromium's **6-connection-per-origin limit** (requiring `MAX_BACKGROUND_INFLIGHT = 3` throttling in `frontend/src/lib/core/capability.ts`), and
- `Dispatcher.invokeMethod` used `reflect.New` + `reflect.Value.Call` per invocation, plus `SaveWorkbook` serialized the **entire workbook JSON** on every persistence call.

With Edzet's Electron + Go core architecture and Wave 1–3 RPC upgrades:
- **WebSocket-multiplexed RPC (`internal/desktop/rpc/events.go`)** multiplexes `rpc_req` / `rpc_res` / `rpc_cancel` frames over the already-authenticated persistent loopback WebSocket (`/edzet-rpc/events`, header-authenticated via Electron main's `X-Edzet-Core-Cap` injection) up to `MaxWSRPCFrameBytes` (256 KiB, with larger payloads automatically falling back to `POST /edzet-rpc/call`), draining `rpcRes` frames ahead of event queues and removing HTTP/1.1 connection contention and per-request framing overhead.
- **Code-generated typed Go RPC dispatcher (`cmd/rpcgen` → `internal/desktop/rpc_dispatch_gen.go`)** eliminates `reflect.Value.Call` allocations and per-argument `reflect.New` unmarshaling overhead.
- **Expected local loopback RPC RTT:** **~0.15–0.5 ms** for small delta frames (e.g., single-cell patch + dirty cell outputs well under the 256 KiB WS frame cap), and **~1–4 ms** for medium scene payloads (chart geometry or multi-hundred-cell spill deltas).

> **Important constraint — Edzet Remote (`internal/remote/`):** Remote clients connect over a WAN tunnel (30–200 ms RTT). Any architecture must ensure remote read/preview paths continue to serve pre-evaluated values and server-rendered previews cleanly without chatty per-cell RPCs.

### 4.2 Quantitative Comparison of Consolidation Options

| Criterion | Option A: Go Single Source of Truth over WS-Multiplexed RPC + Thin TS UI | Option B: Go Compiled to WebAssembly (WASM) for Deterministic Kernels | Option C: Shared Declarative Spec / Codegen + Golden Parity Harness |
| --- | --- | --- | --- |
| **Single source of truth** | **Yes** — Go owns 100% of compute; zero semantic drift (RE2 regex, float64, spills, GeoJSON, scripts). | **Partial** — Go owns pure kernels, but `os.OpenRoot`, Python/R script pools, `goja`/Temml, and SQLite stay in native Go anyway. | **No** — dual implementations remain; parity relies on fixture coverage and discipline. |
| **TS LOC Eliminable** | **~14,000–16,000 LOC** (spreadsheets) / **~5,500–6,500 LOC** (docmodel if full RPC). | **~9,250 LOC** (spreadsheets formula) / **~6,500 LOC** (docmodel), minus WASM bridge glue (~400–800 LOC). | **~900–1,100 LOC** (dead/one-shot TS removal + table codegen). |
| **Keystroke Latency (budget <16 ms @ 60 Hz, <8.3 ms @ 120 Hz)** | Async round-trip (~0.3–2 ms local, 30–200 ms remote). **Poor fit** for synchronous IME/caret typing in `ThaanaEditor.svelte`; **excellent fit** for commit-time cell recalc + optimistic echo in `Grid.svelte`. | Synchronous in main thread (0.05–0.5 ms per batched call), **but** per-cell JS↔WASM boundary crossing is slower than native V8 unless batched; cold-start instantiation takes 30–120 ms. | **<0.5–4 ms synchronous** in V8 with zero IPC, zero async caret races, full IME/RTL fidelity. |
| **Binary / Memory Footprint** | **0 B extra renderer bundle** (shrinks JS bundle by ~300–500 KiB minified!); reuses existing Go process heap & multi-core goroutines. | **Standard Go WASM:** +3.5–5.5 MiB uncompressed (+1.0–1.5 MiB compressed) for spreadsheets kernel; **+8–12 MiB** for `docmodel` if `goja`+`temml` included (+3–4 MiB if stripped). Adds a **second non-shrinking GC heap** inside Chromium renderer. **TinyGo:** smaller (~0.4–0.8 MiB) but adds a second Go compiler toolchain with stdlib/reflect/regexp drift risks. | **Minimal** (current JS bundle; small shrinkage from dead-code removal). |
| **Build & CI Complexity** | **Low** — uses existing Go build + TS RPC bindings (`go generate`). | **High** — separate `GOOS=js GOARCH=wasm` build targets, custom JS/WASM marshaling layer, `math.go` split to avoid `goja`-in-WASM, Vitest/Node test loader complexity, macOS/Linux/Windows CI maintenance. | **Low** — extends existing `TestFrontendAssets` / `chartgen` / `testdata` harness. |
| **Multi-core & Cancellation** | Full Go goroutines, `context.Context` cancellation, cooperative 128 MiB memory caps, warm script pools. | Single-threaded unless moved to a Web Worker (which makes it **async**, negating the only advantage over WS-RPC!). | Single-threaded V8 main thread. |
| **Offline / Serverless Web Viability** | Requires local Go daemon (always present in Electron desktop) or Edzet Remote server. | Works without Go server (only relevant if Edzet ever ships a standalone serverless web app). | Works standalone in browser. |

### 4.3 Latency Budgets & Recommended Optimal Hybrid Strategy

| User Interaction | Target Latency Budget | Execution Path (Recommended) | Rationale |
| --- | --- | --- | --- |
| **Rich doc typing / Thaana IME / caret & inline popover** | **< 8 ms** (120 Hz) / **< 16 ms** (60 Hz), synchronous | **TS `docmodel` core** (Option C, parity-gated) | Synchronous AST + block HTML prevents caret jumps, IME breakage, and async reconciliation bugs. |
| **Rich doc full-page preview (`PagePreview.svelte`), dialect 1→2 upgrade, mail-merge batch/preview, exports** | **< 50–150 ms**, async | **Go `internal/docmodel` via WS-RPC** (Option A) | Non-keystroke transitions; eliminates dead/duplicated TS `markdown.ts`, `upgrade.ts`, and `merge.ts` expansion. |
| **Spreadsheet grid scroll, selection, formula-bar typing, autocomplete & range highlights** | **< 4 ms**, synchronous | **Thin TS shell** (`layout.ts`, `selection.ts`, `refs.ts`, `formulaTokenizer`, codegen `formulaCatalog.ts`) | Zero IPC on keystroke or 120 fps canvas/grid scroll; instant formula-bar UX. |
| **Spreadsheet cell commit (Enter / Tab / Paste / Fill)** | **< 1 ms** optimistic raw echo; **< 16 ms** evaluated delta (typical sheet) | **Go stateful `WorkbookSession` via WS-RPC** (Option A) | Go applies incremental patch in memory, evaluates dirty subgraph + spills natively, returns only changed cell display/value deltas. |
| **Spreadsheet large recalc (5k+ formulas, dynamic arrays, `=GO`/`=PYTHON`/`=R`)** | **16–500 ms** non-blocking, cancellable | **Go `WorkbookSession` + warm script pools** (Option A) | Never freezes the Chromium UI thread; supports cooperative `context.Context` cancel and progress events. |
| **Spreadsheet chart preview (saved or unsaved), graph/hierarchy/geomap layout, analyses, dashboards** | **< 30–100 ms** (debounced 50 ms during range edits), cancellable | **Go `PreviewChartScene` / `OpenChartJob` via WS-RPC** (Option A) | Unifies saved & unsaved charts; deletes 4,258 LOC of duplicated TS chart/graph/hierarchy/map compute; enables custom GeoJSON previews. |
| **Exports (DOCX, PDF, HTML, XLSX, SVG, PNG, offline stories)** | **100 ms–5 s**, async | **Go-only** (Option A) | Already authoritative in Go; remove TS `renderRich` fallback in `pipeline.ts` once plugin hooks pass filtered Markdown to Go. |

#### Architectural Summary by Engine

```
┌─────────────────────────────────────────────────────────────────────────┐
│                         ELECTRON RENDERER (TS)                          │
│                                                                         │
│  [Rich Documents — Option C + Option A trim]                            │
│   • Retained sync kernel (~5,300 LOC): parse, resolve, html, css,       │
│     attrs, values, layout, numbering, math (lazy V8 temml),             │
│     merge token syntax only (validMergeFieldName/formatMergeToken)      │
│   • Generated from Go: assets.ts (schema, builtin, css, paginate,       │
│     warning codes, defaults)                                            │
│   • Deleted / moved to Go RPC: markdown.ts, upgrade.ts, merge.ts        │
│     value resolution (~850–1,050 LOC removed)                           │
│                                                                         │
│  [Spreadsheets — Option A + Thin TS Shell]                              │
│   • Retained sync UI shell (~4,000–4,500 LOC .ts + .svelte views):      │
│     controller.svelte.ts, selection.ts, layout.ts, history.ts,          │
│     refs.ts, lightweight formulaTokenizer/shifter (~400 LOC),           │
│     format.ts, sparkline.ts (SVG paths from values),                    │
│     codegen formulaCatalog.ts & chartRegistry.ts,                       │
│     chart/analysis/dashboard scene renderers & RPC clients              │
│   • Deleted (replaced by Go WS-RPC):                                    │
│     - formula.ts Evaluator + 11 formula*.ts (9,252 LOC)                 │
│     - Local chart fallback compute in chartGraph/Hierarchy/Map (2,793)  │
│     - Basic/extended chart compute in chart*.ts (~1,465 LOC)            │
│     - Duplicated validation/preview rules (~500–800 LOC)                │
│     Total TS removal: ~13,500–14,500 LOC                                │
└───────────────────────────────┬─────────────────────────────────────────┘
                                │ WS-Multiplexed Loopback RPC (~0.15–0.5 ms)
                                │ + Typed Code-Generated Go Dispatcher
┌───────────────────────────────▼─────────────────────────────────────────┐
│                           GO CORE (AUTHORITATIVE)                       │
│  • internal/docmodel (9,681 LOC) — single source for schema, upgrade,   │
│    mail merge, plain Markdown, DOCX/PDF/HTML export, MCP block edits    │
│  • internal/spreadsheets (55,115 LOC) — stateful WorkbookSession for    │
│    incremental cell patch & dirty-delta eval, 221 functions, spills,    │
│    warm Python/R/Go script pools, unified chart/graph/hierarchy/map     │
│    scene computation, analyses, dashboards, XLSX/SVG export, MCP        │
└─────────────────────────────────────────────────────────────────────────┘
```

---

## 5. Phased Migration Roadmap

Each phase is independently shippable, guarded by parity tests and a feature/fallback gate, and reversible without data-format changes (`.edzet` files and SQLite schemas remain 100% untouched).

### Phase 1: Quick Wins — Dead Code Removal, Codegen Expansion & Parity Hardening
**Goal:** Eliminate zero-risk dead TS code and expand Go→TS codegen so future schema/catalog edits stay single-source before touching runtime evaluation paths.  
**Prerequisite:** None (can land immediately alongside Wave 3 RPC work).

| Target | Exact File Paths | Action & LOC Target | Verification / Rollback Gate |
| --- | --- | --- | --- |
| Delete unused TS plain-Markdown serializer | `frontend/src/lib/docmodel/markdown.ts`, `frontend/src/lib/docmodel/index.ts` | Delete `markdown.ts` (**−281 LOC**); verify Go `internal/export/markdown.go` covers all plain-Markdown export paths. Update `frontend/tests/docmodel.test.mjs` and `docmodelMerge.test.mjs` to stop asserting removed TS `plainMarkdown`. | `go test ./internal/docmodel/... ./internal/export/...` + `npm test`. Trivial git revert. |
| Trim dead mail-merge expansion from TS `docmodel` | `frontend/src/lib/docmodel/merge.ts`, `frontend/src/lib/docmodel/html.ts` | Keep only token parser/validator/formatter (`validMergeFieldName`, `formatMergeToken`, `parseMergeToken`, `mergeTokenEnd`, `extractMergeFields`). Remove `applyMergeValues`, `resolveMergeText`, `resolveMergeNode` value formatting (**−350 to −400 LOC**). | Verify `InlineSlip.svelte`, `mergeFields.ts`, `MailMerge.svelte`, and `docmodel.test.mjs` golden suite (`mail-merge.edzet` still renders unresolved chips identically). |
| Route dialect 1→2 upgrade via Go RPC | `internal/desktop/writing.go` *(add `UpgradeDocumentDialect`)*, `frontend/src/lib/docmodel/upgrade.ts`, `frontend/src/lib/editor/attrEdit.ts`, `frontend/src/lib/stores/editor.svelte.ts` | Delete `frontend/src/lib/docmodel/upgrade.ts` (**−185 LOC**) after wiring one-shot upgrade action to Go `docmodel.Upgrade` (returning `{ body, offsetMap }`). | Parity check against `classic-d1.upgraded.edzet` & `upgrade-source.upgraded.edzet` via Go RPC test. |
| Code-generate `formulaCatalog.ts` & `docmodel` constants from Go | `internal/spreadsheets/chartgen/` *(or `internal/spreadsheets/formulagen/`)*, `frontend/src/lib/spreadsheets/formulaCatalog.ts`, `internal/docmodel/frontend_test.go`, `frontend/src/lib/docmodel/assets.ts` | Generate `formulaCatalog.ts` (221 functions metadata) from Go's function registry and export `docmodel` warning codes/defaults into `assets.ts`. Closes the 220 vs 221 catalog drift immediately. | `go test ./internal/docmodel -run TestFrontendAssets` + new `TestFormulaCatalogParity` gate. |
| Close `graph_reference.json` parity gap (interim) | `frontend/tests/chartGraph.test.mjs` | Temporarily assert `chartGraph.ts` or mark `buildLocalGraphPlot` deprecated pending Phase 2 removal. | Prevents silent drift before Phase 2 deletion. |

**Phase 1 Net Deletion:** **~850–900 LOC** of duplicated TS (`docmodel`), plus automated single-source catalog/constant generation.

---

### Phase 2: Eliminate Duplicated TS Chart, Graph, Hierarchy & Geomap Compute
**Goal:** Unify unsaved chart previews and saved chart views through Go's existing chart/scene engine over WS-multiplexed RPC.  
**Prerequisite:** WS-multiplexed RPC active in Electron (so debounced 50 ms chart preview calls have <2 ms transport overhead and never block the 6-connection HTTP/1.1 pool).

1. **Add stateless/session preview RPCs in Go (`internal/desktop/chart_jobs.go` & `internal/app/charts.go`):**
   - Expose `SpreadsheetService.PreviewLiveChart(ctx, req)` accepting `{ docId, sheet, chartSpec, dirtyCells? }` (or reading from the active `WorkbookSession` once Phase 3 lands) and returning the exact same `ChartData` / `GraphScenePage` / `HierarchyScenePage` / `MapScenePage` / `DistributionPlot` / `StagePlot` / `MarketPlot` / `RadarPlot` / `XYPlot` types already returned by `OpenChartJob` and `PreviewChart`.
   - Use `CancellablePromise` / `AbortSignal` so rapid range drags cancel superseded in-flight Go previews immediately.
2. **Delete duplicated TS local-fallback compute engines (2,793 LOC):**
   - `frontend/src/lib/spreadsheets/chartGraph.ts`: Remove `L726–1514` (`classifyCell`, `prepareLocalGraph`, `mulberry32`, `layoutLocalNetwork`, `layoutLocalFlow`, `layoutLocalChord`, `buildLocalGraphPlot`) (**−789 LOC**). Keep option normalization, page merging, and SVG path builders (`L1–725`).
   - `frontend/src/lib/spreadsheets/chartHierarchy.ts`: Remove `L310–1209` (`cellKind`, `squarifyPartition`, `layoutTreemapNodes`, `layoutSunburstNodes`, `buildLocalHierarchyPlot`) (**−900 LOC**). Keep page loader, breadcrumbs, and SVG rect/sector renderers.
   - `frontend/src/lib/spreadsheets/chartMap.ts`: Remove `L1202–2305` (`normalizeLon`, `projectLonLat`, `clipRingRect`, `featureCentroid`, `localJoin`, `buildLocalArcSubPolylines`, `buildLocalMapPlot`) (**−1,104 LOC**). Keep camera/option helpers, page streaming, color ramps, and SVG path renderers. (Bonus: custom GeoJSON `assetPath` now previews identically to saved/exported maps!)
3. **Delete duplicated TS basic/extended chart compute (~1,300–1,465 LOC):**
   - Shrink `frontend/src/lib/spreadsheets/chart.ts` (430 LOC) to a thin debounced RPC client calling `PreviewLiveChart` with stale-while-revalidate caching.
   - Delete `chartDistribution.ts` (221 LOC), `chartMarket.ts` (77 LOC), `chartRadar.ts` (58 LOC), `chartStages.ts` (59 LOC), and remove data-extraction/binning/regression math from `chartXY.ts`, `chartStacks.ts`, `chartScale.ts`, `chartLayers.ts`, `chartSource.ts`, `chartElapsed.ts` (keeping only pure SVG coordinate/tick formatting helpers where needed by Svelte components).
4. **Parity & Rollback Gate:**
   - Before deleting each chart family's TS builder, run a shadow-comparison test asserting Go `PreviewLiveChart` output matches existing fixtures (`distribution_reference.json`, `market_reference.json`, `radar_reference.json`, `stages_reference.json`, `chart_mixed.json`, `graph_reference.json`) and capture headless Chromium screenshots of `ChartDialog.svelte`, `ChartView.svelte`, `GraphView.svelte`, `HierarchyView.svelte`, `MapView.svelte`, and `DashboardView.svelte` per project UI verification rules.
   - Rollback: Guard `chart.ts` dispatch behind a temporary flag during transition PRs; delete TS compute files only after shadow parity passes across all chart types.

**Phase 2 Net Deletion:** **~4,000–4,250 LOC** of duplicated TS chart/graph/hierarchy/map compute.

---

### Phase 3: Stateful Go `WorkbookSession` & Removal of Duplicated TS Formula Engine
**Goal:** Replace the 9,252-LOC client-side TS formula evaluator (`formula.ts` + 11 `formula*.ts` files) with a stateful in-memory Go `WorkbookSession` over WS-multiplexed RPC, while keeping grid editing/navigation/formula-bar UX 100% synchronous (<4 ms).  
**Prerequisite:** WS-multiplexed RPC + code-generated typed Go dispatcher; Phase 2 complete (so charts no longer read `controller.evaluator` directly).

1. **Introduce Go `WorkbookSession` service (`internal/app/spreadsheet_session.go`, `internal/desktop/spreadsheets.go`):**
   - Lifecycle RPCs:
     - `OpenWorkbookSession(docId)` → loads workbook into an in-memory Go `*spreadsheets.Workbook` + warm incremental `*spreadsheets.Evaluator` (reusing Wave 1's $O(1)$ disjoint spill-map index and indexed `VLOOKUP`/`MATCH`), returns initial workbook metadata + evaluated viewport/used-range snapshot + `sessionId` + `rev`.
     - `ApplyWorkbookPatch(sessionId, baseRev, patch)` → applies cell edits, style updates, fill, paste, sort, insert/delete row/col, or undo/redo patch atomically in Go, invalidates only dirty cells/spills, and returns **only the minimal evaluated delta**: `{ rev, changedValues: map[CellRef]EvaluatedCell, changedSpills, usedExtent, invalidatedCharts, scriptDirty }`.
     - `QueryWorkbookViewport(sessionId, sheet, rowStart, rowEnd, colStart, colEnd)` → pages evaluated values/spills on demand for very large sheets (so opening a 50k-cell sheet never serializes all evaluated values upfront).
     - `CloseWorkbookSession(sessionId)` → releases memory when the tab closes (plus idle eviction safeguard).
   - **Incremental Save:** `SaveWorkbookSession(sessionId)` persists directly from Go's in-memory workbook (eliminating today's full-workbook JSON upload on every `SaveWorkbook` call!).
   - **Edzet Remote compatibility:** Remote clients (`internal/remote/workbook.go`) reuse the exact same `WorkbookSession` patch/delta API instead of pulling raw workbooks for client evaluation.
2. **Extract the thin synchronous TS formula-UX module (~400–500 LOC):**
   - Extract *only* the pure lexical/reference helpers currently living inside `formula.ts` into a new small module `frontend/src/lib/spreadsheets/formulaRefs.ts` (~350–450 LOC):
     - `isFormula`, `formulaReferences` (for color-coded range highlights while typing in the formula bar),
     - `shiftFormula`, `adjustFormula`, `renameSheetInFormula` (for instant optimistic fill/clipboard/structural-edit preview before Go confirms),
     - `detectWorkbookScripts` (or derive from Go `OpenWorkbookSession` response).
   - Keep `frontend/src/lib/spreadsheets/formulaCatalog.ts` (codegen'd from Go in Phase 1) for instant <1 ms `FormulaAssist.svelte` autocomplete and parameter signature popovers.
3. **Update `SheetController` (`frontend/src/lib/spreadsheets/controller.svelte.ts`) for optimistic UI + delta reconciliation:**
   - Replace `private _evaluator = new Evaluator([])` with an in-memory `evaluatedCache: Map<string, Value>` + `spillMap` populated by `OpenWorkbookSession` and updated via `ApplyWorkbookPatch` deltas.
   - On cell commit: immediately display optimistic raw literal (or pending indicator for formula edits if >16 ms) and send `ApplyWorkbookPatch` over WS-RPC. At ~0.3–2 ms local RTT, evaluated results paint within the same 16 ms animation frame for typical workbooks without blocking input on massive 10k-formula recalculations.
   - Keep `selection.ts`, `layout.ts`, `history.ts`, `format.ts`, and `sparkline.ts` (drawing SVG paths from Go-evaluated sparkline data arrays) in TS for 120 fps grid rendering.
4. **Delete the duplicated TS formula evaluator & 221-function library (−9,252 LOC):**
   - Delete `frontend/src/lib/spreadsheets/formula.ts` (3,009 LOC — after extracting ~400 LOC into `formulaRefs.ts`),
   - Delete `formulaArray.ts` (641), `formulaCriteria.ts` (425), `formulaDatetime.ts` (884), `formulaFinancial.ts` (569), `formulaLambda.ts` (239), `formulaLogic.ts` (134), `formulaLookup.ts` (635), `formulaMath.ts` (308), `formulaScript.ts` (451), `formulaStats.ts` (819), `formulaText.ts` (1,138),
   - Delete duplicate TS evaluator test `frontend/src/lib/spreadsheets/spill.test.ts` (298 LOC — Go's `spill_bench_test.go` remains authoritative) and migrate `perf.test.ts` / `spreadsheets.test.mjs` formula assertions to exercise Go `WorkbookSession` + TS `formulaRefs.ts` / `SheetController` integration.
5. **Parity & Rollback Gate:**
   - **Shadow-mode gate (pre-deletion):** Run a 1-PR shadow verification harness comparing `SheetController` values from Go `WorkbookSession` against the legacy TS `Evaluator` across all 27 cases in `formulas.json`, `spill.test.ts` cases, `perf.test.ts` cases, and `spreadsheets.test.mjs` undo/redo/paste/fill/sort/filter flows.
   - **Latency benchmark gate:** Assert p95 `ApplyWorkbookPatch` RTT < 5 ms on a 5,000-cell workbook with 1,000 formulas and < 16 ms on a 5,000-row indexed `VLOOKUP` workbook over Electron loopback WS-RPC.
   - **Rollback:** Keep the legacy TS `Evaluator` behind an internal adapter interface (`EvalBackend`: `'go-session' | 'ts-local'`) for one milestone PR, then remove `'ts-local'` and delete the 12 TS files once benchmarks and headless UI tests pass cleanly.

**Phase 3 Net Deletion:** **~8,800–9,200 LOC** of duplicated TS formula engine + **~300 LOC** of duplicate spill tests (and removes the RE2 vs ECMAScript regex divergence permanently).

---

### Phase 4: Consolidate Remaining Auxiliary Overlaps & Evaluate `docmodel` Long-Term Boundary
**Goal:** Clean up remaining low-frequency overlaps (`pipeline.ts`, `PagePreview.svelte`, `analysis*.ts`/`dashboard.ts` validation duplication) and establish objective criteria for whether `docmodel`'s core parser ever warrants further consolidation.

1. **Docmodel export & paginated preview unification:**
   - `frontend/src/lib/export/pipeline.ts`: Route plugin-filtered Markdown back to Go for rich HTML rendering (`ExportService.RenderRichHTML`) instead of running TS `renderRich`, ensuring exported HTML/PDF *always* passes through Go's `internal/docmodel` + sanitizer.
   - `frontend/src/lib/editor/PagePreview.svelte` & `previewPage.ts`: Optionally fetch authoritative full-document paginated HTML from Go (`WritingService.RenderRichPreview`) on debounced document updates (100 ms), guaranteeing 100% WYSIWYG match with PDF/print export while keeping `ThaanaEditor.svelte` active-block typing purely synchronous in TS.
2. **Thin out duplicated spreadsheet validation/preview code (~500–800 LOC):**
   - `frontend/src/lib/spreadsheets/preview.ts` (53 LOC) & `customLibrary.ts` (22 LOC): Serve home-grid thumbnails from Go metadata and validate custom library specs against Go on blur/submit.
   - `frontend/src/lib/spreadsheets/analysis*.ts` (3,469 LOC) & `dashboard.ts` (1,059 LOC): Audit and remove client-side validation rules that duplicate Go's `ValidateChart`/`analysis_source.go`/`dashboard.go` checks, returning structured field-level errors directly from Go preview RPCs while keeping instant UI option defaults and SVG plot-scene formatting in TS.
3. **Decision Trigger for Further `docmodel` Consolidation (Do NOT execute prematurely):**
   - Today `docmodel` has low churn (6 all-time commits, 160-case fuzz + 8-golden parity gate) and strict synchronous 120 Hz Thaana IME requirements. Keep the TS interactive kernel (~5,300 LOC) under Option C **unless** either:
     1. `docmodel` dual-engine commit rate exceeds **>5 dual-engine PRs per quarter** (indicating syntax/layout expansion velocity approaching `spreadsheets`), or
     2. A new Go-only rich-document feature (e.g., cross-document citation/bibliography engine or complex table formulas) cannot feasibly be mirrored in TS.
   - If triggered, migrate `ThaanaEditor.svelte` block previews to a Go `DocumentSession.RenderDirtyBlocks(docId, blockEdits)` over WS-RPC while keeping raw textarea/editor input 100% local and synchronous.

---

## 6. Expected Impact Summary

| Metric | Current State | After Phases 1–4 | Net Change |
| --- | ---: | ---: | ---: |
| `frontend/src/lib/spreadsheets/*.ts` (prod) | 24,713 LOC (49 files) | **~10,000–11,200 LOC** (~25–30 files) | **−13,500 to −14,700 LOC (−55% to −60%)** |
| `frontend/src/lib/docmodel/*.ts` (prod) | 6,823 LOC (18 files) | **~5,700–5,950 LOC** (~15 files) | **−870 to −1,100 LOC (−13% to −16%)** |
| Total duplicated TS compute eliminated | ~20,200–21,200 LOC | **~5,300 LOC** *(parity-gated `docmodel` typing kernel only)* | **−14,400 to −15,800 LOC (−72%+)** |
| Dual-engine maintenance surface for spreadsheet features | Go + TS formula/spill/chart/graph/map/hierarchy | **Go-only** (+ thin TS UI/scene views) | **Eliminates 2× fixes** (like `de3f4ecb` & `9dc0b1d5`) |
| Semantic drift vectors (RE2 regex, float64, GeoJSON preview, chart parity) | Active across 221 functions & 3 chart fallback engines | **Zero** for spreadsheets; **160-case fuzz + 8-golden gated** for `docmodel` | Authoritative Go parity everywhere |
| Keystroke / IME / 120 fps scroll latency | < 4–8 ms synchronous | **Unchanged (< 4–8 ms synchronous)** | Zero regression on typing or scrolling |
