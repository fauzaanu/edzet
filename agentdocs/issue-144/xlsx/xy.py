"""Generate independent XY bindings and inspect native series with openpyxl."""
from datetime import datetime
from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED
from io import BytesIO
import re
import sys

from openpyxl import Workbook, load_workbook
from openpyxl.chart import BubbleChart, ScatterChart, Reference, Series
from openpyxl.chart.marker import Marker

fixture = Path("internal/spreadsheets/testdata/xlsx_xy.xlsx")


def create():
    book = Workbook()
    book.properties.created = datetime(2026, 1, 1)
    tab = book.active
    tab.title = "XY"
    for row in [
        ["Time", "Sales", "Elapsed", "Visits", "Size"],
        [1, 7, 0, 4, 4], [9, 5, 2, 12, 16], [2, 10, 19, 6, 1],
    ]:
        tab.append(row)

    def ref(col, header=False):
        return Reference(tab, min_col=col, min_row=1 if header else 2, max_row=4)

    scatter = ScatterChart()
    scatter.x_axis.title = "Time"
    scatter.y_axis.title = "Sales"
    scatter.scatterStyle = "lineMarker"
    for col in [2, 4]:
        series = Series(ref(col, True), ref(col-1), title_from_data=True)
        series.marker = Marker(symbol="circle" if col == 2 else "none")
        series.smooth = col == 4
        series.graphicalProperties.line.solidFill = "145A85"
        scatter.series.append(series)
    tab.add_chart(scatter, "G3")
    bubble = BubbleChart()
    bubble.sizeRepresents = "area"
    bubble.series.append(Series(ref(2, True), ref(1), ref(5), title_from_data=True))
    tab.add_chart(bubble, "G21")
    data = BytesIO()
    book.save(data)
    with ZipFile(data) as original, ZipFile(fixture, "w") as result:
        for name in original.namelist():
            raw = original.read(name)
            if name == "docProps/core.xml":
                raw = re.sub(rb"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ?", b"2026-01-01T00:00:00Z", raw)
            result.writestr(ZipInfo(name), raw, compress_type=ZIP_DEFLATED)


def verify(path):
    scatter, bubble = load_workbook(path)["XY"]._charts
    assert isinstance(scatter, ScatterChart) and isinstance(bubble, BubbleChart)
    assert scatter.x_axis.title.tx.rich.p[0].r[0].t == "Time"
    assert scatter.y_axis.title.tx.rich.p[0].r[0].t == "Sales"
    first, second = scatter.series
    assert first.xVal.numRef.f.endswith("!$A$2:$A$4")
    assert second.xVal.numRef.f.endswith("!$C$2:$C$4")
    assert second.yVal.numRef.f.endswith("!$D$2:$D$4")
    assert first.marker.symbol == "circle" and second.marker.symbol is None
    assert not first.smooth and second.smooth
    assert [p.v for p in first.xVal.numRef.numCache.pt] == [1, 9, 2]
    assert bubble.sizeRepresents == "area"
    assert bubble.series[0].bubbleSize.numRef.f.endswith("!$E$2:$E$4")
    assert [p.v for p in bubble.series[0].bubbleSize.numRef.numCache.pt] == [4, 16, 1]
    print("Verified independent XY bindings, marker and line options, bubble area and caches")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
