"""Edzet Data Notebook trend analysis. No package downloads or file I/O."""
from importlib.util import find_spec
from math import isfinite, sqrt
from statistics import mean, median


def numeric(value):
    return type(value) in (float, int) and isfinite(value)


def correlation(pairs):
    """Pairwise complete Pearson correlation. Constant series are undefined."""
    if len(pairs) < 2:
        return None
    xs, ys = zip(*pairs)
    x_bar, y_bar = mean(xs), mean(ys)
    dx = [x - x_bar for x in xs]
    dy = [y - y_bar for y in ys]
    norm = sqrt(sum(x*x for x in dx) * sum(y*y for y in dy))
    return round(sum(x*y for x, y in zip(dx, dy)) / norm, 4) if norm else None


def chart(values):
    low, high = min(0, min(values)), max(0, max(values))
    scale = 94 / (high - low or 1)
    zero = 12 + high * scale
    step = 600 / len(values)
    bars = [
        f'<rect x="{(i + 0.15)*step:.2f}" y="{min(zero, zero - v*scale):.2f}" '
        f'width="{step*0.7:.2f}" height="{abs(v)*scale:.2f}" rx="3"/>'
        for i, v in enumerate(values)
    ]
    return '<svg xmlns="http://www.w3.org/2000/svg" width="100%" viewBox="0 0 600 118">' + ''.join(bars) + '</svg>'


def analyze(request):
    libraries = [name for name in ("numpy", "pandas", "scipy", "matplotlib", "polars")
                 if find_spec(name) is not None]
    column = request.get("column", "Revenue")
    label = request.get("label", "Quarter")
    other = request.get("compare", "Users")
    rows = [r for r in request.get("rows", []) if numeric(r.get(column))]
    if not rows:
        raise ValueError(f"Run a SQL cell with numeric {column} values first.")
    values = [r[column] for r in rows]
    pairs = [(r[column], r[other]) for r in rows if numeric(r.get(other))]
    table = []
    rates = []
    for i, (row, value) in enumerate(zip(rows, values)):
        rate = None
        if i and values[i-1] != 0:
            rate = value / values[i-1] - 1
            rates.append(rate)
        table.append({"Period": row.get(label, i + 1), column: value,
                      "Growth": f"{rate:+.1%}" if rate is not None else "—"})
    if rates:
        projection = round(values[-1] * (1 + mean(rates)), 2)
        table.append({"Period": "Next (estimate)", column: projection, "Growth": f"{mean(rates):+.1%}"})
    result = {
        "text": "Python standard library · " + (", ".join(libraries) or "No optional libraries installed"),
        "table": {"columns": ["Period", column, "Growth"], "rows": table},
        "json": {"libraries": libraries, "count": len(values), "mean": mean(values),
                 "median": median(values), "correlation": correlation(pairs), "comparedWith": other,
                 "meanGrowth": mean(rates) if rates else None},
    }
    if request.get("chart"):
        result["svg"] = chart(values[:60])
    return result


analyze(input)
