//go:build linux

package hardware

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
	pb "grid.local/grid/gen/grid/v1"
)

func read(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

func number(value string) (uint64, bool) {
	n, err := strconv.ParseUint(value, 10, 64)
	return n, err == nil
}

func discover(_ context.Context, p *pb.HardwareProfile) {
	cores := map[[2]string]bool{}
	var logical uint32
	var complete uint32
	for _, record := range strings.Split(read("/proc/cpuinfo"), "\n\n") {
		fields := map[string]string{}
		for _, line := range strings.Split(record, "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok {
				fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if _, ok := fields["processor"]; ok {
			logical++
			if pkg, core := fields["physical id"], fields["core id"]; pkg != "" && core != "" {
				cores[[2]string{pkg, core}] = true
				complete++
			}
		}
		for _, key := range []string{"model name", "Hardware", "Processor"} {
			if model := fields[key]; model != "" && p.CpuModel == nil {
				p.CpuModel = &model
			}
		}
	}
	if logical == 0 {
		logical = uint32(runtime.NumCPU())
	}
	p.LogicalCores = &logical
	if complete == logical && len(cores) > 0 {
		physical := uint32(len(cores))
		p.PhysicalCores = &physical
	}
	entries, err := os.ReadDir("/sys/bus/pci/devices")
	if err == nil {
		p.Gpus = &pb.GpuInventory{}
		for _, entry := range entries {
			dir := filepath.Join("/sys/bus/pci/devices", entry.Name())
			if !strings.HasPrefix(read(filepath.Join(dir, "class")), "0x03") {
				continue
			}
			gpu := &pb.Gpu{}
			if vendor := read(filepath.Join(dir, "vendor")); vendor != "" {
				gpu.VendorId = &vendor
			}
			if device := read(filepath.Join(dir, "device")); device != "" {
				gpu.DeviceId = &device
			}
			p.Gpus.Devices = append(p.Gpus.Devices, gpu)
			if len(p.Gpus.Devices) == 32 {
				break
			}
		}
	}
}

func measure(path string, p *pb.HardwareProfile) (ticks, bool) {
	for _, line := range strings.Split(read("/proc/meminfo"), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		n, ok := number(fields[1])
		if !ok {
			continue
		}
		value := n * 1024
		switch fields[0] {
		case "MemTotal:":
			p.RamTotalBytes = &value
		case "MemAvailable:":
			p.RamAvailableBytes = &value
		}
	}
	var fs unix.Statfs_t
	if unix.Statfs(path, &fs) == nil && fs.Bsize > 0 {
		value := uint64(fs.Bavail) * uint64(fs.Bsize)
		p.StorageAvailableBytes = &value
	}
	battery(p)
	fields := strings.Fields(strings.SplitN(read("/proc/stat"), "\n", 2)[0])
	if len(fields) < 5 || fields[0] != "cpu" {
		return ticks{}, false
	}
	var result ticks
	for i, field := range fields[1:min(len(fields), 9)] {
		value, ok := number(field)
		if !ok {
			return ticks{}, false
		}
		result.total += value
		// Guest fields are excluded because user and nice already include them.
		if i != 3 && i != 4 {
			result.busy += value
		}
	}
	return result, true
}

func battery(p *pb.HardwareProfile) {
	entries, _ := os.ReadDir("/sys/class/power_supply")
	for _, entry := range entries {
		dir := filepath.Join("/sys/class/power_supply", entry.Name())
		if read(filepath.Join(dir, "type")) != "Battery" || read(filepath.Join(dir, "present")) == "0" {
			continue
		}
		if n, ok := number(read(filepath.Join(dir, "capacity"))); ok && n <= 100 {
			level := uint32(n)
			p.BatteryPercent = &level
		}
		switch read(filepath.Join(dir, "status")) {
		case "Charging":
			value := true
			p.Charging = &value
		case "Discharging", "Full", "Not charging":
			value := false
			p.Charging = &value
		}
		return
	}
}
