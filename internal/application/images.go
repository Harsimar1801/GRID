package application

import (
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/videojob"
)

func ImagePartitions(config predefined.Config, files int, size, requested int64, workers []videojob.Worker) (records, target int64) {
	if !predefined.CanBatchImages(config) || files < 2 {
		return 1, 128 << 10
	}
	count := max(1, len(workers))
	// Leave at least two queued partitions per ready worker when possible.
	records = min(4, max(1, int64(files/(count*2))))
	if requested > 0 {
		records = min(records, requested)
	}
	target = 4 << 20
	for _, w := range workers {
		if w.Memory < 128 {
			records = min(records, 2)
		}
		// Bound per-attempt bytes by roughly one second of transfer at the
		// measured rate, accounting for controller round trips.
		effective := w.Network * max(0.1, 1-w.RTT*3)
		target = min(target, int64(max(128<<10, effective)))
	}
	return records, max(128<<10, min(target, max(128<<10, size)))
}
