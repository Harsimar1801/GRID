package hardware

import (
	"context"
	"testing"

	pb "grid.local/grid/gen/grid/v1"
)

func TestSamplePresenceAndCounterDeltas(t *testing.T) {
	counts := []ticks{{10, 100}, {10, 200}, {60, 300}, {3, 9}}
	index, inventory, bench := 0, 0, 0
	s := Sampler{
		static:    func(_ context.Context, p *pb.HardwareProfile) { inventory++; p.Gpus = &pb.GpuInventory{} },
		benchmark: func(context.Context) *uint64 { bench++; score := uint64(42); return &score },
		dynamic: func(p *pb.HardwareProfile) (ticks, bool) {
			percent := uint32(0)
			charging := false
			p.BatteryPercent, p.Charging = &percent, &charging
			value := counts[index]
			index++
			return value, true
		},
	}
	for i, want := range []float64{-1, 0, 50, -1} {
		p := s.Sample(t.Context())
		if want < 0 {
			if p.CpuUtilizationPercent != nil {
				t.Fatalf("sample %d has an invalid delta", i)
			}
		} else if p.CpuUtilizationPercent == nil || p.GetCpuUtilizationPercent() != want {
			t.Fatalf("sample %d: %v", i, p)
		}
		if p.BatteryPercent == nil || p.GetBatteryPercent() != 0 || p.Charging == nil || p.GetCharging() ||
			p.RamAvailableBytes != nil || p.Gpus == nil || p.GetSha256V1BytesPerSecond() != 42 {
			t.Fatal(p)
		}
	}
	if inventory != 1 || bench != 1 {
		t.Fatal(inventory, bench)
	}
}

func TestNativeSmoke(t *testing.T) {
	p := New(t.TempDir()).Sample(t.Context())
	if p.OperatingSystem == "" || p.CpuArchitecture == "" || p.GetLogicalCores() == 0 || p.GetSha256V1BytesPerSecond() == 0 {
		t.Fatal(p)
	}
	t.Logf("inventory cpu_model=%t physical_cores=%t ram=%t storage=%t battery=%t gpu_inventory=%t",
		p.CpuModel != nil, p.PhysicalCores != nil, p.RamTotalBytes != nil, p.StorageAvailableBytes != nil, p.BatteryPercent != nil, p.Gpus != nil)
}
