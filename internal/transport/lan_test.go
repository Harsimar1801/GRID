package transport

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
)

type registrationService struct {
	pb.UnimplementedGridServiceServer
}

func (registrationService) RegisterWorker(_ context.Context, in *pb.RegisterWorkerRequest) (*pb.RegisterWorkerResponse, error) {
	return &pb.RegisterWorkerResponse{SessionId: in.WorkerId}, nil
}

func TestLANTransportRequiresWorkerCertificate(t *testing.T) {
	testRemoteWorkerTransport(t, false, "192.168.45.7", "192.168.45.8")
}

func TestTailscaleTransportRequiresWorkerCertificate(t *testing.T) {
	testRemoteWorkerTransport(t, true, "100.66.1.1", "100.66.1.2")
}

func testRemoteWorkerTransport(t *testing.T, overlay bool, host, other string) {
	t.Helper()
	dir := t.TempDir()
	var err error
	if overlay {
		err = pki.InitTailscale(dir, host)
	} else {
		err = pki.InitLAN(dir, net.ParseIP(host))
	}
	if err != nil {
		t.Fatal(err)
	}
	c := config.Config{TLSDir: dir, LANWorkers: !overlay, TailscaleWorkers: overlay, RPC: host + ":55051", Token: "operator-test-token"}
	server, err := Server(c)
	if err != nil {
		t.Fatal(err)
	}
	bad := c
	bad.RPC = other + ":55051"
	if unexpected, err := Server(bad); err == nil {
		unexpected.Stop()
		t.Fatal("started with a certificate for a different IP")
	}
	pb.RegisterGridServiceServer(server, registrationService{})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	defer server.Stop()
	go server.Serve(listener)
	c.RPC = listener.Addr().String()
	anonymous, err := Dial(c)
	if err != nil {
		t.Fatal(err)
	}
	defer anonymous.Close()
	request := &pb.RegisterWorkerRequest{WorkerId: "lan-test"}
	if _, err := pb.NewGridServiceClient(anonymous).RegisterWorker(t.Context(), request); status.Code(err) != codes.Unavailable {
		t.Fatalf("missing client key: %v", err)
	}

	bundle := filepath.Join(dir, "worker")
	if _, err := pki.Issue(dir, bundle, "lan-test"); err != nil {
		t.Fatal(err)
	}
	c.TLSDir = bundle
	worker, err := dial(c, true)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	client := pb.NewGridServiceClient(worker)
	if reply, err := client.RegisterWorker(t.Context(), request); err != nil || reply.SessionId != request.WorkerId {
		t.Fatalf("valid client: %v %v", reply, err)
	}
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+c.Token)
	if _, err := client.Inspect(ctx, &pb.InspectRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("LAN operator RPC: %v", err)
	}
}
