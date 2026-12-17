import json
import sys
from pathlib import Path
import os

n = int(sys.argv[1])
if not 0 <= n <= 100_000:
    raise ValueError("n must be between 0 and 100000")
result = {"count": n, "sum_of_squares": sum(x * x for x in range(1, n + 1))}
report = json.dumps(result)
print(report)
Path(os.environ["GRID_OUTPUT"], "result.json").write_text(report, encoding="utf-8")
