# Edzet spreadsheet charts

Charts stay with their sheet in the workbook. Editing a value or its formula updates the chart. To keep a chart while replacing its data, edit its source. A missing source appears as `#REF!` until you reconnect it.

## Plot sales and a rate

Enter this example on a sheet named Monthly.

| Month | Sales | Rate |
|---|---:|---:|
| Jan | 1200 | 2 |
| Feb | 800 | 4 |
| Mar | 1300 | 6 |
| Apr | 1560 | 8 |

Select A1:C5, insert a chart and choose Combo. Set the left title to Sales (MVR) and the right title to Rate (%). Select series C and choose the right axis. Save. To change only the rate to a line, edit the chart, select C and choose Line. Read each series against its own axis. The rate values in this example already represent percentage points.

For the same change through chart tools, request `capabilities` from `edzet_list_charts` and profile A1:C5 with `edzet_profile_range`. Use the returned document ID and version with `edzet_preview_chart`. Send this array as `changes`.

```json
[
  {
    "op": "create",
    "chartId": "monthly-sales",
    "type": "combo",
    "range": "A1:C5",
    "headers": "first",
    "primaryTitle": "Sales (MVR)",
    "secondaryTitle": "Rate (%)",
    "series": [{"column": "C", "axis": "secondary"}]
  }
]
```

Check the counts and warnings. Pass the same request, its previewHash and a unique idempotencyKey to `edzet_apply_chart_changes`. Use the returned version to preview and apply the second edit with a new key.

```json
[{"op":"patch","chartId":"monthly-sales","series":[{"column":"C","mark":"line"}]}]
```

Reuse a key only to retry the identical request. A conflict requires reading the chart and previewing again. A batch is one history revision. Foreground operations follow the chart on its owning tab. Use `background` to leave the current view in place.

## What gets plotted

- Use the data tab as `sourceSheet` to keep a chart on a separate report tab. A binding such as `A1:A5,C1:D5` skips B. Select the same rows in each span and list columns in ascending order.
- With `orientation` set to `rows`, use one rectangle. Each row provides a series and the first column can supply series names. This mode excludes combo, XY and column-keyed point colors.
- With `extend` enabled, the saved selection is the minimum range. New records after it join the chart until the first completely empty record. This works downward for column series and to the right for row series. A formula returning empty text occupies its cell.
- A genuine zero stays zero. Blanks, empty formulas, errors, booleans and invalid text leave gaps. Check the source table for individual exclusions. Temporary grid filters leave totals unchanged.
- Stacks add positive and negative values separately. Each sign has its own percentage denominator. In a combo only areas stack, independently on each axis. Pie and doughnut use the first value series. They require nonnegative weights and a positive total.
- Elapsed spacing uses ascending dates. Duplicate times share an X coordinate. Scatter keeps source order and numeric X values. Bubble size controls circle area. A bubble of size zero occupies no area.
- Palettes leave explicit series colors and uniquely labeled point colors intact. A missing or duplicate label suspends its point color. Numeric limits cannot clip observations. Logarithmic lines require positive values.

## Export and limits

Choose SVG for a self-contained vector file. The PNG 2× and single-page PDF options need a locally installed Chromium-family browser. PDF page dimensions can vary slightly with browser rounding. Export includes displayed labels, so review the source and description first.

Editable XLSX conversions have a separate [compatibility report](../agentdocs/issue-144/xlsx/README.md). Automatic growth becomes a fixed range on conversion. Inspect warnings before relying on an external application to reproduce a chart. Keep the Edzet workbook for the editable original.

A preview accepts up to 100,000 selected cells and 256 value series. Large requests fail explicitly. Split wide reports, and keep circular charts to at most 1,024 included weights. The [native options](../agentdocs/issue-144/native.md) list supported controls by chart family.

## Analyze a range

