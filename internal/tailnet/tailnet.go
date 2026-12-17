// Package tailnet detects the optional local Tailscale client.
package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var overlay = netip.MustParsePrefix("100.64.0.0/10")

// IPv4 classifies literals. The address range alone is not proof of Tailscale.
func IPv4(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && overlay.Contains(ip)
}

func executable() (string, error) {
	if runtime.GOOS == "windows" {
		candidate := filepath.Join(os.Getenv("ProgramFiles"), "Tailscale", "tailscale.exe")
		if info, err := os.Stat(candidate); filepath.IsAbs(candidate) && err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	path, err := exec.LookPath("tailscale")
	if err != nil || !filepath.IsAbs(path) {
		return "", errors.New("Tailscale was not found. Install it separately or use LAN mode.")
	}
	return path, nil
}

// LocalIPv4 returns the single active Tailscale IPv4 assigned to this host.
// It reads local client status only, without changing settings or listing peers.
func LocalIPv4(ctx context.Context) (string, error) {
	path, err := executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "status", "--json")
	hideWindow(cmd)
	cmd.WaitDelay = time.Second
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		key = strings.ToUpper(key)
		if !strings.HasPrefix(key, "GRID_") && !strings.HasPrefix(key, "POSTGRES_") && key != "PGPASSWORD" {
			cmd.Env = append(cmd.Env, value)
		}
	}
	data, err := cmd.Output()
	if err != nil {
		return "", errors.New("Tailscale status unavailable. Start the client and check device authorization.")
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", errors.New("Cannot inspect local network addresses.")
	}
	return localIPv4(data, addrs)
}

func localIPv4(data []byte, addrs []net.Addr) (string, error) {
	var status struct {
		BackendState string
		TailscaleIPs []string
	}
	if json.Unmarshal(data, &status) != nil || status.BackendState != "Running" {
		return "", errors.New("Tailscale is disconnected. Sign in and obtain device approval first.")
	}
	var selected string
	for _, host := range status.TailscaleIPs {
		if !IPv4(host) {
			continue
		}
		for _, addr := range addrs {
			ip, _, _ := net.ParseCIDR(addr.String())
			if !ip.Equal(net.ParseIP(host)) {
				continue
			}
			if selected != "" && selected != host {
				return "", errors.New("Multiple local Tailscale IPv4 addresses found. Check the client.")
			}
			selected = host
		}
	}
	if selected == "" {
		return "", errors.New("Tailscale has no active local IPv4 interface. Userspace-only networking is unsupported.")
	}
	return selected, nil
}

func RequireLocal(ctx context.Context, host string) error {
	local, err := LocalIPv4(ctx)
	if err != nil {
		return err
	}
	if local != host {
		return errors.New("The profile address does not match the active Tailscale IPv4. Reconnect to the saved tailnet.")
	}
	return nil
}

// Dialer keeps overlay traffic on the detected local IPv4. Ordinary LAN and
// loopback callers never invoke the optional Tailscale CLI.
func Dialer(ctx context.Context, endpoint string, timeout time.Duration) (net.Dialer, error) {
	d := net.Dialer{Timeout: timeout}
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil || !IPv4(host) {
		return d, err
	}
	local, err := LocalIPv4(ctx)
	if err != nil {
		return d, err
	}
	d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(local)}
	return d, nil
}
