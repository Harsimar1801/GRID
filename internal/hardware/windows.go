//go:build windows

package hardware

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	pb "grid.local/grid/gen/grid/v1"
)

var (
	kernel       = windows.NewLazySystemDLL("kernel32.dll")
	systemTimes  = kernel.NewProc("GetSystemTimes")
	memoryStatus = kernel.NewProc("GlobalMemoryStatusEx")
	diskSpace    = kernel.NewProc("GetDiskFreeSpaceExW")
	powerStatus  = kernel.NewProc("GetSystemPowerStatus")
	pciID        = regexp.MustCompile(`(?i)VEN_([0-9a-f]{4})&DEV_([0-9a-f]{4})`)
)

func discover(ctx context.Context, p *pb.HardwareProfile) {
	logical := uint32(runtime.NumCPU())
	p.LogicalCores = &logical
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// CIM is used once for inventory. Periodic measurements use Win32 calls.
	const query = `
 $cpus = $null
 $gpus = $null
 try { $cpus = @(Get-CimInstance Win32_Processor -ErrorAction Stop | Select-Object Name,NumberOfCores,NumberOfLogicalProcessors) } catch {}
 try { $gpus = @(Get-CimInstance Win32_VideoController -ErrorAction Stop | Select-Object -First 32 Name,PNPDeviceID) } catch {}
 @{cpus=$cpus;gpus=$gpus} | ConvertTo-Json -Depth 3 -Compress
 `
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding = [System.Text.Encoding]::UTF8;"+query)
	cmd.Env = inventoryEnvironment()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	data, err := cmd.Output()
	if err != nil {
		return
	}
	var info struct {
		CPUs []struct {
			Name                                     string
			NumberOfCores, NumberOfLogicalProcessors uint32
		}
		GPUs *[]struct{ Name, PNPDeviceID string }
	}
	if json.Unmarshal(data, &info) != nil {
		return
	}
	var physical, reported uint32
	allPhysical, allLogical := len(info.CPUs) > 0, len(info.CPUs) > 0
	for _, cpu := range info.CPUs {
		if name := strings.TrimSpace(cpu.Name); name != "" && p.CpuModel == nil {
			p.CpuModel = &name
		}
		physical += cpu.NumberOfCores
		reported += cpu.NumberOfLogicalProcessors
		allPhysical = allPhysical && cpu.NumberOfCores > 0
		allLogical = allLogical && cpu.NumberOfLogicalProcessors > 0
	}
	if allPhysical {
		p.PhysicalCores = &physical
	}
	if allLogical {
		p.LogicalCores = &reported
	}
	if info.GPUs == nil {
		return
	}
	p.Gpus = &pb.GpuInventory{}
	for _, device := range *info.GPUs {
		gpu := &pb.Gpu{}
		if model := strings.TrimSpace(device.Name); model != "" {
			gpu.Model = &model
		}
		if ids := pciID.FindStringSubmatch(device.PNPDeviceID); len(ids) == 3 {
			vendor, id := "0x"+strings.ToLower(ids[1]), "0x"+strings.ToLower(ids[2])
			gpu.VendorId, gpu.DeviceId = &vendor, &id
		}
		p.Gpus.Devices = append(p.Gpus.Devices, gpu)
	}
}

func inventoryEnvironment() []string {
	env := []string{}
	for _, key := range []string{"SystemRoot", "WINDIR", "ProgramFiles", "ProgramData", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP"} {
		if v, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+v)
		}
	}
	return env
}

func measure(path string, p *pb.HardwareProfile) (ticks, bool) {
	var memory struct {
		length, load                                                                         uint32
		total, available, pageTotal, pageAvailable, virtualTotal, virtualAvailable, extended uint64
	}
	memory.length = uint32(unsafe.Sizeof(memory))
	if ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&memory))); ok != 0 {
		p.RamTotalBytes, p.RamAvailableBytes = &memory.total, &memory.available
	}
	if name, err := windows.UTF16PtrFromString(path); err == nil {
		var free uint64
		if ok, _, _ := diskSpace.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&free)), 0, 0); ok != 0 {
			p.StorageAvailableBytes = &free
		}
	}
	var power struct {
		ac, flags, percent, saver byte
		lifetime, fullLifetime    uint32
	}
	if ok, _, _ := powerStatus.Call(uintptr(unsafe.Pointer(&power))); ok != 0 {
		// Bit 7 means no system battery and 255 means unknown status.
		if power.flags != 255 && power.flags&128 == 0 {
			charging := power.flags&8 != 0
			p.Charging = &charging
		}
		if power.percent <= 100 && (power.flags == 255 || power.flags&128 == 0) {
			percentage := uint32(power.percent)
			p.BatteryPercent = &percentage
		}
	}
	var idle, kernel, user uint64
	ok, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 || kernel < idle {
		return ticks{}, false
	}
	return ticks{busy: kernel - idle + user, total: kernel + user}, true
}
