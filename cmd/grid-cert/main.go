// Command grid-cert provisions a local development CA and worker identities.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pairing"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/tailnet"
	"grid.local/grid/internal/worker"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 && args[0] == "tailscale-status" {
		host, err := tailnet.LocalIPv4(context.Background())
		if err != nil {
			return err
		}
		fmt.Println(host)
		return nil
	}
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot parse .env")
	}
	dir := os.Getenv("GRID_TLS_DIR")
	if dir == "" {
		dir = ".grid"
	}
	if len(args) == 1 && args[0] == "init" {
		if err := pki.Init(dir); err != nil {
			return errors.New("cannot initialize private certificate directory, check permissions and existing files")
		}
		fmt.Println("Local CA, controller certificate and operator token created")
		return nil
	}
	if len(args) == 2 && args[0] == "init-lan" {
		if !config.PrivateIPv4(args[1]) {
			return errors.New("init-lan requires a literal RFC 1918 IPv4 address")
		}
		if err := pki.InitLAN(dir, net.ParseIP(args[1])); err != nil {
			return errors.New("cannot initialize private LAN certificate directory, check permissions and existing files")
		}
		fmt.Println("Local CA, LAN controller certificate and operator token created")
		return nil
	}
	if len(args) == 2 && args[0] == "init-tailscale" {
		if err := tailnet.RequireLocal(context.Background(), args[1]); err != nil {
			return err
		}
		if err := pki.InitTailscale(dir, args[1]); err != nil {
			return errors.New("cannot initialize private Tailscale certificates, check permissions and existing files")
		}
		fmt.Println("Local CA, Tailscale controller certificate and operator token created")
		return nil
	}
	if !(len(args) == 2 && (args[0] == "issue" || args[0] == "revoke") ||
		(len(args) == 2 || len(args) == 3) && args[0] == "invite") {
		return errors.New("usage: grid-cert init | init-lan PRIVATE_IP | init-tailscale OVERLAY_IP | tailscale-status | issue NEW_BUNDLE_DIR | invite WORKER_ID [WORKER_OVERLAY_IP] | revoke WORKER_ID")
	}
	id := args[1]
	if args[0] == "issue" {
		id = os.Getenv("GRID_WORKER_ID")
		if id == "" {
			var err error
			id, err = worker.Identity(os.Getenv("GRID_WORKER_STATE_DIR"))
			if err != nil {
				return errors.New("worker profile unavailable")
			}
		}
	}
	if !scheduler.ValidID(id) {
		return errors.New("invalid worker ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := os.Getenv("GRID_DATABASE_URL")
	if dsn == "" {
		return errors.New("set GRID_DATABASE_URL")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return errors.New("database initialization failed")
	}
	store := postgres.Store{Pool: pool}
	if args[0] == "revoke" {
		if err := store.Revoke(ctx, id); err != nil {
			return errors.New("revocation failed, check worker ID and database")
		}
		fmt.Println("Revoked worker", id)
		return nil
	}
	if args[0] == "invite" {
		rpc := os.Getenv("GRID_RPC_ADDR")
		h, _, _ := net.SplitHostPort(rpc)
		peer := ""
		if len(args) == 3 {
			peer = args[2]
		}
		lan, overlay := os.Getenv("GRID_LAN_WORKERS"), os.Getenv("GRID_TAILSCALE_WORKERS")
		cfg := config.Config{RPC: rpc, LANWorkers: lan == "true", TailscaleWorkers: overlay == "true"}
		if (lan != "" && lan != "true" && lan != "false") || (overlay != "" && overlay != "true" && overlay != "false") ||
			cfg.LANWorkers && cfg.TailscaleWorkers || !pairing.Valid(rpc) || !cfg.AllowsWorkerBind(h) || !pairing.ValidPeer(rpc, peer) {
			return errors.New("use a matching private controller profile and specify the approved worker IPv4 in Tailscale mode")
		}
		if cfg.TailscaleWorkers {
			if err := tailnet.RequireLocal(ctx, h); err != nil {
				return err
			}
		}
		info, err := os.Stdout.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return errors.New("display invitations only in a private terminal")
		}
		l, err := net.Listen("tcp4", net.JoinHostPort(h, pairing.Port))
		if err != nil {
			return errors.New("cannot open invitation port 55053")
		}
		invite, closeInvite := context.WithTimeout(context.Background(), 5*time.Minute)
		defer closeInvite()
		code := pairing.Code()
		fmt.Println("Private one-use code for", id, "at", rpc, "(5 minutes). Share privately and clear your terminal afterwards.")
		fmt.Println(code)
		go pairing.Announce(invite, rpc)
		return pairing.ServePeer(invite, l, rpc, dir, code, peer, func(path string) error {
			fp, e := pki.Issue(dir, path, id)
			if e != nil {
				return errors.New("cannot issue worker certificate")
			}
			approval, stop := context.WithTimeout(invite, 4*time.Second)
			defer stop()
			if store.Approve(approval, id, fp) != nil {
				return errors.New("approval failed, check worker ID and prior approvals")
			}
			fmt.Println("Approved worker", id, "for registration within ten minutes")
			return nil
		})
	}
	fp, err := pki.Issue(dir, args[1], id)
	if err != nil {
		return errors.New("issuance failed, check signing files and use a new bundle directory")
	}
	if err := store.Approve(ctx, id, fp); err != nil {
		return errors.New("bundle created but approval failed, check database and revoke previous credential before replacement")
	}
	fmt.Println("Approved worker", id, "for first registration within 10 minutes")
	return nil
}
