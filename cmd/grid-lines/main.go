// Command grid-lines is the sole executable in the trusted Linux image.
// Its arguments, inputs, output path and diagnostic messages are fixed.
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

func main() {
	timeout, err := time.ParseDuration(os.Getenv("GRID_TIMEOUT"))
	if err != nil || timeout <= 0 || timeout > time.Hour {
		os.Exit(10)
	}
	if timeout < time.Millisecond {
		os.Exit(11)
	}
	// Bound execution even if the worker process disappears.
	timer := time.AfterFunc(timeout, func() { os.Exit(11) })
	defer timer.Stop()
	if !isolated() {
		fmt.Fprintln(os.Stderr, "isolation_failed")
		os.Exit(12)
	}
	fmt.Fprintln(os.Stderr, "isolation_verified")
	if err := process(); err != nil {
		fmt.Fprintln(os.Stderr, "processing_failed")
		os.Exit(13)
	}
	fmt.Fprintln(os.Stderr, "completed")
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func isolated() bool {
	// Refuse processing if the daemon silently ignored required limits.
	if os.Getuid() != 65532 || os.Getgid() != 65532 {
		return false
	}
	const root = "/sys/fs/cgroup/"
	mem, err := strconv.ParseInt(os.Getenv("GRID_MEMORY_BYTES"), 10, 64)
	if err != nil || mem < 64<<20 || mem > 4096<<20 {
		return false
	}
	if read(root+"memory.max") != strconv.FormatInt(mem, 10) || read(root+"memory.swap.max") != "0" ||
		read(root+"cpu.max") != "100000 100000" || read(root+"pids.max") != "32" {
		return false
	}
	status := read("/proc/self/status")
	for _, required := range []string{"CapEff:\t0000000000000000", "NoNewPrivs:\t1", "Seccomp:\t2"} {
		if !strings.Contains(status, required) {
			return false
		}
	}
	if _, err := os.Stat("/var/run/docker.sock"); !os.IsNotExist(err) {
		return false
	}
	interfaces, err := os.ReadDir("/sys/class/net")
	if err != nil || len(interfaces) != 1 || interfaces[0].Name() != "lo" {
		return false
	}
	// Verify the mount flags themselves. A file mode alone could mask a
	// writable bind mount when running as an unprivileged user.
	var rootRO, inputRO, privateOutput, operationRO bool
	for _, line := range strings.Split(read("/proc/self/mountinfo"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		options := "," + fields[5] + ","
		switch fields[4] {
		case "/":
			rootRO = strings.Contains(options, ",ro,")
		case "/input/data":
			inputRO = strings.Contains(options, ",ro,")
		case "/input/operation.json":
			operationRO = strings.Contains(options, ",ro,")
		case "/output":
			privateOutput = strings.Contains(line, " - tmpfs ") && strings.Contains(options, ",noexec,") &&
				strings.Contains(options, ",nosuid,") && strings.Contains(options, ",nodev,")
		}
	}
	_, err = os.Stat("/input/operation.json")
	return rootRO && inputRO && privateOutput && (operationRO || os.IsNotExist(err))
}

func process() error {
	f, err := os.Open("/input/data")
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := os.ReadFile("/input/operation.json")
	if err == nil {
		config, err := predefined.Decode(raw)
		if err != nil {
			return err
		}
		output, err := predefined.Run(context.Background(), config, f)
		if err != nil {
			return err
		}
		if err = os.WriteFile("/output/result.json", output, 0600); err != nil {
			return err
		}
		_, err = os.Stdout.Write(output)
		return err
	}
	if !os.IsNotExist(err) {
		return err
	}
	result, err := dataset.CountLines(context.Background(), f)
	if err != nil {
		return err
	}
	output := []byte(strconv.FormatInt(result.Value, 10) + "\n")
	if err = os.WriteFile("/output/lines", output, 0600); err != nil {
		return err
	}
	_, err = os.Stdout.Write(output)
	return err
}
