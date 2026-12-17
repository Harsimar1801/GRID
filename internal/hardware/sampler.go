// Package hardware samples host resources with no polling goroutines.
package hardware

import (
	"context"
	"crypto/sha256"
	"runtime"
	"time"

	pb "grid.local/grid/gen/grid/v1"
)

type ticks struct{ busy, total uint64 }

// Reader permits workers to use a mocked sampler in tests.
type Reader interface {
	Sample(context.Context) *pb.HardwareProfile
}

type Sampler struct {
	HideGPU      bool
	static       func(context.Context, *pb.HardwareProfile)
	dynamic      func(*pb.HardwareProfile) (ticks, bool)
	benchmark    func(context.Context) *uint64
	profile      *pb.HardwareProfile
	previous     ticks
	havePrevious bool
}

func New(storagePath string) *Sampler {
	return &Sampler{
		static:    discover,
		dynamic:   func(p *pb.HardwareProfile) (ticks, bool) { return measure(storagePath, p) },
		benchmark: benchmarkCPU,
	}
}

// Sample is called serially. Static metadata and the benchmark are cached
// across reconnects. CPU use is a delta between consecutive counter readings.
func (s *Sampler) Sample(ctx context.Context) *pb.HardwareProfile {
	if s.profile == nil {
		p := &pb.HardwareProfile{OperatingSystem: runtime.GOOS, CpuArchitecture: runtime.GOARCH}
		s.static(ctx, p)
		if s.HideGPU {
			p.Gpus = nil
		}
		if ctx.Err() == nil {
			p.Sha256V1BytesPerSecond = s.benchmark(ctx)
		}
		if ctx.Err() != nil {
			return p
		}
		s.profile = p
	}
	// Static fields are read-only after discovery.
	p := &pb.HardwareProfile{OperatingSystem: s.profile.OperatingSystem, CpuArchitecture: s.profile.CpuArchitecture,
		CpuModel: s.profile.CpuModel, PhysicalCores: s.profile.PhysicalCores, LogicalCores: s.profile.LogicalCores,
		Gpus: s.profile.Gpus, Sha256V1BytesPerSecond: s.profile.Sha256V1BytesPerSecond}
	current, ok := s.dynamic(p)
	if ok && s.havePrevious && current.total > s.previous.total && current.busy >= s.previous.busy {
		busy, total := current.busy-s.previous.busy, current.total-s.previous.total
		if busy <= total {
			value := 100 * float64(busy) / float64(total)
			p.CpuUtilizationPercent = &value
		}
	}
	s.previous, s.havePrevious = current, ok
	return p
}

func benchmarkCPU(ctx context.Context) *uint64 {
	var block [16 * 1024]byte
	start := time.Now()
	var size uint64
	// A fixed buffer, one goroutine, small batches, and a short time budget.
	for time.Since(start) < 25*time.Millisecond {
		if ctx.Err() != nil {
			return nil
		}
		for range 8 {
			digest := sha256.Sum256(block[:])
			block[0] = digest[0]
			size += uint64(len(block))
		}
	}
	if size == 0 || ctx.Err() != nil {
		return nil
	}
	speed := uint64(float64(size) / time.Since(start).Seconds())
	return &speed
}