Select cells and open **Analyze**. Pick a method, assign fields by their worksheet letters and preview. To see which rows contributed to a result, select its included count. The source table links back to the grid. Save a recipe to repeat the calculation later. Edzet stores its settings and the input fingerprint. Reopening the recipe evaluates current cells, including formula results. If the source changed, review the new estimates before saving the updated recipe.

In the Monthly example, choose A1:C5, use the first row as headers and start with these assignments.

| Method | Fields | What to check |
|---|---|---|
| Summary | Values B | Four sales records. The mean is 1,215. A frequency field would replicate records by nonnegative integer weights. |
| Correlation | Values B and C | Compare Pearson, Spearman and Kendall estimates on the same complete pairs. |
| Linear regression | Predictor C and outcome B | Fit a line with an intercept. Inspect the slope interval and row diagnostics before interpreting the relationship. Four months offer little evidence about future periods. |
| Pivot | Rows A, values B, measures sum and count | Enable totals. The sum is 4,860 and the count is four. |

A recipe can use one rectangle of up to 100,000 cells and return up to 1,024 results. Text, logical values and errors in numeric fields are excluded. Review missing counts, exclusion reasons and status before using estimates. Grouping fields retain typed labels. A frequency weight is a count of observations, unsuitable for survey or inverse-variance weighting. Linear regression uses complete pairs without weights. The usual confidence intervals assume independent, normally distributed errors of constant variance and a correctly specified straight line.

For tools, read the workbook version and saved analysis IDs with `edzet_list_charts`. Pass the workbook ID, sheet, version and a `spec` like the following to `edzet_run_analysis`.

```json
{"schema":1,"id":"monthly-sales","method":"pivot","range":"A1:C5","headers":"first","groups":["A"],"values":["B"],"measures":["sum","count"],"totals":true}
```

Use `offset` and `limit` to page the results. Set `resultIndex` to the zero-based result to inspect and `sourceOffset` to page through up to 200 source row numbers at a time. Regression also returns diagnostics on those pages. To save, send `edzet_preview_chart` the same target and version with an `analyses` array. Each create or replace entry takes `op`, `analysisId`, the returned `spec` and its `previewHash`. A delete entry takes just `op` and `analysisId`. Pass the whole batch with its outer preview hash and a fresh idempotency key to `edzet_apply_chart_changes`. Use `edzet_get_analysis` with the saved ID to recompute and check `sourceChanged`. The workbook can hold 64 recipes per sheet. XLSX conversion reports their omission.

## Inspect a distribution

Choose a single numeric column for Histogram or Pareto. Set a count, width or explicit cut points. Regular intervals include the right boundary. Underflow includes the cutoff. Overflow starts above it. Equal-frequency bins keep ties together. Each interval gets the same display width, even when cut points differ in spacing. Bar height shows count. Pareto orders bins by descending count and plots cumulative share against the right axis.

For Box and whisker, choose up to 32 value columns. Each uses its own included rows. Inclusive quartiles include the middle observation in both halves of an odd-sized sample. Exclusive quartiles omit it from both halves. Whiskers reach the most extreme observed values within 1.5 IQR of the box. Use the statistics table to inspect group membership even when outlier markers are hidden. For tools, pass `type`, `distribution` and a zero-based `markIndex` to `edzet_profile_range` to page matching cells. Keep the returned version fixed across pages. Export SVG, PNG or PDF to preserve the chart. XLSX reports the omitted distribution chart and retains its source cells.

## Track changes or stages

Choose one value column, optionally preceded by labels. Waterfall starts with the first numeric amount, then adds signed changes in worksheet order. To display an intermediate total, mark the cell containing the current balance as a subtotal. For example, enter 10, 7, 17 and −4, then mark the third value. The final level is 13. An incorrect subtotal blocks saving the chart. Review subtotal assignments after sorting.

Funnel widths follow the supplied nonnegative levels. A later stage can be wider than an earlier one. Each chart supports up to 128 rows including gaps. Drill into a stage to inspect its source cell. XLSX reports the omitted stage chart.

