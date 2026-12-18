# Edzet spreadsheet charts

Charts live with their owning sheet and recalculate when cells/formulas change. Edit a chart's source to replace data without recreating it; missing sources render `#REF!` until reconnected.

## Chart tool workflow

1. Call `edzet_list_charts` (with `capabilities`) for workbook ID, version, and chart/analysis IDs, plus `edzet_profile_range` to inspect ranges.
2. Preview via `edzet_preview_chart` (`changes`: `create`/`patch`/`delete`), inspect counts/warnings, then commit via `edzet_apply_chart_changes` with exact request, `previewHash`, and unique `idempotencyKey`.
3. Reuse `idempotencyKey` only to retry the identical request. Re-read and re-preview on version conflict. Each batch is one revision. Pass `background: true` to avoid switching views.

```json
[{"op":"create","chartId":"monthly-sales","type":"combo","range":"A1:C5","headers":"first","primaryTitle":"Sales (MVR)","secondaryTitle":"Rate (%)","series":[{"column":"C","axis":"secondary"}]}]
[{"op":"patch","chartId":"monthly-sales","series":[{"column":"C","mark":"line"}]}]
```

## What gets plotted

- **Source & spans:** Use `sourceSheet` for charts on report tabs. Disjoint spans (`A1:A5,C1:D5`) need matching rows and ascending columns.
- **Row orientation:** `orientation: "rows"` requires one rectangle (rows = series, optional first-column names) and excludes combo, XY, graph, and column-keyed point colors.
- **Auto-extend:** `extend` treats the saved selection as minimum and grows (down for columns, right for rows) until the first completely empty record; formulas returning `""` still occupy cells.
- **Values, stacks & circular:** Genuine `0` plots as `0`; blanks, empty formulas, errors, booleans, and invalid text leave gaps; grid filters leave totals unchanged. Stacks sum `+`/`−` separately with separate percentage denominators; combo stacks areas only (per axis). Pie/doughnut use first value series (nonnegative, positive total).
- **Dates, XY & scales:** Elapsed dates sort ascending (duplicate times share X). Scatter preserves source order with numeric X. Bubble size maps to area (`0` = no area). Explicit series colors and unique-label point colors survive palettes (missing/duplicate labels suspend point color). Limits never clip data; log axes require positive values.

## Export and limits

- **Export:** SVG is self-contained vector; PNG 2× and single-page PDF require a local Chromium-family browser (PDF size may vary slightly with browser rounding). Exports include displayed labels.
- **XLSX:** See [XLSX compatibility](../agentdocs/issue-144/xlsx/README.md) and [native options](../agentdocs/issue-144/native.md). `extend` becomes fixed on conversion; unsupported families/recipes report explicit omissions while keeping source cells. Keep the Edzet workbook as the editable original.
- **Caps:** Preview ≤ 100,000 selected cells, ≤ 256 value series; circular charts ≤ 1,024 included weights.

## Analyze a range

Open **Analyze**, select a method (`summary`, `correlation`, `crosstab`, `regression`, `pivot`, or statistical methods below), assign column letters, and preview. Included counts drill into contributing rows. Saved recipes store settings + input fingerprint and flag `sourceChanged` when cells/formulas change.

- **Core methods:** `summary` (nonnegative integer frequency counts only—not survey/inverse-variance weights), `correlation` (Pearson/Spearman/Kendall on complete pairs), `crosstab`, `regression` (unweighted complete-pair OLS with intercept, slope CI, row diagnostics; standard CIs assume i.i.d. normal constant-variance errors and linear form), `pivot` (typed group labels, measures e.g. `sum`/`count`, `totals`).
- **Limits & exclusions:** 1 rectangle ≤ 100,000 cells, ≤ 1,024 results, ≤ 64 recipes/sheet. Text, booleans, and errors in numeric fields are excluded with reasons.
- **Tools:** `edzet_run_analysis` (`offset`/`limit` results; `resultIndex` + `sourceOffset` pages ≤ 200 source rows & regression diagnostics) → save via `edzet_preview_chart` (`analyses`: `create`/`replace` with `op`, `analysisId`, `spec`, `previewHash`; `delete` with `op`, `analysisId`) + `edzet_apply_chart_changes` → recompute via `edzet_get_analysis`.

