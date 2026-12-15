"""Generate fixed-width ASCII shards for deterministic GRID trials."""
import argparse
import hashlib
from pathlib import Path
import shutil
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import main, write_json

WIDTH = 128
SIZES = {"10MB": 10_000_000, "100MB": 100_000_000, "500MB": 500_000_000, "1GB": 1_000_000_000}


def corpus(destination, requested, shard_bytes):
    if requested < WIDTH or not WIDTH <= shard_bytes <= 16 * 1024**2:
        raise ValueError("require at least 128 bytes and shards between 128 bytes and 16 MiB")
    remaining = requested // WIDTH
    per_shard = shard_bytes // WIDTH
    if shutil.disk_usage(destination.parent).free < remaining * WIDTH + 16 * 1024**2:
        raise ValueError("insufficient disk space for dataset and manifest")
    destination.mkdir()
    manifest = {"format": 1, "requested_bytes": requested, "shards": []}
    whole = hashlib.sha256()
    while remaining:
        ordinal = len(manifest["shards"])
        name = f"part-{ordinal:08d}.txt"
        count = min(remaining, per_shard)
        row = f"grid shard {ordinal:016x} ".encode("ascii")
        row += b"x" * (WIDTH - len(row) - 1) + b"\n"
        block = row * 4096
        hasher = hashlib.sha256()
        with (destination / name).open("xb") as stream:
            for offset in range(0, count, 4096):
                data = block if count - offset >= 4096 else row * (count - offset)
                stream.write(data)
                hasher.update(data)
                whole.update(data)
        manifest["shards"].append({"name": name, "bytes": WIDTH * count, "sha256": hasher.hexdigest()})
        remaining -= count
    manifest["bytes"] = requested // WIDTH * WIDTH
    manifest["sha256"] = whole.hexdigest()
    write_json(destination / "dataset.json", manifest)
    print(f"{manifest['bytes']} bytes across {len(manifest['shards'])} shards, SHA-256 {whole.hexdigest()}")


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("destination", type=Path)
    size = parser.add_mutually_exclusive_group(required=True)
    size.add_argument("--size", choices=SIZES)
    size.add_argument("--bytes", type=int)
    parser.add_argument("--shard-bytes", type=int, default=8 * 1024**2)
    args = parser.parse_args()
    corpus(args.destination, args.bytes if args.bytes is not None else SIZES[args.size], args.shard_bytes)


if __name__ == "__main__":
    main(cli)
