package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pairing"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/tailnet"
)

const dashboardAddress = "127.0.0.1:3000"

func dashboard(files fs.FS) http.Handler {
	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != dashboardAddress || r.Method != "GET" && r.Method != "HEAD" {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		// Never list directories or serve files from the private profile.
		f, err := fs.Stat(files, name)
		if err != nil || !f.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
}

// The native owner holds both anonymous pipes. No management HTTP endpoint.
func desktopController(parent context.Context, c config.Config) error {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		if info, e := f.Stat(); e != nil || info.Mode()&os.ModeNamedPipe == 0 {
			return errors.New("desktop requires private pipes")
		}
	}
	if c.HTTP != "127.0.0.1:55052" || !pairing.Valid(c.RPC) {
		return errors.New("invalid desktop endpoint")
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	root, e := os.OpenRoot(filepath.Join(filepath.Dir(exe), "dashboard"))
	if e != nil {
		return e
	}
	defer root.Close()
	if _, e = fs.Stat(root.FS(), "index.html"); e != nil {
		return e
	}
	listener, e := net.Listen("tcp4", dashboardAddress)
	if e != nil {
		return errors.New("dashboard address busy")
	}
	defer listener.Close()
	ctx, stop := context.WithCancel(parent)
	defer stop()
	web := http.Server{Handler: dashboard(root.FS()), ReadHeaderTimeout: 4 * time.Second, IdleTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second}
	defer web.Close()
	pool, e := pgxpool.New(ctx, c.Database)
	if e != nil {
		return errors.New("database configuration")
	}
	defer pool.Close()
	lines := make(chan string, 1)
	go func() {
		defer stop()
		scan := bufio.NewScanner(os.Stdin)
		scan.Buffer(make([]byte, 256), 256)
		for scan.Scan() {
			select {
			case lines <- scan.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	ready := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		if ctx.Err() != nil {
			return
		}
		go func() {
			if web.Serve(listener) != nil {
				stop()
			}
		}()
		fmt.Println("ready")
		manage(ctx, c, postgres.Store{Pool: pool}, lines, os.Stdout)
	}()
	err := run(ctx, c, false, func(endpoints) { close(ready) })
	stop()
	<-finished
	return err
}

func manage(ctx context.Context, c config.Config, store postgres.Store, lines <-chan string, out io.Writer) {
	var done chan error
	var cancel context.CancelFunc
	defer func() {
		if done != nil {
			cancel()
			<-done
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-done:
			cancel()
			done = nil
			if err == nil {
				fmt.Fprintln(out, "paired")
			} else {
				fmt.Fprintln(out, "closed")
			}
		case line := <-lines:
			action, args, _ := strings.Cut(line, " ")
			id, peer, _ := strings.Cut(args, " ")
			switch {
			case line == "cancel":
				if done != nil {
					cancel()
				}
			case line == "check":
				check, end := context.WithTimeout(ctx, 5*time.Second)
				objects, e := storage.Connect(c.Objects)
				if e != nil || objects.Prepare(check) != nil {
					fmt.Fprintln(out, "storage-error")
				} else {
					fmt.Fprintln(out, "storage-ok")
				}
				end()
			case done != nil || !scheduler.ValidID(id):
				fmt.Fprintln(out, "refused")
			case action == "revoke" && peer == "":
				tx, end := context.WithTimeout(ctx, 5*time.Second)
				if store.Revoke(tx, id) != nil {
					fmt.Fprintln(out, "refused")
				} else {
					fmt.Fprintln(out, "revoked")
				}
				end()
			case action == "invite":
				host, _, _ := net.SplitHostPort(c.RPC)
				if !c.AllowsWorkerBind(host) || !pairing.ValidPeer(c.RPC, peer) {
					fmt.Fprintln(out, "refused")
					continue
				}
				if c.TailscaleWorkers && tailnet.RequireLocal(ctx, host) != nil {
					fmt.Fprintln(out, "tailnet-unavailable")
					continue
				}
				l, e := net.Listen("tcp4", net.JoinHostPort(host, pairing.Port))
				if e != nil {
					fmt.Fprintln(out, "port-busy")
					continue
				}
				invite, end := context.WithTimeout(ctx, 5*time.Minute)
				cancel = end
				code := pairing.Code()
				done = make(chan error, 1)
				fmt.Fprintln(out, "invite", code)
				go pairing.Announce(invite, c.RPC)
				go func(ch chan<- error) {
					ch <- pairing.ServePeer(invite, l, c.RPC, c.TLSDir, code, peer, func(path string) error {
						fp, err := pki.Issue(c.TLSDir, path, id)
						if err != nil {
							return err
						}
						tx, finish := context.WithTimeout(invite, 4*time.Second)
						defer finish()
						return store.Approve(tx, id, fp)
					})
				}(done)
			default:
				fmt.Fprintln(out, "refused")
			}
		}
	}
}
