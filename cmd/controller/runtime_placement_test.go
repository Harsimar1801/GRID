package main

import (
	"context"
	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
	"runtime"
)

// Stable capacity for single-host container integration. The runtime image
// architecture and approved bundle receipts still come from the real cache.
type runtimeTestHost struct{}

func (runtimeTestHost) Sample(context.Context) *pb.HardwareProfile {
	return &pb.HardwareProfile{OperatingSystem: runtime.GOOS, CpuArchitecture: runtime.GOARCH, StorageAvailableBytes: proto.Uint64(1 << 30), RamAvailableBytes: proto.Uint64(1 << 30), LogicalCores: proto.Uint32(4)}
}
