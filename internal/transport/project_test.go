package transport

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc/peer"
)

func TestPrivateWorker(t *testing.T) {
	ctx := context.WithValue(t.Context(), identityKey{}, Identity{ID: "cpu1"})
	if PrivateWorker(ctx, "cpu1") {
		t.Fatal("no peer")
	}
	for ip, want := range map[string]bool{"100.80.1.5": false, "127.0.0.1": true, "::1": true, "192.168.1.5": true, "10.1.2.3": true, "192.0.2.1": false, "0.0.0.0": false, "2001:db8::1": false} {
		p := &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP(ip)}}
		connected := peer.NewContext(ctx, p)
		if PrivateWorker(connected, "cpu1") != want || PrivateWorker(connected, "cpu2") || PrivateWorker(peer.NewContext(t.Context(), p), "cpu1") {
			t.Error(ip)
		}
	}
}

func TestOverlayProjectPeer(t *testing.T) {
	ctx := context.WithValue(t.Context(), identityKey{}, Identity{ID: "desk"})
	for _, tc := range []struct {
		remote, local string
		want          bool
	}{
		{"100.85.1.4", "100.85.1.2", true}, {"100.85.1.4", "192.168.1.1", false}, {"203.0.113.10", "100.85.1.2", false}, {"192.168.1.2", "100.85.1.2", false},
	} {
		p := &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP(tc.remote)}, LocalAddr: &net.TCPAddr{IP: net.ParseIP(tc.local)}}
		if PrivateWorker(peer.NewContext(ctx, p), "desk") != tc.want {
			t.Error(tc.remote, tc.local)
		}
	}
}
