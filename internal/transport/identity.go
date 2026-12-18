package transport

import (
	"context"
	"crypto/sha256"
	"net"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/tailnet"
)

type Identity struct {
	ID          string
	Fingerprint [32]byte
	Expires     time.Time
}
type identityKey struct{}

func Worker(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// PrivateWorker checks the authenticated RPC peer directly, never an
// address supplied by the caller. This is an additional project restriction.
func PrivateWorker(ctx context.Context, worker string) bool {
	id, ok := Worker(ctx)
	if !ok || id.ID != worker {
		return false
	}
	p, ok := peer.FromContext(ctx)
	if !ok {
		return false
	}
	addr, ok := p.Addr.(*net.TCPAddr)
	if !ok || addr == nil {
		return false
	}
	// Overlay traffic must arrive on the selected overlay listener. Never
	// classify a carrier NAT source as a private worker on a LAN listener.
	local, _ := p.LocalAddr.(*net.TCPAddr)
	if local != nil && tailnet.IPv4(local.IP.String()) {
		return tailnet.IPv4(addr.IP.String())
	}
	return addr.IP.IsLoopback() || (addr.IP.To4() != nil && addr.IP.IsPrivate())
}

func authenticated(ctx context.Context) (context.Context, error) {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing peer")
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.VerifiedChains) == 0 {
		return nil, status.Error(codes.Unauthenticated, "worker certificate required")
	}
	chain := info.State.VerifiedChains[0]
	leaf := chain[0]
	id := Identity{ID: leaf.Subject.CommonName, Fingerprint: sha256.Sum256(leaf.Raw), Expires: leaf.NotAfter}
	for _, cert := range chain {
		if cert.NotAfter.Before(id.Expires) {
			id.Expires = cert.NotAfter
		}
	}
	if !scheduler.ValidID(id.ID) || !time.Now().Before(id.Expires) {
		return nil, status.Error(codes.Unauthenticated, "invalid worker certificate")
	}
	verified := context.WithValue(ctx, identityKey{}, id)
	if !PrivateWorker(verified, id.ID) {
		return nil, status.Error(codes.PermissionDenied, "private worker transport required")
	}
	return verified, nil
}
