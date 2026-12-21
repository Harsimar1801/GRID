import os
from pathlib import Path

parameter = int(os.environ["GRID_TASK_PARAMETER"])
parents = os.environ["GRID_TASK_PARENTS"]
result = parameter * parameter
if parents:
    result += sum(map(int, parents.split(",")))
    Path(os.environ["GRID_OUTPUT"], "value.txt").write_text(f"{result}\n", encoding="utf-8")
else:
    print(result)