## Network, Sankey, Alluvial and Chord charts

Graph charts bind column-oriented edge or stage ranges (contiguous or disjoint spans; `orientation: "rows"` is rejected) with up to 512 nodes and 4,096 edges or transitions.

- **Network (`network`):** Bind `source`, `target` and optional `weight` (omitted defaults to `1`). Choose `layout` (`force` default, `radial`, or `packed`), deterministic `seed`, `iterations` (`1`–`200` for `force`), and `directed`. Supply an optional `nodeRange` (with `nodeId` and optional `nodeLabel` / `nodeSheet`) to retain isolated nodes and catch dangling edge IDs with their exact cell reference.
- **Sankey (`sankey`):** Bind `source`, `target` and required `weight`, plus an optional node table. Any cycle—including a zero-weight cycle—fails with the offending edge cell reference. Internal nodes whose incoming and outgoing totals differ (`|in − out| > 1e-12 × max(in, out)`) are disclosed explicitly with a `Δ` callout and warning; Edzet never invents synthetic balancing links.
- **Alluvial (`alluvial`):** Bind 2–64 ordered `stages` columns and required `weight`.
- **Chord (`chord`):** Bind `source`, `target`, required `weight`, optional node table, and `directed`. Asymmetric weights and self-loops are preserved.

Numeric `0` weights stay in the topology; negative or nonfinite weights fail with their cell reference; blanks, errors, booleans and text are excluded and counted in the profile. Large scenes stream in bounded 220 KiB pages. Export SVG, PNG or PDF to preserve the chart; XLSX reports a `graph_chart` omission while keeping all source cells.

```json
[
  {
    "op": "create",
    "chartId": "budget-flow",
    "type": "sankey",
    "range": "A1:C12",
    "headers": "first",
    "graph": {"source": "A", "target": "B", "weight": "C"}
  }
]
```

## Offline maps (Projection, Marker and Arc maps)

All map rendering, joins, projection, clustering, dateline splitting and SVG export run strictly offline with zero network calls, tile services or external geocoders.

- **Geometry sources:** Pick a built-in AGPL-3.0 synthetic preset (`edzet-islands-v1` or `edzet-regions-v1`) or set `assetPath` to a `.geojson`/`.json` file inside the open project folder (max 8 MiB, optional SHA-256 `assetHash` verification, path-traversal confined via `os.OpenRoot`). Attribution, dataset version and SHA-256 hash are preserved in preview summaries and exported SVG footers.
- **Projection map (`geomap`):** Bind `key` plus optional `value`, `category` and `label`. Joins match exact string keys without trimming or case folding, preserving leading zeros such as `"001"`. Numeric `0` values plot on the data scale, while blank or empty-formula cells render as missing no-data regions. Unmatched and duplicate keys are reported with exact cell references. Sub-pixel islands (`< 1px` at low zoom) keep both their outline and a visible locator marker.
- **Marker map (`markermap`):** Bind `lat` and `lon` (or `key` to join region centroids) plus optional `value`, `category`, `label`, `size` and `clusterRadius` (`0`–`128` px, default `12`). Invalid coordinates fail with their cell reference. Overlapping markers group deterministically into keyboard-expandable clusters that drill to member cells.
- **Arc map (`arcmap`):** Bind `fromLat`/`fromLon`/`toLat`/`toLon` (or `fromKey`/`toKey`) plus optional `weight`, `category`, `label` and `directed`. Routes crossing `±180°` split cleanly at the antimeridian seam, and self-links render as anchored loops.

Camera settings (`projection`, `centerLon`, `centerLat`, `zoom`, `tolerance`) persist in the workbook and can be patched without re-sending bindings. XLSX reports a `map_chart` omission while retaining source cells.

```json
[
  {
    "op": "create",
    "chartId": "island-totals",
    "type": "geomap",
    "range": "A1:C9",
    "headers": "first",
    "map": {
      "preset": "edzet-islands-v1",
      "key": "A",
      "value": "B",
      "label": "C",
      "zoom": 2
    }
  }
]
```

