import json
import os
from pathlib import Path

data = json.loads(Path(os.environ["GRID_INPUT"]).read_text(encoding="utf-8"))
a, b = data["a"], data["b"]
if not (1 <= len(a) <= 32 and 1 <= len(b) <= 32 and 1 <= len(b[0]) <= 32):
    raise ValueError("matrix dimensions must be between 1 and 32")
if any(len(row) != len(b) for row in a) or any(len(row) != len(b[0]) for row in b):
    raise ValueError("incompatible matrix dimensions")
columns = list(zip(*b))
product = [[sum(x * y for x, y in zip(row, col)) for col in columns] for row in a]
report = json.dumps(product)
print(report)
Path(os.environ["GRID_OUTPUT"], "product.json").write_text(report, encoding="utf-8")