```json
{"schema":1,"id":"monthly-sales","method":"pivot","range":"A1:C5","headers":"first","groups":["A"],"values":["B"],"measures":["sum","count"],"totals":true}
```

## Distribution, stage, and change charts

- **Histogram & Pareto:** Single numeric column; bin count, width, or cut points. Regular bins include right edge (underflow includes cutoff; overflow starts above); equal-frequency keeps ties together; equal bar width, height = count. Pareto sorts descending + right-axis cumulative share.
- **Box and whisker:** ≤ 32 value columns (independent included rows); inclusive or exclusive quartiles; whiskers to most extreme value within `1.5 × IQR`. Page matching cells via `edzet_profile_range` (`type`, `distribution`, `markIndex`, fixed version).
- **Waterfall & Funnel:** Single value column (optional labels), ≤ 128 rows incl. gaps, source-cell drill-down. Waterfall starts at first amount and adds signed changes; wrong subtotal blocks save (re-check after sorting). Funnel widths follow nonnegative levels (later stages may widen).
- Preserve via SVG/PNG/PDF; XLSX reports omissions and keeps source cells.

## Network, Sankey, Alluvial and Chord charts

Column-oriented edge/stage spans (`orientation: "rows"` rejected), ≤ 512 nodes, ≤ 4,096 edges/transitions; large scenes stream in 220 KiB pages. `0` weights stay in topology; negative/nonfinite weights fail with cell ref; blanks/errors/booleans/text excluded and counted. XLSX reports `graph_chart` omission.

- **`network`:** `source`, `target`, optional `weight` (default `1`), `layout` (`force` default/`radial`/`packed`), deterministic `seed`, `iterations` (`1`–`200`), `directed`, optional `nodeRange` (`nodeId`, `nodeLabel?`, `nodeSheet?`) for isolated nodes & dangling-edge cell errors.
- **`sankey`:** `source`, `target`, required `weight`, optional node table. Any cycle (incl. zero-weight) fails at offending edge cell. Unbalanced internal nodes (`|in − out| > 1e-12 × max(in, out)`) show explicit `Δ` warning; no synthetic balancing links.
- **`alluvial`:** 2–64 ordered `stages` columns + required `weight`.
- **`chord`:** `source`, `target`, required `weight`, optional node table, `directed`; keeps asymmetric weights & self-loops.

## Offline maps (Projection, Marker and Arc maps)

Strictly **offline** (zero network calls, tile servers, or geocoders). Camera (`projection`, `centerLon`, `centerLat`, `zoom`, `tolerance`) persists and patches independently. XLSX reports `map_chart` omission.

- **Geometry:** AGPL-3.0 synthetic presets (`edzet-islands-v1`, `edzet-regions-v1`) or project-local `assetPath` (`.geojson`/`.json`, ≤ 8 MiB, optional SHA-256 `assetHash`, `os.OpenRoot`-confined). Attribution, version, and hash appear in preview summaries and SVG footers.
- **`geomap`:** `key` + optional `value`, `category`, `label`. Exact string joins (no trim/case-fold; preserves leading zeros like `"001"`). `0` plots on scale; blanks/empty formulas = no-data. Unmatched/duplicate keys report exact cells; sub-pixel islands (`< 1px`) keep outline + locator.
- **`markermap`:** `lat`/`lon` (or `key` for centroids) + optional `value`, `category`, `label`, `size`, `clusterRadius` (`0`–`128` px, default `12`). Bad coords fail at cell; deterministic keyboard-expandable clusters drill to member cells.
- **`arcmap`:** `fromLat`/`fromLon`/`toLat`/`toLon` (or `fromKey`/`toKey`) + optional `weight`, `category`, `label`, `directed`. Splits cleanly across `±180°`; self-links render as anchored loops.

## Hierarchy charts (Treemap and Sunburst)

`treemap` (squarified) and `sunburst` (radial) support ≤ 2,048 nodes and depth 16. Bind required `id`, `value`, optional `label`, and `parent` (blank = root) XOR `pathSep`.

- Identity uses `id` (duplicate labels stay distinct); cycles, missing parents, and duplicate IDs fail at exact cells.
- Blank internal values aggregate bottom-up; explicit internal values must match child sums within `1e-9` or fail at cell.
- Supports `sort` (`source`/`descending`/`ascending`) and `rootId` drill-in with sort-stable paths. XLSX reports `hierarchy_chart` omission.

