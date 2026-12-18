"""Regenerate the independent pivot window fixture with Python and SQLite."""
import json
from pathlib import Path
import sqlite3

rows = [
    [3, "މާލެ", "2024-02-29", 4, 2],
    [4, "B", "2024-03-01", -7, 1],
    [8, "C", "2024-03-31", 3, 0],
    [9, "D", "2024-04-01", 10, 5],
    [11, "B", "2024-03-05", None, 2],
    [13, "މާލެ", "2024-02-01", 6, 3],
    [15, "E", "2024-04-01", 10, 4],
    [19, "C", "2025-01-01", 2, 2],
    [20, "F", "2025-01-31", None, 1],
    [23, "B", "2025-01-31", 1, 2],
    [24, "C", "2024-02-11", 1, 3],
    [26, "F", "2024-04-02", 0, 0],
]
db = sqlite3.connect(":memory:")
db.row_factory = sqlite3.Row
db.execute("create table sales(id integer primary key, region, day, amount real, units real)")
db.executemany("insert into sales values (?,?,?,?,?)", rows)
db.executescript("""
create view ranked as
select region, row_number() over(order by sum(amount) desc, min(id)) as pos
from sales group by region;
create view folded as
select id, case when pos <= 2 then 'text:' || region else '(Other)' end as label,
       min(pos,3) as ix, strftime('%Y-%m', day) as month, amount, amount/units as ratio
from sales join ranked using(region);
create view measures as
select id,label,ix,month,'C' as field,amount as x from folded
union all select id,label,ix,month,'ratio',ratio from folded;
""")
expected = []
for rec in db.execute("""
select label,ix,month,field,sum(x) as raw,count(x) as n,count(*)-count(x) as missing,
       100.0*sum(x)/sum(sum(x)) over(partition by field) as percent,
       sum(sum(x)) over(partition by month,field order by ix) as running,
       sum(count(*)) over(partition by month,field order by ix) as seen
from measures group by label,ix,month,field
order by ix, (select min(id) from folded f where f.month=measures.month),field
"""):
    item = dict(rec)
    for op, key in [("=", "ids"), ("<=", "cumulative")]:
        query = f"""select id from measures where ix {op} :ix and month=:month
                    and field=:field and x is not null order by ix,id"""
        item[key] = [r[0] for r in db.execute(query, item)]
    expected.append(item)
Path(__file__).with_name("windows.json").write_text(
    json.dumps(dict(rows=rows, expected=expected), ensure_ascii=False, indent=2) + "\n",
    encoding="utf-8",
)
print(sqlite3.sqlite_version, len(expected))
