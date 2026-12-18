"""Create chart fixtures with XlsxWriter and validate re-exports with openpyxl."""
from datetime import datetime
from pathlib import Path
import sys

fixture = Path("internal/spreadsheets/testdata/xlsx_office.xlsx")


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Office")
        ws.write_row("A1", ["Month", "Sales", "Rate"])
        ws.write_row("A2", ["Jan", 1800, 0.4])
        ws.write_row("A3", ["Feb", 2400, 0.6])
        ws.write_row("A4", ["Mar", 3600, 0.2])

        def series(col):
            return {"name": ["Office", 0, col], "values": ["Office", 1, col, 3, col],
                    "categories": ["Office", 1, 0, 3, 0]}

        primary = book.add_chart({"type": "column"})
        primary.add_series({**series(1), "fill": {"color": "#346788"},
                            "trendline": {"type": "linear"},
                            "y_error_bars": {"type": "fixed", "value": 4.5}})
        primary.set_y_axis({"name": "Sales (USD)"})
        secondary = book.add_chart({"type": "line"})
        secondary.add_series({**series(2), "line": {"color": "#FEA012"}, "y2_axis": True})
        secondary.set_y2_axis({"name": "Rate (%)"})
        primary.combine(secondary)
        ws.insert_chart("E1", primary)
        for index, mark in enumerate(["column", "bar", "line", "area"]):
            for offset, grouping in enumerate(["stacked", "percent_stacked"]):
                chart = book.add_chart({"type": mark, "subtype": grouping})
                for col in [1, 2]:
                    chart.add_series(series(col))
                ws.insert_chart(18 * (2 * index + offset + 1), 4, chart)
        ring = book.add_chart({"type": "doughnut"})
        ring.add_series(series(1))
        ws.insert_chart(18 * 9, 4, ring)


def verify(path):
    import openpyxl

    charts = openpyxl.load_workbook(path).active._charts
    assert len(charts) == 10
    primary, secondary = charts[0]._charts
    assert primary.series[0].trendline.trendlineType == "linear"
    assert primary.series[0].errBars.val == 4.5
    assert secondary.y_axis.title.tx.rich.p[0].r[0].t == "Rate (%)"
    for index, chart in enumerate(charts[1:9]):
        assert chart.grouping == ("stacked" if index % 2 == 0 else "percentStacked")
        if index < 4:
            assert chart.barDir == ("col" if index < 2 else "bar")
        assert len(chart.series) == 2
        assert chart.series[1].val.numRef.f.endswith("!$C$2:$C$4")
    assert charts[9].__class__.__name__ == "DoughnutChart"
    print(f"openpyxl {openpyxl.__version__} verified {len(charts)} office charts")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
