package pairing

import (
	"context"
	"grid.local/grid/internal/pki"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateDiscovery(t *testing.T) {
	for _, s := range []string{"0.0.0.0:42", "example.org:43", "8.8.8.8:9", "192.168.1.1:0", "10.2.3.4:65536"} {
		if Valid(s) {
			t.Fatal(s)
		}
	}
	if hint(beacon+"10.0.0.2:55051", "10.0.0.2") == "" || hint(beacon+"10.0.0.2:55051", "10.0.0.3") != "" || hint("other", "10.0.0.2") != "" {
		t.Fatal("invalid discovery filter")
	}
}
func TestOneTimeInvitation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "certs")
	if e := pki.Init(dir); e != nil {
		t.Fatal(e)
	}
	for _, rpc := range []string{"10.1.2.3:55051", "127.0.0.1:55051"} {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		addr := l.Addr().String()
		code := Code()
		done := make(chan error, 1)
		invite, stop := context.WithCancel(ctx)
		go func() {
			done <- Serve(invite, l, rpc, dir, code, func(path string) error { _, err := pki.Issue(dir, path, "test-w"); return err })
		}()
		dest := filepath.Join(t.TempDir(), "bundle")
		if claim(ctx, rpc, addr, Code(), dest) == nil || claim(ctx, rpc+"0", addr, code, dest) == nil {
			t.Fatal("bad invitation accepted")
		}
		e = claim(ctx, rpc, addr, code, dest)
		if rpc[0:3] == "10." {
			if e == nil {
				t.Fatal("accepted mismatched certificate")
			}
			stop()
			if <-done == nil {
				t.Fatal("expired invite succeeded")
			}
			continue
		}
		if e != nil {
			t.Fatal(e)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		stop()
		if _, e = pki.Pair(dest, "worker"); e != nil {
			t.Fatal(e)
		}
		if claim(ctx, rpc, addr, code, dest) == nil || claim(ctx, rpc, addr, code, dest+"2") == nil {
			t.Fatal("replacement or replay")
		}
	}
}