## Hierarchy charts (Treemap and Sunburst)

Choose `treemap` (squarified area-proportional rectangles) or `sunburst` (radial angular sectors) for up to 2,048 nodes and depth 16. Bind required `id` and `value` columns, optional `label`, and either a `parent` column (blank for roots) or `pathSep` delimiter—not both.

- Repeated display labels stay distinct because identity is keyed by `id`.
- Cycles, missing parents and duplicate IDs fail with exact worksheet cell references.
- Blank internal node values aggregate bottom-up; explicit internal values must reconcile with child sums within `1e-9` or fail at the cell.
- Set `sort` to `source`, `descending` or `ascending`, and optional `rootId` to drill into a branch; root-to-node drill paths remain stable across sort orders.
- Export SVG, PNG or PDF to preserve the chart; XLSX reports a `hierarchy_chart` omission.

```json
[
  {
    "op": "create",
    "chartId": "dept-budget",
    "type": "treemap",
    "range": "A1:D20",
    "headers": "first",
    "hierarchy": {"id": "A", "parent": "B", "value": "C", "label": "D", "sort": "descending"}
  }
]
```

## Forecasting, Hypothesis testing, and Specialist statistics

In addition to `summary`, `correlation`, `crosstab`, `regression` and `pivot`, `edzet_run_analysis` supports five statistical modeling and inference methods, all enforcing a shared 128 MiB workspace admission cap and cooperative cancellation (a cancelled run never leaves a partial fit marked valid):

| Method | Supported tasks | Key rules and outputs |
|---|---|---|
| `model` | `linear` (factors, reference levels, interactions), `binomial` (logit), `poisson` (log + optional `offset`) | Outcome first, then 1–15 predictors (max 64 expanded terms, 1.5M design cells). Reports coefficients, SE, 95% intervals, deviance, Pearson ratio, rank/separation/convergence warnings and row-linked diagnostics. Never drops influential rows automatically. |
| `forecast` | `naive`, `seasonalNaive`, `smoothing`, `arima` (`p,d,q ∈ {0,1}`) | Time column first, then numeric outcome. Requires explicit `grain`, `duplicates` (`reject`/`mean`/`sum`), `gaps` (`reject`/`carry`), `horizon`, `origins` and `step`. Evaluates expanding-origin windows against a naïve baseline and returns fan-chart 80%/95% intervals, horizon MAE/RMSE/coverage and residual ACF/PACF. |
| `hypothesis` | `welch_t`, `student_t`, `paired_t`, `mann_whitney`, `wilcoxon_signed`, `anova` (+ pairwise contrasts), `chi_square`, `fisher_exact` | Reports effect estimates, `(1 − α)` CIs, `pValue`, `logP`, `holm`/`bh` adjusted p-values, forest plots and exact source row drill-through. Optional seeded `pcg64` permutation/bootstrap resampling (`resamples × N ≤ 2,000,000`) reports `monteCarloSE` and exchangeability warnings. Never silently switches tests or infers causality. |
| `multivariate` | `pca`, `kmeans`, `hclust` (capped at `n ≤ 1,024` before distance allocation), `classify` (grouped k-fold logistic CV) | Records centering/scaling, linkage, seed and restarts. Returns scree/loadings/biplot, silhouette, dendrogram merges, out-of-fold confusion matrix, ROC/PR curves and 10-bin calibration. `groupFold` keeps related rows in the same fold and fits preprocessing strictly inside each training fold. |
| `survival` | `kaplan_meier` (+ Mantel–Haenszel log-rank), `cox` (`efron` or `breslow` ties) | Requires explicit `time` (nonnegative), `event` (strict `0` censored / `1` event) and `timeOrigin`. Returns survival curves, censor marks, risk tables, hazard ratios, Harrell’s `C` and Grambsch–Therneau Schoenfeld proportional-hazards diagnostics. |
| `mixed` | Random-intercept `reml` / `ml` linear mixed effects | Clustering group in `groups[0]`, outcome then 0–16 numeric fixed predictors in `values`. Returns fixed effects with Satterthwaite df, variance components, ICC, per-group BLUP intervals and `isSingular` boundary warnings. |

