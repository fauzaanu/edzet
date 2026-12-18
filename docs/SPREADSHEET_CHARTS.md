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
