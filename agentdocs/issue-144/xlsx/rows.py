"""Category charts with one editable series per worksheet row."""
from datetime import datetime
from pathlib import Path
import sys

fixture = Path("internal/spreadsheets/testdata/xlsx_rows.xlsx")


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        view = book.add_worksheet("View")
        data = book.add_worksheet("History")
        data.write_row("C5", ["Month", "Jan", "Feb", "Mar", "Apr"])
        data.write_row("C6", ["Sales", 10, None, 12, 14])
        data.write_row("C7", ["Fees", 2, 3, 4, 5])
        for i, kind in enumerate(["line", "area", "column", "bar", "pie", "doughnut"]):
            spec = {"type": kind}
            if kind == "area":
                spec["subtype"] = "stacked"
            chart = book.add_chart(spec)
            for row in ([5] if kind in ["pie", "doughnut"] else [5, 6]):
                chart.add_series({"name": ["History", row, 2],
                                  "categories": ["History", 4, 3, 4, 6],
                                  "values": ["History", row, 3, row, 6]})
            view.insert_chart(i*18, 4, chart)


def verify(path):
    import openpyxl

    charts = openpyxl.load_workbook(path)["View"]._charts
    assert len(charts) == 6
    assert charts[1].grouping == "stacked"
    for i, chart in enumerate(charts):
        assert len(chart.series) == (2 if i < 4 else 1)
        for row, series in enumerate(chart.series, 6):
            assert series.cat.strRef.f == "History!$D$5:$G$5"
            assert series.tx.strRef.f == f"History!$C${row}"
            assert series.val.numRef.f == f"History!$D${row}:$G${row}"
            if row == 6:
                assert [(p.idx, p.v) for p in series.val.numRef.numCache.pt] == [(0, 10), (2, 12), (3, 14)]
    print("Verified six row-oriented families, cross-sheet headers and cache gaps")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
