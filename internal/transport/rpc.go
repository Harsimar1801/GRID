// Package transport provides verified TLS for the GRID control plane.
package transport

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/tailnet"
)

func Server(c config.Config) (*grpc.Server, error) {
	roots, err := pki.Roots(c.TLSDir)
	if err != nil {
		return nil, errors.New("load controller CA failed")
	}
	pair, err := pki.Pair(c.TLSDir, "controller")
	if err != nil {
		return nil, errors.New("load controller key pair failed")
	}
	security := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair},
		ClientCAs: roots, ClientAuth: tls.VerifyClientCertIfGiven}
	if c.RemoteWorkers() {
		host, _, err := net.SplitHostPort(c.RPC)
		leaf, certErr := x509.ParseCertificate(pair.Certificate[0])
		if err != nil || certErr != nil || leaf.VerifyHostname(host) != nil {
			return nil, errors.New("controller certificate does not cover the configured private worker address")
		}
		security.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return grpc.NewServer(grpc.Creds(credentials.NewTLS(security)), grpc.ConnectionTimeout(5*time.Second),
		grpc.MaxRecvMsgSize(512<<10), grpc.MaxConcurrentStreams(64),
		grpc.UnaryInterceptor(authorize(c.Token, c.RemoteWorkers())), grpc.StreamInterceptor(func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
			if info.FullMethod != pb.GridService_DownloadReview_FullMethodName && info.FullMethod != pb.GridService_WorkerStream_FullMethodName && info.FullMethod != pb.GridService_FetchInput_FullMethodName && info.FullMethod != pb.GridService_CommitVideo_FullMethodName {
				return status.Error(codes.PermissionDenied, "unknown stream")
			}
			ctx, err := authenticated(stream.Context())
			if err != nil {
				return err
			}
			return next(srv, &verifiedStream{stream, ctx})
		})), nil
}

type verifiedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *verifiedStream) Context() context.Context { return s.ctx }

func authorize(token string, workersOnly bool) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		switch req.(type) {
		case *pb.InspectRequest, *pb.SubmitRequest, *pb.CancelRequest:
			if workersOnly {
				return nil, status.Error(codes.PermissionDenied, "operator RPCs are disabled on the worker listener")
			}
			values := metadata.ValueFromIncomingContext(ctx, "authorization")
			if token == "" || len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte("Bearer "+token)) != 1 {
				return nil, status.Error(codes.Unauthenticated, "invalid operator credentials")
			}
		case *pb.ReviewWorkloadsRequest, *pb.RegisterWorkerRequest, *pb.UnregisterWorkerRequest, *pb.ClaimRequest, *pb.ReportRequest, *pb.ReportTelemetryRequest, *pb.ReportRuntimeCapabilitiesRequest:
			verified, err := authenticated(ctx)
			if err != nil {
				return nil, err
			}
			ctx = verified
			if named, ok := req.(interface{ GetWorkerId() string }); ok {
				principal, _ := Worker(ctx)
				if named.GetWorkerId() != principal.ID {
					return nil, status.Error(codes.PermissionDenied, "worker identity mismatch")
				}
			}
		default:
			return nil, status.Error(codes.PermissionDenied, "unknown operation")
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		start := time.Now()
		reply, err := next(ctx, req)
		slog.Debug("rpc request", "method", info.FullMethod, "code", status.Code(err).String(), "elapsed_ms", time.Since(start).Milliseconds())
		return reply, err
	}
}

// Dial connects an operator. DialWorker never transmits the operator token.
func Dial(c config.Config) (*grpc.ClientConn, error)       { return dial(c, false) }
func DialWorker(c config.Config) (*grpc.ClientConn, error) { return dial(c, true) }

func dial(c config.Config, worker bool) (*grpc.ClientConn, error) {
	if worker && !config.WorkerEndpoint(c.RPC) {
		return nil, errors.New("private controller address required")
	}
	roots, err := pki.Roots(c.TLSDir)
	if err != nil {
		return nil, errors.New("load trusted controller CA failed")
	}
	security := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}
	if worker {
		pair, err := pki.Pair(c.TLSDir, "worker")
		if err != nil {
			return nil, errors.New("load worker certificate and key failed")
		}
		// The bundle can change between desktop consent and dialing. Bind
		// both the client identity and server trust to the actual TLS pair.
		if c.WorkerFingerprint != "" {
			digest := sha256.Sum256(pair.Certificate[0])
			leaf, err := x509.ParseCertificate(pair.Certificate[0])
			if err != nil || hex.EncodeToString(digest[:]) != c.WorkerFingerprint || leaf.Subject.CommonName != c.Offer.WorkerID {
				return nil, errors.New("worker certificate changed, enroll again")
			}
			chains, err := leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
			if err != nil || len(chains) != 1 || len(chains[0]) != 2 || !chains[0][1].IsCA {
				return nil, errors.New("expected a directly issued GRID worker certificate")
			}
			security.RootCAs = x509.NewCertPool()
			security.RootCAs.AddCert(chains[0][1])
		}
		security.Certificates = []tls.Certificate{pair}
	}
	options := []grpc.DialOption{grpc.WithTransportCredentials(credentials.NewTLS(security)), grpc.WithIdleTimeout(0), grpc.WithNoProxy(),
		grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			ctx, cancel := context.WithTimeout(ctx, config.RPCTimeout)
			defer cancel()
			if !worker {
				ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+c.Token)
			}
			return invoke(ctx, method, req, reply, cc, opts...)
		})}
	host, _, _ := net.SplitHostPort(c.RPC)
	if worker && tailnet.IPv4(host) {
		options = append(options, grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			dialer, err := tailnet.Dialer(ctx, c.RPC, config.RPCTimeout)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, "tcp4", c.RPC)
		}))
	}
	return grpc.NewClient(c.RPC, options...)
}
