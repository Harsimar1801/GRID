"""Submit a deterministic corpus, verify artifacts independently and save trial evidence."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import re
import sys
import time
from urllib.parse import urlencode
from uuid import UUID, uuid4

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import API, APIError, api_options, main, now, read_json, write_json

PART = re.compile(r"part-[0-9]{8,}\.txt")
TERMINAL = {"succeeded", "failed", "cancelled"}
FIELDS = ("lines", "words", "runes", "bytes")


def reference(path):
    """Single-machine reference and input digest from the actual file bytes."""
    stats = dict.fromkeys(FIELDS, 0)
    hasher = hashlib.sha256()
    with path.open("rb") as stream:
        for line in stream:
            if len(line) != 128 or not line.endswith(b"\n") or not line.isascii():
                raise ValueError(f"invalid fixture record in {path.name}")
            hasher.update(line)
            stats["lines"] += 1
            stats["words"] += len(line.split())
            stats["bytes"] += len(line)
    stats["runes"] = stats["bytes"]
    return stats, hasher.hexdigest()


def upload(api, source):
    boundary = uuid4().hex
    head = (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; '
            f'filename="{source.name}"\r\nContent-Type: text/plain\r\n\r\n').encode()
    tail = f"\r\n--{boundary}--\r\n".encode()
    with source.open("rb") as stream:
        return api.request("POST", "/v1/datasets?" + urlencode({"format": "text", "name": "trial-" + source.stem}),
                           itertools.chain([head], iter(lambda: stream.read(1 << 20), b""), [tail]),
                           {"Content-Type": "multipart/form-data; boundary=" + boundary,
                            "Content-Length": str(len(head) + source.stat().st_size + len(tail))}, expected=(201,))


def check_artifact(response, expected, destination):
    limit = 4096
    raw = response.read(limit + 1)
    checksum = hashlib.sha256(raw).hexdigest()
    canonical = (json.dumps(expected, separators=(",", ":")) + "\n").encode()
    if (len(raw) > limit or response.getheader("Content-Length") != str(len(raw))
            or response.getheader("X-Checksum-SHA256") != checksum or raw != canonical):
        raise ValueError("artifact differs from the single-machine reference or its download headers")
    destination.write_bytes(raw)
    return checksum


def snapshot(api, job, final=False):
    base = "/v1/jobs/" + job
    data = {"at": now(), "job": api.request("GET", base), "eta": api.request("GET", base + "/eta"),
            "activity": api.request("GET", "/v1/console/activity?job=" + job),
            "workers": api.request("GET", "/v1/workers")}
    if final:
        for suffix in ("tasks", "eta/history", "recovery"):
            data[suffix] = api.request("GET", base + "/" + suffix)
    return data


def try_shard(args, api, shard, source, evidence, trial, save):
    started = time.monotonic()
    expected, sha = reference(source)
    if sha != shard["sha256"] or expected["bytes"] != shard["bytes"]:
        raise ValueError("input differs from the dataset manifest")
    item = {"source": source.name, "reference": expected, "input_sha256": sha}
    evidence["shards"].append(item)
    save()
    started_upload = time.monotonic()
    ds = upload(api, source)
    item["dataset_id"] = str(UUID(ds["id"]))
    item["upload_seconds"] = time.monotonic() - started_upload
    save()
    if len(ds["files"]) != 1 or ds["files"][0]["sha256"] != sha:
        raise ValueError("controller reported different input bytes")
    path = "/v1/datasets/" + item["dataset_id"]
    body = json.dumps({"operation": {"kind": "text.stats"}, "max_records": args.records,
                       "checkpoint_records": args.checkpoint, "policy": {
                           "priority": args.priority, "min_ram_mib": args.min_ram_mib,
                           "max_attempts": 4, "retry_seconds": 1}}).encode()
    start_job = time.monotonic()
    job = api.request("POST", path + "/jobs", body,
                      {"Content-Type": "application/json", "Idempotency-Key": str(trial) + "-" + source.stem},
                      expected=(201,))
    item["job_id"] = job_id = str(UUID(job["job_id"]))
    item["partitions"] = job["partitions"]
    print(f"{source.name} job {job_id} with {job['partitions']} partitions", flush=True)
    save()
    deadline = start_job + args.timeout
    finished = None
    with (args.output / (source.stem + ".jsonl")).open("x", encoding="utf-8") as stream:
        while time.monotonic() < deadline:
            try:
                current = snapshot(api, job_id)
            except (OSError, APIError) as exc:
                if isinstance(exc, APIError) and exc.status not in (500, 503):
                    raise
                current = {"at": now(), "controller_unavailable": True}
            stream.write(json.dumps(current, separators=(",", ":")) + "\n")
            stream.flush()
            state = current.get("job", {}).get("state")
            if state in TERMINAL:
                finished = time.monotonic()
                break
            time.sleep(args.poll)
    if finished is None:
        raise ValueError(f"timeout waiting for job {job_id}. Saved its evidence")
    end = snapshot(api, job_id, final=True)
    write_json(args.output / (source.stem + "-final.json"), end)
    item["state"] = state
    save()
    if state != "succeeded" or current["job"]["completed"] != job["partitions"]:
        raise ValueError(f"job {job_id} ended in {state} or has missing partitions")
    start_download = time.monotonic()
    item["artifact_sha256"] = api.request("GET", "/v1/jobs/" + job_id + "/artifact",
                                        handler=lambda r: check_artifact(r, expected, args.output / (source.stem + ".json")))
    item["submission_to_success_seconds"] = finished - start_job
    item["verified_download_seconds"] = time.monotonic() - start_download
    item["shard_total_seconds"] = time.monotonic() - started
    item["successful_workers"] = sorted({a["worker_id"] for a in end["activity"]["attempts"]
                                         if a["outcome"] == "success"})
    save()
    if args.delete_verified:
        api.request("DELETE", path, expected=(204,))
        item["dataset_deleted"] = True
        save()


def benchmark(args):
    if (not 1 <= args.records <= 10000 or not 0 <= args.checkpoint <= 10000
            or not 0 <= args.priority <= 100 or args.min_ram_mib not in (64, 128, 256, 512, 1024, 2048, 4096)
            or args.poll < 1 or args.timeout < 1):
        raise ValueError("invalid benchmark bounds")
    data = read_json(args.dataset / "dataset.json")
    if data["format"] != 1 or not data["shards"]:
        raise ValueError("unsupported or empty fixture manifest")
    shards = data["shards"]
    if any(not PART.fullmatch(s["name"]) for s in shards) or len({s["name"] for s in shards}) != len(shards):
        raise ValueError("invalid or duplicated fixture shard name")
    if sum(s["bytes"] for s in shards) != data["bytes"]:
        raise ValueError("fixture size and manifest differ")
    api = API(args.http, args.token_file)
    trial = uuid4()
    evidence = {"format": 1, "trial": str(trial), "label": args.label, "topology": args.topology,
                "scenario": args.scenario, "started_at": now(), "cluster": api.request("GET", "/v1/cluster"),
                "workers_at_start": api.request("GET", "/v1/workers"), "input": data,
                "settings": {"max_records": args.records, "checkpoint_records": args.checkpoint,
                             "priority": args.priority, "min_ram_mib": args.min_ram_mib, "poll_seconds": args.poll},
                "status": "in_progress", "shards": []}
    args.output.mkdir(mode=0o700, parents=True)
    report = args.output / "report.json"

    def save():
        write_json(report, evidence)

    save()
    started = time.monotonic()
    try:
        for shard in shards:
            try_shard(args, api, shard, args.dataset / shard["name"], evidence, trial, save)
        evidence["reference"] = {key: sum(s["reference"][key] for s in evidence["shards"]) for key in FIELDS}
        evidence["status"] = "verified"
        print(f"Verified {len(shards)} shards. Evidence saved in {report}")
    except BaseException:
        evidence["status"] = "incomplete"
        raise
    finally:
        evidence["ended_at"] = now()
        evidence["wall_seconds"] = time.monotonic() - started
        save()


def cleanup(args):
    report = read_json(args.report)
    api = API(args.http, args.token_file)
    if api.request("GET", "/v1/cluster")["id"] != report["cluster"]["id"]:
        raise ValueError("report belongs to a different cluster")
    for item in report["shards"]:
        if item.get("dataset_id") and not item.get("dataset_deleted"):
            path = "/v1/datasets/" + str(UUID(item["dataset_id"]))
            try:
                api.request("DELETE", path, expected=(204,))
            except APIError as exc:
                if exc.status != 404:
                    raise
            item["dataset_deleted"] = True
            write_json(args.report, report)


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    api_options(parser)
    sub = parser.add_subparsers(dest="command", required=True)
    trial = sub.add_parser("run")
    trial.add_argument("dataset", type=Path)
    trial.add_argument("output", type=Path)
    trial.add_argument("--scenario", type=int, choices=range(1, 11), required=True)
    trial.add_argument("--topology", choices=["same-host", "physical"], required=True)
    trial.add_argument("--label", required=True)
    trial.add_argument("--records", type=int, default=1000)
    trial.add_argument("--checkpoint", type=int, default=0)
    trial.add_argument("--priority", type=int, default=20)
    trial.add_argument("--min-ram-mib", type=int, default=64)
    trial.add_argument("--poll", type=float, default=2)
    trial.add_argument("--timeout", type=int, default=900, help="job timeout per shard in seconds")
    trial.add_argument("--delete-verified", action="store_true")
    sub.add_parser("cleanup").add_argument("report", type=Path)
    args = parser.parse_args()
    benchmark(args) if args.command == "run" else cleanup(args)


if __name__ == "__main__":
    main(cli)
