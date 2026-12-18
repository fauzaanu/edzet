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
