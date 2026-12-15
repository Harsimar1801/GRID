// Command grid-cert provisions a local development CA and worker identities.
package main

import (
	"context"
	"errors"
	"fmt"
	"grid.local/grid/internal/config"
	"net"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/worker"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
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
	if len(args) != 2 || (args[0] != "issue" && args[0] != "revoke") {
		return errors.New("usage: grid-cert init | init-lan PRIVATE_IP | issue NEW_BUNDLE_DIR | revoke WORKER_ID")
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
