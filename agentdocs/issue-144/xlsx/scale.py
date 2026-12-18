"""Exercise native scale bounds, crossing positions, formats and grid visibility."""
from datetime import datetime
from pathlib import Path
import sys
from xml.etree import ElementTree
from zipfile import ZipFile

fixture = Path("internal/spreadsheets/testdata/xlsx_scale.xlsx")
cases = [
    ("line", 1, 1000, 10, "0.000E+00", True),
    ("column", -1, 10, 0, '"MVR "#,##0.00', False),
    ("bar", -10, 10, 0, "#,##0", True),
    ("area", 0, 10, 0, "0.0%", False),
]


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Scales")
        ws.write_row("A1", ["Month", "Sales"])
        for row, pair in enumerate([("Jan", 2), ("Feb", 4), ("Mar", 8)], 1):
            ws.write_row(row, 0, pair)
        for i, (mark, lo, hi, crossing, fmt, grid) in enumerate(cases):
            chart = book.add_chart({"type": mark})
            chart.add_series({"name": ["Scales", 0, 1], "categories": ["Scales", 1, 0, 3, 0],
                              "values": ["Scales", 1, 1, 3, 1]})
            options = {"min": lo, "max": hi, "crossing": crossing, "num_format": fmt,
                       "major_gridlines": {"visible": grid}}
            if mark == "line":
                options["log_base"] = 10
            (chart.set_x_axis if mark == "bar" else chart.set_y_axis)(options)
            ws.insert_chart(i*18, 4, chart)


def verify(path):
    import openpyxl

    from openpyxl.chart.axis import NumericAxis, TextAxis

    charts = openpyxl.load_workbook(path).active._charts
    assert len(charts) == len(cases)
    for chart, (mark, lo, hi, crossing, fmt, grid) in zip(charts, cases):
        axis, category = chart.y_axis, chart.x_axis
        if mark == "area":
            # openpyxl replaces area chart axes on high-level import.
            with ZipFile(path) as book:
                root = ElementTree.fromstring(book.read("xl/charts/chart4.xml"))
            axis = NumericAxis.from_tree(root.find(".//{*}valAx"))
            category = TextAxis.from_tree(root.find(".//{*}catAx"))
        assert (axis.scaling.min, axis.scaling.max) == (lo, hi)
        assert axis.scaling.logBase == (10 if mark == "line" else None)
        assert category.crossAx == axis.axId
        assert category.crossesAt == crossing
        assert axis.numFmt.formatCode == fmt and not axis.numFmt.sourceLinked
        assert (axis.majorGridlines is not None) == grid
    print("Verified four native value scales, grid visibility, crossings and formats")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
