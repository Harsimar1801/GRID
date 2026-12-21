package application

import (
	"testing"

	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/videojob"
)

func TestAdaptiveImagePartitions(t *testing.T) {
	small := predefined.Config{Kind: "image.resize", Image: &predefined.ImageOptions{Width: 128, Height: 128}}
	large := predefined.Config{Kind: "image.resize", Image: &predefined.ImageOptions{Width: 256, Height: 256}}
	local := videojob.Worker{CPU: 1, Memory: 512, Network: 16 << 20}
	wan := videojob.Worker{CPU: 1, Memory: 64, Network: 256 << 10, RTT: 0.25}
	if n, b := ImagePartitions(small, 32, 16<<20, 0, []videojob.Worker{local, local}); n != 4 || b != 4<<20 {
		t.Fatal(n, b)
	}
	if n, b := ImagePartitions(small, 32, 16<<20, 0, []videojob.Worker{local, wan}); n != 2 || b != 128<<10 {
		t.Fatal(n, b)
	}
	if n, _ := ImagePartitions(small, 8, 1<<20, 0, []videojob.Worker{local, local}); n != 2 {
		t.Fatal(n)
	}
	if n, _ := ImagePartitions(large, 8, 1<<20, 0, []videojob.Worker{local, local}); n != 1 {
		t.Fatal(n)
	}
}
