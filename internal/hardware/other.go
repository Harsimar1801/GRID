//go:build !linux && !windows

package hardware

import (
	"context"
	"runtime"

	pb "grid.local/grid/gen/grid/v1"
)

func discover(_ context.Context, p *pb.HardwareProfile) {
	count := uint32(runtime.NumCPU())
	p.LogicalCores = &count
}

func measure(_ string, _ *pb.HardwareProfile) (ticks, bool) { return ticks{}, false }
