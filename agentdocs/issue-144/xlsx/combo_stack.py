"""Verify independently produced area/line and column/area combinations."""
from datetime import datetime
from pathlib import Path
import sys
from xml.etree import ElementTree
from zipfile import ZipFile

fixture = Path("internal/spreadsheets/testdata/xlsx_combo_stack.xlsx")


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Sales")
        ws.write_row("A1", ["Month", "A", "B", "Actual", "C", "D"])
        ws.write_row("A2", ["Jan", 12, 5, 8, 150, 210])
        ws.write_row("A3", ["Feb", 15, 8, 17, 100, 50])
        ws.write_row("A4", ["Mar", 10, 4, 11, 50, 90])

        def series(col, secondary=False):
            return {"name": ["Sales", 0, col], "values": ["Sales", 1, col, 3, col],
                    "categories": ["Sales", 1, 0, 3, 0], "y2_axis": secondary}

        area = book.add_chart({"type": "area", "subtype": "stacked"})
        area.add_series(series(1))
        area.add_series(series(2))
        line = book.add_chart({"type": "line"})
        line.add_series({**series(3), "trendline": {"type": "linear"}})
        area.combine(line)
        ws.insert_chart("H1", area)

        column = book.add_chart({"type": "column"})
        column.add_series(series(3))
        column.set_y_axis({"name": "Actual"})
        secondary = book.add_chart({"type": "area", "subtype": "stacked"})
        secondary.add_series(series(4, True))
        secondary.add_series(series(5, True))
        secondary.set_y2_axis({"name": "Forecast"})
        column.combine(secondary)
        ws.insert_chart("H19", column)


def verify(path):
    import openpyxl

    charts = openpyxl.load_workbook(path).active._charts
    assert len(charts) == 2
    area, line = charts[0]._charts
    assert area.grouping == "stacked" and len(area.series) == 2
    assert line.grouping == "standard" and line.series[0].trendline.trendlineType == "linear"
    assert area.series[1].val.numRef.f.endswith("!$C$2:$C$4")
    column, secondary = charts[1]._charts
    assert column.grouping == "clustered" and len(column.series) == 1
    assert secondary.grouping == "stacked" and len(secondary.series) == 2
    assert secondary.series[0].val.numRef.f.endswith("!$E$2:$E$4")
    assert secondary.series[1].val.numRef.f.endswith("!$F$2:$F$4")
    # openpyxl drops area group axis IDs at high level.
    with ZipFile(path) as book:
        root = ElementTree.fromstring(book.read("xl/charts/chart2.xml"))
    axes = {a.find("{*}axId").get("val"): a.find("{*}axPos").get("val")
            for a in root.findall(".//{*}valAx")}
    for tag, side in [("barChart", "l"), ("areaChart", "r")]:
        ids = root.findall(".//{*}" + tag + "/{*}axId")
        assert axes[ids[1].get("val")] == side
    print("Verified standalone and secondary area stacks with unstacked lines and columns")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
