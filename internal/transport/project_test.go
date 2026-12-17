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
	for ip, want := range map[string]bool{"127.0.0.1": true, "::1": true, "192.168.1.5": true, "10.1.2.3": true, "192.0.2.1": false, "0.0.0.0": false, "2001:db8::1": false} {
		p := &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP(ip)}}
		connected := peer.NewContext(ctx, p)
		if PrivateWorker(connected, "cpu1") != want || PrivateWorker(connected, "cpu2") || PrivateWorker(peer.NewContext(t.Context(), p), "cpu1") {
			t.Error(ip)
		}
	}
}
