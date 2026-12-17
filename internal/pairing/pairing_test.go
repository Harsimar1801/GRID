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

// A real local TLS exchange with a simulated overlay source address.
// The first connection represents a different device holding the right code.
func TestOverlayInvitationRequiresApprovedPeer(t *testing.T) {
	dir := t.TempDir()
	const rpc = "100.66.1.1:55051"
	const peer = "100.66.1.2"
	if err := pki.InitTailscale(dir, "100.66.1.1"); err != nil {
		t.Fatal(err)
	}
	for _, rejected := range []string{"", "100.66.1.1", "192.168.1.1", "::ffff:100.66.1.2"} {
		if ValidPeer(rpc, rejected) {
			t.Fatalf("accepted invalid peer %q", rejected)
		}
	}
	if !ValidPeer(rpc, peer) || hint(beacon+rpc, "100.66.1.1") != "" {
		t.Fatal("valid invitation peer or LAN discovery scope is incorrect")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	code := Code()
	done := make(chan error, 1)
	issued := 0
	go func() {
		done <- ServePeer(ctx, &sourceListener{Listener: l}, rpc, dir, code, peer, func(path string) error {
			issued++
			_, err := pki.Issue(dir, path, "approved-worker")
			return err
		})
	}()
	dest := filepath.Join(t.TempDir(), "bundle")
	if claim(ctx, rpc, l.Addr().String(), code, dest) == nil {
		t.Fatal("different overlay device claimed the invitation")
	}
	if err := claim(ctx, rpc, l.Addr().String(), code, dest); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || issued != 1 {
		t.Fatalf("issued=%d err=%v", issued, err)
	}
	if claim(ctx, rpc, l.Addr().String(), code, dest+"-replay") == nil {
		t.Fatal("overlay invitation was reusable")
	}
}

type sourceListener struct {
	net.Listener
	seen bool
}

func (l *sourceListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	source := "100.66.1.3"
	if l.seen {
		source = "100.66.1.2"
	}
	l.seen = true
	return sourceConn{conn, &net.TCPAddr{IP: net.ParseIP(source), Port: 30000}}, nil
}

type sourceConn struct {
	net.Conn
	source net.Addr
}

func (c sourceConn) RemoteAddr() net.Addr { return c.source }
