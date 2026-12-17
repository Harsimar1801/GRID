from collections import Counter
import json
import os
import re
from pathlib import Path

counts = Counter()
with open(os.environ["GRID_INPUT"], encoding="utf-8") as dataset:
    for line in dataset:
        counts.update(re.findall(r"\w+", line.casefold()))
report = json.dumps(counts.most_common(20), ensure_ascii=False)
print(report)
Path(os.environ["GRID_OUTPUT"], "words.json").write_text(report, encoding="utf-8")
