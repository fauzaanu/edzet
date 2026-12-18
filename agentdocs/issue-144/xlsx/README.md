# Editable XLSX chart checks

On 18 December 2026, XlsxWriter 3.2.5 and openpyxl 3.1.5 produced the original workbooks in
`internal/spreadsheets/testdata/xlsx_*.xlsx`. The Go reader followed the
worksheet and drawing relationships. The Go writer rebuilt the chart caches
from the current cells. openpyxl 3.1.5 then opened the chart exports.
Neither Python package ships with Edzet.

| Fixture | Verified evidence |
|---|---|
| `xlsx_charts.xlsx` | Three two-cell anchors with offsets, mixed-script sheet and categories, quoted apostrophe, grouped columns, lines and pie. The openpyxl ChartSpace reader verifies native style IDs 1, 17 and 48. After changing B2 to 20, the exported B5 formula cache equals 12. The missing point at B4 stays absent. The checker also verifies a new one-cell combo chart, axis titles, independent scales, RGB overrides, linear trends and fixed error amounts. |
| `xlsx_office.xlsx` | Ten editable charts through both readers. Includes one combo, stacked and percentage variants of columns, horizontal bars, lines and areas, and a single-ring doughnut. |
| `xlsx_xy.xlsx` | openpyxl generated the scatter and bubble charts. Separate X columns preserve irregular order. The checker verifies straight and smooth connections, marker visibility, numeric axis titles, bubble area encoding and cache values. |
| `xlsx_rows.xlsx` | Six chart types use category labels and numeric series arranged horizontally on another tab. openpyxl checks horizontal references, individual series titles, stacking and gaps. Go also covers single-cell rows, the last XLSX column at row 50,000, elapsed spacing, bounds, mixed signs and rejecting misaligned source rows. |
| `xlsx_cross_sheet.xlsx` | The first worksheet holds two drawings with conflicting local data. All column and scatter roles reference a later RTL worksheet whose name contains an apostrophe. openpyxl checks the source formulas, cached formula result and point label. Go tests subsequent edits, missing worksheets, mixed references, external workbook references and domain checks. |
| `xlsx_combo_stack.xlsx` | A primary stacked area shares a scale with an unstacked trend line. A second chart combines clustered columns and secondary stacked areas. openpyxl checks formulas and grouping. ElementTree checks the native axis links omitted by the high-level area reader. Go also checks nonadjacent interleaved areas on both axes, mixed signs, and unsupported unstacked combo bounds. |
| `xlsx_scale.xlsx` | Native value bounds, category crossings, logarithmic base, major grid visibility and numeric labels on line, column, horizontal bar and area charts. The checker reads area axes using openpyxl’s NumericAxis and TextAxis XML readers because its high-level interface substitutes default axes. Go tests editing a value, refusing clipped exports and reporting imports that hide observations. |
| `xlsx_colors.xlsx` | XlsxWriter point fills bind to January and March across four chart families. openpyxl checks the numeric source indexes across a blank in February. Go tests category reordering, duplicate labels, formulas, palette fills and nine themed chart types. |
| `xlsx_elapsed.xlsx` | Repeated dates and gaps retain numeric category references and caches. openpyxl checks two line date axes with and without markers. It substitutes a text axis for the original and exported area charts, so ElementTree checks the native date axis, day unit and axis links directly. |
| `xlsx_disjoint.xlsx` | Column, line, pie and doughnut charts share categories in A and use values in C or C and D. The checker verifies the formulas and confirms the skipped value in B never enters chart caches. Go also tests a dual-axis combo. |
| `xlsx_sparks.xlsx` | Three native Excel 2010 sparkline groups. The Go tests cover a blank and custom numeric limits. Python's XML parser independently checks the output groups, source and destination references and fixed limits. openpyxl does not preserve this worksheet extension. |

## Reproduce from the repository root

The scripts use a fresh temporary directory and leave the current fixtures
untouched when given a file to check.

