import csv
import json
import os
from pathlib import Path

with open(os.environ["GRID_INPUT"], encoding="utf-8", newline="") as dataset:
    values = [int(row["amount"]) for row in csv.DictReader(dataset)]
report = json.dumps({"count": len(values), "sum": sum(values)})
print(report)
Path(os.environ["GRID_OUTPUT"], "summary.json").write_text(report, encoding="utf-8")
