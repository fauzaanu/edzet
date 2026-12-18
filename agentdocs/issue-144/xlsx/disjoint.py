"""Test source gaps without including the intervening column in a chart cache."""
from datetime import datetime
from pathlib import Path
import sys
from zipfile import ZipFile

fixture = Path("internal/spreadsheets/testdata/xlsx_disjoint.xlsx")


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Data")
        ws.write_row("A1", ["Month", "Unused", "Sales", "Fees"])
        ws.write_row("A2", ["January", 123456789, 11, 2])
        ws.write_row("A3", ["February", 123456789, 14, 4])
        for i, mark in enumerate(["line", "column", "pie", "doughnut"]):
            chart = book.add_chart({"type": mark})
            for col in ([2] if mark in ["pie", "doughnut"] else [2, 3]):
                chart.add_series({"categories": ["Data", 1, 0, 2, 0],
                                  "values": ["Data", 1, col, 2, col],
                                  "name": ["Data", 0, col]})
            ws.insert_chart(18*i, 6, chart)


def verify(path):
    import openpyxl

    charts = openpyxl.load_workbook(path).active._charts
    assert len(charts) == 4
    for i, chart in enumerate(charts):
        assert len(chart.series) == (2 if i < 2 else 1)
        for col, series in zip(["C", "D"], chart.series):
            assert series.cat.strRef.f.endswith("!$A$2:$A$3")
            assert series.val.numRef.f.endswith(f"!${col}$2:${col}$3")
    with ZipFile(path) as book:
        for name in book.namelist():
            if name.startswith("xl/charts/"):
                assert b"123456789" not in book.read(name)
    print("Verified disjoint chart references and caches")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
