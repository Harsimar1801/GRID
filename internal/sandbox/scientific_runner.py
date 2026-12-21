"""Fixed GRID scientific runner. Only the validated numerical request uses stdin."""
import json
import math
import os
import sys
import warnings

import numpy as np
import scipy


def pi_hits(seed, samples, request):
    # Counter-based SplitMix64. Use the high 31 bits for each coordinate
    # so the squared distance test is exact and fits in a uint64.
    hits = request.get("hits", 0)
    interval = request.get("interval")
    for start in range(request.get("completed", 0), samples, 65536):
        grid_usage()
        end = min(samples, start + 65536)
        offset = request.get("offset", 0)
        z = np.arange(2 * (offset + start) + 1, 2 * (offset + end) + 1, dtype=np.uint64)
        z *= np.uint64(0x9E3779B97F4A7C15)
        z += np.uint64(seed)
        z = (z ^ (z >> 30)) * np.uint64(0xBF58476D1CE4E5B9)
        z = (z ^ (z >> 27)) * np.uint64(0x94D049BB133111EB)
        coords = (z ^ (z >> 31)) >> 33
        squares = coords * coords
        hits += int(np.count_nonzero(squares[::2] + squares[1::2] <= (1 << 62)))
        if interval and end < samples and end % interval == 0:
            print("GRID prefix", end, hits, file=sys.stderr, flush=True)
    return [4 * hits / samples, hits]


def calculate(kind, p, request):
    if kind == "multiply" and request.get("device") == "cuda":
        import cupy as cp
        if cp.cuda.runtime.getDeviceCount() != 1:
            raise ValueError()
        cp.get_default_memory_pool().set_limit(size=64 * 1024**2)
        left = cp.asarray(p["left"], dtype=cp.float64)
        right = cp.asarray(p["right"], dtype=cp.float64)
        return cp.asnumpy(left @ right).ravel().tolist()
    if kind == "multiply":
        left = np.asarray(p["left"], dtype=np.float64)
        right = np.asarray(p["right"], dtype=np.float64)
        return (left @ right).ravel().tolist()
    if kind == "integrate":
        from scipy.integrate import quad
        f = {"sin": math.sin, "square": lambda x: x * x,
             "gaussian": lambda x: math.exp(-x * x)}[p["function"]]
        lo, hi = p["bounds"]
        points = [0] if lo < 0 < hi else None
        value, error = quad(f, lo, hi, points=points, epsabs=1e-11, epsrel=1e-11)
        if not math.isfinite(error) or error > 1e-9 * max(1, abs(value)):
            raise ValueError()
        return [value]
    if kind == "statistics":
        x = np.asarray(p["values"], dtype=np.float64)
        return [float(f(x)) for f in (np.mean, np.var, np.median, np.min, np.max)]
    if kind == "solve":
        a = np.asarray(p["matrix"], dtype=np.float64)
        if not np.linalg.cond(a) <= 1e10:
            raise ValueError()
        return np.linalg.solve(a, np.asarray(p["rhs"], dtype=np.float64)).tolist()
    if kind == "monte_carlo":
        return pi_hits(p["seed"], p["samples"], request)
    if kind == "optimize":
        from scipy.optimize import brentq
        a, b, c = map(float, p["coefficients"])
        lo, hi = p["bounds"]

        def derivative(x):
            return 2 * a * x + b

        if derivative(lo) >= 0:
            x = lo
        elif derivative(hi) <= 0:
            x = hi
        else:
            x = brentq(derivative, lo, hi, xtol=1e-13)
        return [x, (a * x + b) * x + c]
    raise ValueError()


def main():
    warnings.simplefilter("error")
    np.seterr(over="raise", divide="raise", invalid="raise")
    request = json.load(sys.stdin)
    if request["version"] != np.__version__ + "+scipy" + scipy.__version__:
        raise ValueError()
    (kind, params), = request["operation"].items()
    values = calculate(kind, params, request)
    if request.get("device") != "cuda" and len(os.listdir("/proc/self/task")) != 1:
        raise ValueError()
    result = {"adapter": "grid.scientific.v1", "operation": kind,
              "approval_sha256": request["approval"], "values": values}
    print(json.dumps(result, allow_nan=False, separators=(",", ":")))


try:
    main()
except Exception:
    # Do not expose numeric inputs or tracebacks through worker logs.
    sys.exit(2)
