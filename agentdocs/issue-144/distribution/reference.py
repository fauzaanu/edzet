"""Generate an independent distribution oracle with exact interval comparisons."""
from fractions import Fraction
from pathlib import Path
from statistics import mean, median
import json

cases = {"histograms": [], "boxes": []}


def histogram(values, options, cuts, pareto=False):
    # The example boundaries are specified independently of the options.
    # Count each original observation in exactly one right-closed interval.
    groups = [[] for _ in range(len(cuts)+1)]
    for i, value in enumerate(values):
        groups[sum(value > cut for cut in cuts)].append(i)
    if pareto:
        groups.sort(key=lambda group: -len(group))
    cases["histograms"].append(dict(values=values, options=options, pareto=pareto,
                                    counts=list(map(len, groups)), indices=groups))


def box(values, method):
    ordered = sorted(map(Fraction, values))
    n = len(ordered)
    half = max(1, (n+int(method == "inclusive"))//2)
    q1, q3 = median(ordered[:half]), median(ordered[-half:])
    reach = Fraction(3, 2)*(q3-q1)
    inside = [x for x in ordered if q1-reach <= x <= q3+reach]
    indices = [i for i, v in enumerate(values) if v < min(inside) or v > max(inside)]
    expected = dict(column="A", count=n, missing=0, min=min(values), max=max(values),
                    low=float(min(inside)), high=float(max(inside)), q1=float(q1),
                    median=float(median(ordered)), q3=float(q3), mean=float(mean(ordered)),
                    outliers=len(indices))
    cases["boxes"].append(dict(values=values, quartiles=method, expected=expected, indices=indices))


for values in ([1, 2, 3, 4, 5, 6, 50], [9, 1, 3, 8, 2, 4], [7], [1, 2],
               [5, 5, 5, 5], [-40, 5, 5, 5, 5, 5, 5, 5, 80], [0, 2, 4, 4, 7]):
    for method in ["inclusive", "exclusive"]:
        box(values, method)

histogram([0, 1, 2, 3, 4, 5, 6, 7, 8], {"bins": 4}, [2, 4, 6])
histogram([0, 1, 3, 1, 8, 2, 1, 0, 7], {"width": 3}, [3, 6])
histogram([-1, 0, 0, 1, 2, 5, 7, 8, 9], {"bins": 2, "underflow": 0, "overflow": 8}, [0, 4, 8])
histogram([2, 2, 2, 2, 3, 4, 7, 9], {"bins": 4, "binning": "frequency"}, [2, 4])
histogram([2, 2, 2, 2], {"bins": 6}, [])
histogram([1, 3, 3, 4, 0, 0, 5], {"edges": [0, 2, 4]}, [0, 2, 4], True)
histogram([1, 2, 3, 4, 5, 6], {"edges": [2, 4]}, [2, 4], True)
histogram([1, 2, 3, 4], {"underflow": 5}, [])
histogram([1, 2, 3, 4], {"overflow": 0}, [])
histogram([0, 4, 8, 12, 16], {}, [4, 8, 12])
histogram([-8, 0, 16], {"bins": 3}, [0, 8])
histogram([1, 2, 3, 4, 5, 6, 9], {"width": 2, "underflow": 2, "overflow": 8}, [2, 4, 6, 8])
out = Path("internal/spreadsheets/testdata/distribution_reference.json")
out.write_text(json.dumps(cases, indent=2, allow_nan=False) + "\n")
