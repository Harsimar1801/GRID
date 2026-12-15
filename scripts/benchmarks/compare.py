"""Summarize verified parallel trials against a matching one-worker baseline."""
import argparse
from datetime import datetime
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import main, read_json


def concurrency(attempts):
    points = []
    for attempt in attempts:
        if attempt["outcome"] == "success" and attempt.get("started_at") and attempt.get("ended_at"):
            start = datetime.fromisoformat(attempt["started_at"])
            end = datetime.fromisoformat(attempt["ended_at"])
            if end > start:
                points.extend(((start, 1), (end, -1)))
    peak = active = 0
    for _, change in sorted(points):
        active += change
        peak = max(peak, active)
    return peak


def measure(path):
    report = read_json(path)
    if report["format"] != 1 or report["status"] != "verified" or report["scenario"] not in (1, 2, 3):
        raise ValueError("comparison requires a verified baseline or scaling trial")
    participants = set()
    peak = 0
    seconds = 0.0
    for item in report["shards"]:
        attempts = read_json(path.parent / (Path(item["source"]).stem + "-final.json"))["activity"]["attempts"]
        if len(attempts) != item["partitions"] or any(a["outcome"] != "success" for a in attempts):
            raise ValueError("scaling comparison requires a complete attempt history without retries")
        participants.update(a["worker_id"] for a in attempts)
        peak = max(peak, concurrency(attempts))
        seconds += item["submission_to_success_seconds"]
    expected = report["scenario"]
    if len(participants) != expected or peak != expected or seconds <= 0:
        raise ValueError(f"scenario {expected} requires {expected} successful and overlapping workers")
    return report, participants, seconds


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("trials", type=Path, nargs="+")
    args = parser.parse_args()
    baseline, _, baseline_seconds = measure(args.baseline)
    if baseline["scenario"] != 1:
        raise ValueError("first report must be scenario 1")
    for path in args.trials:
        report, participants, seconds = measure(path)
        if any(report[k] != baseline[k] for k in ("input", "settings", "topology", "cluster")):
            raise ValueError("reports must share input, settings, topology and cluster")
        speedup = baseline_seconds / seconds
        print(json.dumps({"trial": report["trial"], "label": report["label"], "topology": report["topology"],
                          "workers": sorted(participants), "seconds": seconds,
                          "input_bytes_per_second": report["input"]["bytes"] / seconds,
                          "speedup": speedup, "parallel_efficiency": speedup / len(participants)}))


if __name__ == "__main__":
    main(cli)