```sh
work=$(mktemp -d)
uv venv "$work/env"
uv pip install --python "$work/env/bin/python" xlsxwriter==3.2.5 openpyxl==3.1.5
scripts=agentdocs/issue-144/xlsx
go test ./internal/spreadsheets -run 'XLSX|Sparkline' -count=1
go run "$scripts/roundtrip.go" "$work/check.xlsx"
"$work/env/bin/python" "$scripts/fixture.py" "$work/check.xlsx"
for kind in office sparks xy disjoint elapsed colors scale combo_stack cross_sheet rows
do
  go run "$scripts/roundtrip.go" "$work/$kind.xlsx" "internal/spreadsheets/testdata/xlsx_$kind.xlsx"
  "$work/env/bin/python" "$scripts/$kind.py" "$work/$kind.xlsx"
done
for kind in office xy disjoint elapsed colors scale combo_stack cross_sheet rows
do
  go run "$scripts/roundtrip.go" "$work/$kind-fixed.xlsx" "internal/spreadsheets/testdata/xlsx_$kind.xlsx" --extend
  "$work/env/bin/python" "$scripts/$kind.py" "$work/$kind-fixed.xlsx"
done
```

The `--extend` pass shortens each seed to its header and first observation
and enables automatic growth. All nine readers above confirmed the exported
fixed formulas and caches still span the original observations. The conversion
report must list one `dynamic_range` loss per chart, even when the seed did
not grow. The strict exporter rejects that loss. Go tests check stop-on-blank
behavior, source immutability and rejection when growth exceeds the cell
budget.

Running a Python script without arguments regenerates its fixture. Test
assertions compare chart semantics independently of XML prefixes, ZIP layout
and whether the reader groups anchors by kind.

## Conversion boundaries

The strict Go entry points reject reported losses. The corresponding
`ReadXLSXWithReport` and `WriteXLSXWithReport` APIs return structured codes
with sheet, chart ID or sparkline cell, and detail. Callers must review
losses before publishing converted files. Source formulas take precedence
over third-party point caches. Category charts require ordered, distinct
columns in one sheet with aligned data rows, or a contiguous rectangle of
series rows with the first row holding the shared categories. Single-cell
row bindings carry an orientation hint in the drawing name. XY series may select separate
columns within the same row window. The common source sheet may differ
from the drawing’s owner. All worksheets load before chart bindings resolve. The import keeps one-cell and
two-cell anchor geometry in chart extension metadata. Built-in style IDs
1 through 48 survive Edzet storage for re-export. Their rendered appearance
depends on the destination workbook theme. Explicit Edzet palettes use
editable RGB series and point fills. A drawing name carries the palette
identifier so matching generated colors can be recognized on reimport.
The importer treats colors equal to the palette as inherited. Formula-derived
labels or weights may require a manual check of point overrides.

Dedicated chart sheets, multiple source worksheets within a chart, unsupported styling and
unknown extensions remain incomplete. The report flags recognized losses,
including ambiguous point overrides, unsupported grouping, unbound axis titles, mixed-sign percentage
conversions, extra pie series, linked sparkline limits and stepped-area conversion.
Unstacked line, column, horizontal and area value axes retain explicit numeric
bounds and crossing. The logarithmic option is available on lines. Numeric
labels support grouped numbers, MVR currency, percentages and scientific
notation with zero through six decimals. Visible automatic major grids and
explicitly enabled major grids can share the same native representation.
Imports with explicit limits or crossings flag formula-dependent domains for
a recalculation check. The reader avoids executing formulas during these checks.
In stacked combinations, each axis has an independent area stack. The
writer retains source indexes and order while grouping nonadjacent columns.
Mixed signs on one axis require checking the destination’s area baseline.
Only the areas stack. Percentage combinations, trend and error overlays on
stacked areas, and numeric limits on combo axes are unsupported.
Percentage imports flag uncertain signs when formulas or the inspection
budget prevent a check. Date axes use a day as the finest base unit.
Fractional serials remain numeric, with an export warning about placement.
Elapsed charts from 1904-epoch workbooks require rebasing before use.
The reader does not guarantee coverage of every possible vendor extension.
Native Excel sparklines occupy a worksheet extension and have no equivalent
Edzet scalar summary in their host cell. Check dependent formulas separately.
No Microsoft Excel, Google Sheets or mobile application was used. Application
rendering, hidden-source semantics and complete formatting parity remain open.
