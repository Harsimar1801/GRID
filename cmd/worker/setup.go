package main

import (
	"context"
	"crypto/tls"
	"errors"
	"grid.local/grid/internal/hardware"
	"grid.local/grid/internal/pairing"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/tailnet"
	"log/slog"
	"net"
	"time"
)

func setup(ctx context.Context, r desktopRequest) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if !r.Consent {
		return errors.New("Confirm setup before continuing.")
	}
	switch r.Action {
	case "setup-check":
		check, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		wsl, login := platformChecks(check)
		gpu := hardware.New(".").Sample(check).Gpus
		slog.Info("setup checks", "wsl", wsl, "login", login, "docker", sandbox.DesktopEngine(check), "gpus", gpu)
	case "setup-discover":
		rpc := pairing.Discover(ctx)
		if rpc == "" {
			return errors.New("No invitation heard. Enter the private address from your administrator.")
		}
		slog.Info("setup discovered", "address", rpc)
	case "setup-tailnet":
		host, err := tailnet.LocalIPv4(ctx)
		if err != nil {
			return err
		}
		slog.Info("setup tailnet", "address", host)
	case "setup-test":
		rpc := r.Settings.Address
		if !pairing.Valid(rpc) {
			return errors.New("Enter the private IPv4 address and port.")
		}
		d, err := tailnet.Dialer(ctx, rpc, 4*time.Second)
		if err != nil {
			return err
		}
		host, _, _ := net.SplitHostPort(rpc)
		if r.Pin == "" {
			c, e := d.DialContext(ctx, "tcp4", rpc)
			if e != nil {
				return errors.New("Cannot reach the controller. Check the private network, device access, port and firewall.")
			}
			c.Close()
			if tailnet.IPv4(host) {
				probe, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(host, pairing.Port))
				if err != nil {
					slog.Info("setup invitation unavailable")
					return nil
				}
				probe.Close()
				slog.Info("setup invitation reachable")
				return nil
			}
			slog.Info("setup reachable")
			return nil
		}
		_, pin, err := desktopConfig(desktopRequest{Action: "enroll", Settings: r.Settings})
		if err != nil {
			return err
		}
		if pin != r.Pin {
			return errors.New("Certificate changed. Enroll again.")
		}
		pair, e := pki.Pair("bundle", "worker")
		roots, re := pki.Roots("bundle")
		if e != nil || re != nil {
			return errors.New("Check the installed bundle.")
		}
		td := tls.Dialer{NetDialer: &d, Config: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13, NextProtos: []string{"h2"}}}
		c, e := td.DialContext(ctx, "tcp4", rpc)
		if e != nil {
			return errors.New("TLS failed. Check the address, certificate, firewall and system time.")
		}
		c.Close()
		slog.Info("setup verified")
	case "setup-prepare":
		id, e := sandbox.PrepareDataset(ctx)
		if e != nil {
			return e
		}
		slog.Info("setup prepared", "image", id)
	case "setup-login", "setup-unlogin", "setup-docker", "setup-wsl":
		return platformChange(r.Action)
	default:
		return errors.New("Unknown setup request.")
	}
	return nil
}
