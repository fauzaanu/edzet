"""Rebuild the independent XLSX fixture, or check an Edzet export with openpyxl."""
from datetime import datetime
from pathlib import Path
import sys
from xml.etree import ElementTree
from zipfile import ZipFile

sheet_name = "ދާއިރާ O'Brien"
fixture = Path("internal/spreadsheets/testdata/xlsx_charts.xlsx")


def write_fixture():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        tab = book.add_worksheet(sheet_name)
        tab.right_to_left()
        tab.write_row("A1", ["Month", "Total", "Rate"])
        tab.write_row("A2", ["Jan", 12, 0.25])
        tab.write_row("A3", ["ފެބްރުއަރީ", 8, 0.5])
        tab.write_row("A4", ["March", None, 0.75])
        tab.write_row("A5", ["April", 4, 1])
        tab.write_formula("B5", "=B2-B3", None, 4)
        for index, mark in enumerate(["column", "line", "pie"]):
            chart = book.add_chart({"type": mark})
            chart.set_style([1, 17, 48][index])
            for col in range(1, 2 if mark == "pie" else 3):
                chart.add_series({
                    "name": [sheet_name, 0, col],
                    "categories": [sheet_name, 1, 0, 4, 0],
                    "values": [sheet_name, 1, col, 4, col],
                })
            chart.set_title({"name": f"އަދަދު & {mark}"})
            tab.insert_chart(2 + index * 18, 5, chart, {"x_offset": 8, "y_offset": 2})


def check_export(path):
    import openpyxl

    from openpyxl.chart.chartspace import ChartSpace

    # openpyxl's high-level plot reader drops chartSpace styles.
    with ZipFile(path) as book:
        for i, style in enumerate([1, 17, 48], 1):
            root = ElementTree.fromstring(book.read(f"xl/charts/chart{i}.xml"))
            assert ChartSpace.from_tree(root).style == style
    loaded = openpyxl.load_workbook(path)
    tab = loaded[sheet_name]
    assert tab["B5"].value == "=B2-B3"
    assert tab.sheet_view.rightToLeft
    # openpyxl groups one-cell anchors before two-cell anchors.
    charts = sorted(tab._charts, key=lambda c: c.anchor._from.row)
    assert [type(c).__name__ for c in charts] == ["BarChart", "LineChart", "PieChart", "BarChart"]
    for i, chart in enumerate(charts[:3]):
        assert chart.anchor._from.col == 5
        assert chart.anchor._from.row == 2 + 18*i
        assert chart.anchor._from.colOff == 8*9525
        assert chart.anchor._from.rowOff == 2*9525
        assert len(chart.series) == (1 if i == 2 else 2)
        first = chart.series[0]
        assert first.val.numRef.f == "'ދާއިރާ O''Brien'!$B$2:$B$5"
        assert first.cat.strRef.f == "'ދާއިރާ O''Brien'!$A$2:$A$5"
        assert first.tx.strRef.f == "'ދާއިރާ O''Brien'!$B$1"
        cache = first.val.numRef.numCache
        assert cache.ptCount == 4
        assert [(p.idx, p.v) for p in cache.pt] == [(0, 20), (1, 8), (3, 12)]
        assert first.cat.strRef.strCache.pt[1].v == "ފެބްރުއަރީ"
    combo = charts[3]
    assert len(combo._charts) == 2
    bar, line = combo._charts
    assert bar.y_axis.title.tx.rich.p[0].r[0].t == "Sales (USD)"
    assert line.y_axis.title.tx.rich.p[0].r[0].t == "Margin (%)"
    assert line.y_axis.axPos == "r" and bar.y_axis.axPos == "l"
    assert bar.series[0].graphicalProperties.solidFill.srgbClr == "346788"
    assert line.series[0].graphicalProperties.line.solidFill.srgbClr == "fea012"
    assert line.series[0].val.numRef.f.endswith("!$C$2:$C$5")
    for series, error in [(bar.series[0], 4.5), (line.series[0], 0.02)]:
        assert series.trendline.trendlineType == "linear"
        assert series.errBars.errValType == "fixedVal"
        assert series.errBars.val == error
    print(f"openpyxl {openpyxl.__version__} verified {len(tab._charts)} editable charts")


if __name__ == "__main__":
    if len(sys.argv) == 1:
        write_fixture()
    else:
        check_export(sys.argv[1])