Example `edzet_run_analysis` spec for a Welch t-test with Holm adjustment and seeded resampling:

```json
{
  "schema": 1,
  "id": "group-diff",
  "method": "hypothesis",
  "range": "A1:B41",
  "headers": "first",
  "groups": ["A"],
  "values": ["B"],
  "inference": {"test": "welch_t", "alternative": "two.sided", "adjust": "holm", "alpha": 0.05, "seed": 42, "resamples": 1000}
}
```

Example `edzet_run_analysis` spec for a Cox proportional-hazards model:

```json
{
  "schema": 1,
  "id": "cox-study",
  "method": "survival",
  "range": "A1:D61",
  "headers": "first",
  "values": ["C", "D"],
  "survival": {"task": "cox", "time": "A", "event": "B", "timeOrigin": "enrollment day 0", "ties": "efron", "alpha": 0.05}
}
```

Save any validated recipe through `edzet_preview_chart` (`analyses`) and `edzet_apply_chart_changes`, and recompute later with `edzet_get_analysis`. XLSX conversion omits saved analysis recipes with an explicit loss report.

## Interactive dashboards, slicers, timelines and offline stories

Dashboards (`DashboardSpec`, schema 1) and narrative stories (`StorySpec`, schema 1) persist in workbook YAML frontmatter and participate in revision diffs and undo without mutating worksheet cells or formulas.

- **Panels:** Combine `chart` (including pivot-backed charts such as XY scatter/bubble), `analysis`, `scorecard` (guards zero baselines instead of fabricating `Inf`/`NaN`), `gauge` (distinguishes `over_limit`, `under_limit`, `ok` and `missing`), and `table` (stable typed sorting, keyboard paging and preserved worksheet `SourceRow` links).
- **Controls and cross-filtering:** Add `slicer`, `timeline` (UTC date serial bounds), `range` and `measure` controls. Controls marked `private: true` keep session overrides separate from saved `defaults`, and `selection.reset: true` restores defaults. Cross-filter links (`oneWay` or `bidirectional`) reject feedback loops at validation time with the exact cycle path. Statistical models refit on filtered rows only when `refitModels: true`; otherwise full-population estimates stay intact with a disclosure warning.
- **Offline stories and export:** Save ordered `StoryStep` view deltas with captions, alt text, reduced-motion settings, highlight IDs and optional offline map camera steps. Exporting a story (`html` or `svg`) strips hidden columns (`sheet.Cols[col] <= 0`) and unselected columns, records every stripped field in `dataAudit`, enforces a strict no-script CSP and verifies zero scripts and zero remote URLs.

Dashboard and story MCP tools follow the same optimistic preview/apply lifecycle as charts:

1. Call `edzet_list_dashboards` to read saved IDs and the current workbook version.
2. Call `edzet_preview_dashboard` with `dashboards` and/or `stories` changes to validate layouts and cross-filter graphs and obtain a `previewHash`.
3. Call `edzet_apply_dashboard_changes` with the exact request, `previewHash` and a unique `idempotencyKey`.
4. Call `edzet_evaluate_dashboard` to inspect live filtered panel results without writing, or `edzet_export_story` to generate a self-contained offline HTML or SVG export.

```json
{
  "id": "DOC_ID",
  "sheet": "Data",
  "dashboardId": "sales-dash",
  "selection": {
    "slicers": {"region-slicer": [{"kind": "text", "text": "South"}]},
    "timelines": {"date-tl": {"startDate": "2026-01-01", "endDate": "2026-03-31"}}
  }
}
```
