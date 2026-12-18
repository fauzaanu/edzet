"""Verify that all chart roles refer to the designated later worksheet."""
from datetime import datetime
from pathlib import Path
import sys

fixture = Path("internal/spreadsheets/testdata/xlsx_cross_sheet.xlsx")
source = "O'Brien ދާއިރާ"
prefix = "'O''Brien ދާއިރާ'!"


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        board = book.add_worksheet("Overview")
        ws = book.add_worksheet(source)
        ws.right_to_left()
        board.write_row("A1", ["Ignore", "Ignore", "Local"])
        for row in range(1, 4):
            board.write_row(row, 0, ["Wrong", -99, 987654321])
        ws.write_row("A1", ["Month", "Day", "Sales"])
        ws.write_row("A2", ["Jan", 2, 10])
        ws.write_row("A3", ["Feb", 6, 13])
        ws.write_row("A4", ["Mar", 20])
        ws.write_formula("C4", "=C2+C3", None, 23)
        chart = book.add_chart({"type": "column"})
        chart.add_series({"name": [source, 0, 2], "categories": [source, 1, 0, 3, 0],
                          "values": [source, 1, 2, 3, 2],
                          "points": [None, {"fill": {"color": "#2233CC"}}]})
        board.insert_chart("E1", chart)
        scatter = book.add_chart({"type": "scatter"})
        scatter.add_series({"name": [source, 0, 2], "categories": [source, 1, 1, 3, 1],
                            "values": [source, 1, 2, 3, 2]})
        board.insert_chart("E19", scatter)


def verify(path):
    import openpyxl

    book = openpyxl.load_workbook(path)
    assert book[source]["C4"].value == "=C2+C3"
    assert not book[source]._charts and book[source].sheet_view.rightToLeft
    bars, scatter = book["Overview"]._charts
    bar, points = bars.series[0], scatter.series[0]
    assert bar.cat.strRef.f == prefix + "$A$2:$A$4"
    assert bar.cat.strRef.strCache.pt[1].v == "Feb"
    assert bar.dPt[0].idx == 1 and bar.dPt[0].spPr.solidFill.srgbClr == "2233CC"
    assert points.xVal.numRef.f == prefix + "$B$2:$B$4"
    for series, ref in [(bar, bar.val.numRef), (points, points.yVal.numRef)]:
        assert series.tx.strRef.f == prefix + "$C$1"
        assert ref.f == prefix + "$C$2:$C$4"
        assert [p.v for p in ref.numCache.pt] == [10, 13, 23]
    print("Verified chart ownership, later RTL sources, quoted names and formula caches")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
