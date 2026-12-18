"""Generate Excel 2010 sparkline groups, then verify an Edzet export as XML."""
from datetime import datetime
from pathlib import Path
from xml.etree import ElementTree as ET
import sys
import zipfile

fixture = Path("internal/spreadsheets/testdata/xlsx_sparks.xlsx")
namespace = {"x": "http://schemas.microsoft.com/office/spreadsheetml/2009/9/main",
             "m": "http://schemas.microsoft.com/office/excel/2006/main"}


def create():
    import xlsxwriter

    with xlsxwriter.Workbook(fixture) as book:
        book.set_properties({"created": datetime(2026, 1, 1)})
        ws = book.add_worksheet("Sales")
        for i, kind in enumerate(["line", "column", "win_loss"], start=1):
            ws.write_row(f"A{i}", [-4, 3, None, 7])
            settings = {"range": f"Sales!A{i}:D{i}", "type": kind}
            if i == 2:
                settings.update({"min": -5, "max": 10})
            ws.add_sparkline(f"E{i}", settings)


def verify(path):
    with zipfile.ZipFile(path) as book:
        root = ET.fromstring(book.read("xl/worksheets/sheet1.xml"))
    groups = root.findall(".//x:sparklineGroup", namespace)
    assert len(groups) == 3
    for i, kind in enumerate(["line", "column", "stacked"], start=1):
        group = groups[i-1]
        assert group.get("type", "line") == kind
        assert group.find(".//m:f", namespace).text == f"Sales!A{i}:D{i}"
        assert group.find(".//m:sqref", namespace).text == f"E{i}"
        if i == 2:
            assert group.get("manualMin") == "-5"
            assert group.get("manualMax") == "10"
    print("Verified native line, column and win/loss XLSX sparkline groups")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        verify(sys.argv[1])
    else:
        create()
