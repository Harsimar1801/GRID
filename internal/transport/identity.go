package transport

import (
	"context"
	"crypto/sha256"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"grid.local/grid/internal/scheduler"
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
	return context.WithValue(ctx, identityKey{}, id), nil
}
