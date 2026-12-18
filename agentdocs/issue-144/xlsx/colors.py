"""Check point colors and the category represented by each source index."""
from datetime import datetime
from pathlib import Path
import sys

fixture = Path("internal/spreadsheets/testdata/xlsx_colors.xlsx")


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Colors")
        ws.write_row("A1", ["Month", "Sales"])
        for row, pair in enumerate([("Jan", 1), ("Feb", None), ("Mar", 3), ("Apr", 4)], 1):
            ws.write_row(row, 0, pair)
        for i, mark in enumerate(["column", "bar", "pie", "doughnut"]):
            chart = book.add_chart({"type": mark})
            chart.add_series({"name": ["Colors", 0, 1], "categories": ["Colors", 1, 0, 4, 0],
                              "values": ["Colors", 1, 1, 4, 1],
                              "points": [{"fill": {"color": "#1166AA"}}, None,
                                         {"fill": {"color": "#CC3344"}}]})
            ws.insert_chart(i*18, 4, chart)


def verify(path):
    import openpyxl

    charts = openpyxl.load_workbook(path).active._charts
    assert len(charts) == 4
    for chart in charts:
        series = chart.series[0]
        colors = [(p.idx, p.spPr.solidFill.srgbClr) for p in series.dPt]
        assert colors == [(0, "1166AA"), (2, "CC3344")]
        assert series.cat.strRef.strCache.pt[2].v == "Mar"
    print("Verified editable point fills and missing-row indexes in four charts")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
