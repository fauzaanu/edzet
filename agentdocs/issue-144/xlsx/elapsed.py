"""Verify native date axes, numeric category caches and marker settings."""
from datetime import datetime
from pathlib import Path
import sys
from xml.etree import ElementTree
from zipfile import ZipFile

fixture = Path("internal/spreadsheets/testdata/xlsx_elapsed.xlsx")


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Daily")
        date = book.add_format({"num_format": "yyyy-mm-dd"})
        ws.write_row("A1", ["Day", "Rain"])
        for i, serial in enumerate([45000, 45001, 45001, 45020], 1):
            ws.write_number(i, 0, serial, date)
            ws.write_number(i, 1, 2*i)
        for i, mark in enumerate(["line", "line", "area"]):
            chart = book.add_chart({"type": mark})
            series = {"name": ["Daily", 0, 1], "categories": ["Daily", 1, 0, 4, 0],
                      "values": ["Daily", 1, 1, 4, 1]}
            if mark == "line":
                series["marker"] = {"type": "none" if i else "circle"}
            chart.add_series(series)
            chart.set_x_axis({"date_axis": True, "num_format": "yyyy-mm-dd"})
            ws.insert_chart(i*18, 4, chart)


def verify(path):
    import openpyxl

    charts = openpyxl.load_workbook(path).active._charts
    assert len(charts) == 3
    for i, chart in enumerate(charts):
        # openpyxl 3.1.5 substitutes TextAxis on AreaChart, even for the
        # original XlsxWriter workbook. Check its date axis directly.
        if i < 2:
            assert chart.x_axis.__class__.__name__ == "DateAxis"
            assert chart.x_axis.baseTimeUnit == "days"
        else:
            with ZipFile(path) as book:
                root = ElementTree.fromstring(book.read("xl/charts/chart3.xml"))
            axis = root.find(".//{*}dateAx")
            assert axis.find("{*}baseTimeUnit").get("val") == "days"
            ids = {a.get("val") for a in root.findall(".//{*}areaChart/{*}axId")}
            assert axis.find("{*}axId").get("val") in ids
            assert axis.find("{*}crossAx").get("val") in ids
        series = chart.series[0]
        ref = series.cat.numRef
        assert ref.f.endswith("!$A$2:$A$5")
        assert [p.v for p in ref.numCache.pt] == [45000, 45001, 45001, 45020]
        if i < 2:
            assert series.marker.symbol == ("circle" if not i else None)
    print("Verified elapsed date axes, repeated dates, gaps and line markers")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