## Forecasting, Hypothesis testing, and Specialist statistics

Six additional `edzet_run_analysis` methods sharing a **128 MiB** workspace cap and cooperative cancellation (cancelled runs never leave valid partial fits):

| Method | Tasks | Rules & outputs |
| --- | --- | --- |
| `model` | `linear` (factors, ref levels, interactions), `binomial` (logit), `poisson` (log + `offset?`) | Outcome + 1–15 predictors (≤ 64 terms, ≤ 1.5M design cells). Coeffs, SE, 95% CIs, deviance, Pearson ratio, rank/separation/convergence warnings, row diagnostics. Never auto-drops influential rows. |
| `forecast` | `naive`, `seasonalNaive`, `smoothing`, `arima` (`p,d,q ∈ {0,1}`) | Time + numeric outcome; requires `grain`, `duplicates` (`reject`/`mean`/`sum`), `gaps` (`reject`/`carry`), `horizon`, `origins`, `step`. Expanding-origin vs naïve baseline, 80%/95% fan intervals, MAE/RMSE/coverage, residual ACF/PACF. |
| `hypothesis` | `welch_t`, `student_t`, `paired_t`, `mann_whitney`, `wilcoxon_signed`, `anova` (+ contrasts), `chi_square`, `fisher_exact` | Effect estimates, `(1 − α)` CIs, `pValue`, `logP`, `holm`/`bh` adjusted p-values, forest plots, row drill-through. Optional seeded `pcg64` resampling (`resamples × N ≤ 2,000,000`) with `monteCarloSE` & exchangeability warnings. Never switches tests or infers causality. |
| `multivariate` | `pca`, `kmeans`, `hclust` (`n ≤ 1,024` pre-alloc cap), `classify` (grouped k-fold logistic CV) | Records centering/scaling, linkage, seed, restarts. Scree/loadings/biplot, silhouette, dendrogram merges, OOF confusion matrix, ROC/PR, 10-bin calibration. `groupFold` keeps groups together and fits preprocessing inside each training fold. |
| `survival` | `kaplan_meier` (+ Mantel–Haenszel log-rank), `cox` (`efron`/`breslow` ties) | Requires nonnegative `time`, strict `0`/`1` `event`, `timeOrigin`. Curves, censor marks, risk tables, HRs, Harrell's `C`, Grambsch–Therneau Schoenfeld PH diagnostics. |
| `mixed` | Random-intercept `reml`/`ml` linear mixed effects | Cluster `groups[0]`, outcome + 0–16 fixed predictors in `values`. Fixed effects (Satterthwaite df), variance components, ICC, per-group BLUP CIs, `isSingular` warnings. |

## Interactive dashboards, slicers, timelines and offline stories

`DashboardSpec` and `StorySpec` (schema 1) live in workbook YAML frontmatter and participate in diffs/undo without mutating cells or formulas.

- **Panels:** `chart` (incl. pivot-backed XY scatter/bubble), `analysis`, `scorecard` (zero-baseline guard vs `Inf`/`NaN`), `gauge` (`over_limit`/`under_limit`/`ok`/`missing`), `table` (typed sort, keyboard paging, `SourceRow` links).
- **Controls & cross-filtering:** `slicer`, `timeline` (UTC date serial), `range`, `measure`. `private: true` isolates session overrides from `defaults`; `selection.reset: true` restores defaults. Cross-filter links (`oneWay`/`bidirectional`) reject cycles with exact cycle path. Models refit on filtered rows only when `refitModels: true` (else full-population estimates stay with a disclosure warning).
- **Offline stories:** Ordered `StoryStep` deltas (captions, alt text, reduced motion, highlight IDs, optional offline map camera). Export (`html`/`svg`) strips hidden (`sheet.Cols[col] <= 0`) and unselected columns, logs `dataAudit`, enforces strict no-script CSP, and verifies zero scripts and zero remote URLs.
- **MCP tools:** `edzet_list_dashboards` → `edzet_preview_dashboard` (`dashboards`/`stories` → `previewHash`) → `edzet_apply_dashboard_changes` (exact request + `previewHash` + unique `idempotencyKey`); `edzet_evaluate_dashboard` (live read-only evaluation with `selection.slicers` / `selection.timelines`); `edzet_export_story`.
