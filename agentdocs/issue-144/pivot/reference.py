"""Regenerate pivot reference populations using exact rational arithmetic."""
from datetime import date
from fractions import Fraction
import json
from pathlib import Path

rows = [
    ["Region", "Store", "Date", "Channel", "Revenue", "Cost", "Units"],
    ["North", "A", "2024-01-03", "Web", "12", "5", "2"],
    ["North", "A", "2024-04-01", "Shop", "3", "2", "0"],
    ["North", "B", "2024-06-30", "Web", "9", "3", "3"],
    ["South", "C", "2024-12-31", "Shop", "-5", "4", "1"],
    ["South", "C", "2025-01-01", "Web", "", "2", "0"],
    ["East", "D", "2024-01-10", "Web", "4", "#N/A", "2"],
    ["East", "D", "2024-01-10", "Web", "6", "2", "3"],
    ["East", "D", "2024-01-11", "Web", "1", "0.5", "3"],
]

def value(field, row):
    try:
        revenue = Fraction(row[4])
        if field == "Profit":
            return revenue - Fraction(row[5])
        if field == "Per unit":
            return revenue / Fraction(row[6])
        return revenue
    except (ValueError, ZeroDivisionError):
        return None

def keys(row):
    day = date.fromisoformat(row[2])
    return (("text:" + row[0], "text:" + row[1]),
            (f"{day.year}-Q{(day.month-1)//3+1}", "text:" + row[3]))

# For every pair of axis prefixes, independently select matching rows from
# the input. No subtotal or grand total uses another aggregate as its input.
expected = []
for depth in range(3):
    for width in range(3):
        groups = {(g[:depth], c[:width]) for g, c in map(keys, rows[1:])}
        for group, column in sorted(groups):
            indexes = [i for i, r in enumerate(rows[1:], 2)
                       if keys(r)[0][:depth] == group and keys(r)[1][:width] == column]
            for field in ["E", "Profit", "Per unit"]:
                valid = {i: value(field, rows[i-1]) for i in indexes
                         if value(field, rows[i-1]) is not None}
                values = list(valid.values())
                stats = ([sum(values), len(values), sum(values)/len(values), min(values), max(values)]
                         if values else [None, 0, None, None, None])
                expected.append(dict(group=group, column=column, field=field, drill=list(valid),
                                     missing=len(indexes)-len(valid),
                                     estimates=[float(x) if x is not None else None for x in stats]))
path = Path("internal/spreadsheets/testdata/analysis_pivot_reference.json")
with path.open("w", encoding="utf8") as out:
    out.write('{"rows":' + json.dumps(rows) + ',\n"expected":[\n')
    out.write(",\n".join(json.dumps(x, separators=(",", ":")) for x in expected))
    out.write("\n]}\n")
print(len(expected)*5, "expected results from", len(expected), "populations")
