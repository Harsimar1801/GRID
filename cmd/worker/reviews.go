package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/review"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/tailnet"
	"grid.local/grid/internal/transfer"
	"grid.local/grid/internal/transport"
)

var refreshReview = errors.New("Check enrollment and the private controller connection, then refresh requests.")
var incompatible = errors.New("Check the requested version, local image pin, CPU architecture, RAM and cache budget.")

// Control frames are sent only to the native parent, outside the log stream.
func desktopReview(parent context.Context, req *desktopRequest, out io.Writer, dir string) error {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	host, _, e := net.SplitHostPort(req.Settings.Address)
	if e != nil || !(host == "localhost" || net.ParseIP(host).IsLoopback() || config.PrivateIPv4(host) || tailnet.IPv4(host)) {
		return refreshReview
	}
	if req.Action != "runtime-inbox" && !req.Consent {
		return review.Invalid
	}
	identity := *req
	identity.Action = "enroll"
	identity.Category = ""
	c, pin, e := desktopConfig(identity)
	if e != nil || pin != req.Pin {
		return refreshReview
	}
	conn, e := transport.DialWorker(c)
	if e != nil {
		return refreshReview
	}
	defer conn.Close()
	client := pb.NewGridServiceClient(conn)
	worker := c.Offer.WorkerID
	list := func(decision string) (review.Inventory, error) {
		q := &pb.ReviewWorkloadsRequest{WorkerId: worker}
		if decision != "" {
			q.Decision = decision
			q.RequestId = req.Kind
			q.ApprovalSha256 = req.ImageID
		}
		v, e := client.ReviewWorkloads(ctx, q)
		var inv review.Inventory
		if e != nil || len(v.InventoryJson) > 1<<20 || json.Unmarshal(v.InventoryJson, &inv) != nil {
			return inv, refreshReview
		}
		return inv, nil
	}
	inv, e := list("")
	if e != nil {
		return e
	}
	reg, e := runtimeprofile.NewRegistry(inv.Profiles)
	if e != nil {
		return incompatible
	}
	cache, e := sandbox.NewRuntimeCache(".", reg, req.Settings.RuntimeCacheMiB<<20)
	if e != nil {
		return incompatible
	}
	emit := json.NewEncoder(out)
	switch req.Action {
	case "runtime-inbox":
	case "runtime-admit":
		p, ok := reg.Find(runtimeprofile.Kind(req.Kind))
		if !ok || p.ImageID != req.ImageID || !localPin(p) {
			return incompatible
		}
		if _, e = cache.Prepare(ctx, p.Kind, p.ImageID); e != nil {
			if errors.Is(e, sandbox.ErrRuntimeImageMissing) {
				return sandbox.ErrRuntimeImageMissing
			}
			return incompatible
		}
	case "runtime-approve", "runtime-reject", "runtime-revoke", "start":
		var r review.Record
		for _, item := range inv.Requests {
			if item.ID == req.Kind && item.Digest == req.ImageID && item.Worker == worker {
				r = item
			}
		}
		if uuid.Validate(r.ID) != nil || !projectbundle.ValidDigest(req.ImageID) {
			return refreshReview
		}
		if req.Action == "runtime-approve" || req.Action == "start" {
			d, err := r.Check(reg)
			if err != nil || !localPin(d.Profile) || d.RAM > req.Settings.RAM || req.Settings.CPU < 1 {
				return incompatible
			}
			ready := false
			for _, cap := range cache.Discover(ctx).Profiles {
				if cap.Profile == d.Profile && cap.Status == runtimeprofile.Ready && cap.Version == d.Version && cap.Architecture == runtime.GOARCH {
					ready = true
				}
			}
			if !ready {
				return incompatible
			}
			if req.Action == "start" {
				if r.Status != "approved" || req.Category != r.Category || dir == "" {
					return refreshReview
				}
				if d.Package != "" {
					recv := reviewReceiver(ctx, client, worker, r)
					err = downloadBundle(filepath.Join(dir, r.Category+".zip"), r, d.Package, recv, func(n int64) {
						_ = emit.Encode(map[string]any{"msg": "review download", "bytes": n, "total": r.Size})
					})
					if err != nil {
						return errors.New("Package transfer or verification failed. Refresh and check the ZIP checksum.")
					}
					if r.Category == "python" {
						source, err := os.Open(filepath.Join(dir, "python.zip"))
						if err != nil {
							return incompatible
						}
						_, err = cache.PrepareDependencies(ctx, source, d.Package, d.Profile.ImageID)
						source.Close()
						if err != nil {
							return errors.New("Cannot verify offline Python dependencies. Check every version in the manifest against the prepared image.")
						}
					}
				}
				registry, _ := json.Marshal(map[string]any{"version": 1, "profiles": []runtimeprofile.Profile{d.Profile}})
				if os.WriteFile(filepath.Join(dir, "profiles.json"), registry, 0600) != nil || os.WriteFile(filepath.Join(dir, r.Category+".json"), d.Bytes(), 0600) != nil {
					return incompatible
				}
				req.reviewDir = dir
				return nil
			}
		}
		decision := map[string]string{"runtime-approve": "approved", "runtime-reject": "rejected", "runtime-revoke": "revoked"}[req.Action]
		inv, e = list(decision)
		if e != nil {
			return e
		}
	default:
		return review.Invalid
	}
	return emit.Encode(map[string]any{"msg": "review inbox", "requests": inv.Requests, "inventory": cache.Discover(ctx), "arch": runtime.GOARCH})
}

func localPin(p runtimeprofile.Profile) bool {
	if _, e := os.Stat(desktopRegistry); errors.Is(e, os.ErrNotExist) {
		return true
	}
	reg, e := runtimeprofile.LoadRegistry(desktopRegistry)
	existing, ok := reg.Find(p.Kind)
	return e == nil && (!ok || existing == p)
}

// Keep the cursor private to this consented download. downloadBundle still
// checks the approved size, full SHA-256 and manifest before any use.
func reviewReceiver(ctx context.Context, client pb.GridServiceClient, worker string, r review.Record) func() (*pb.DownloadReviewResponse, error) {
	var offset uint64
	var recv func() (*pb.DownloadReviewResponse, error)
	var failures int
	var resumed bool
	return func() (*pb.DownloadReviewResponse, error) {
		var chunk *pb.DownloadReviewResponse
		err := transfer.Retry(ctx, func() error {
			var err error
			if recv == nil {
				resumed = offset != 0
				stream, e := client.DownloadReview(ctx, &pb.DownloadReviewRequest{WorkerId: worker, RequestId: r.ID, ApprovalSha256: r.Digest, Offset: offset})
				err = e
				if e == nil {
					recv = stream.Recv
				}
			}
			if err == nil {
				chunk, err = recv()
			}
			if transfer.Transient(err) {
				recv = nil
				failures++
				if failures > 4 {
					return review.Invalid
				}
			}
			return err
		})
		if err == nil {
			if chunk == nil || (resumed || chunk.Offset != nil) && chunk.GetOffset() != offset {
				return nil, review.Invalid
			}
			offset += uint64(len(chunk.Data))
		}
		return chunk, err
	}
}

func downloadBundle(path string, r review.Record, digest string, recv func() (*pb.DownloadReviewResponse, error), progress func(int64)) error {
	if r.Size <= 0 || r.Size > projectbundle.MaxArchive {
		return review.Invalid
	}
	f, e := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	h := sha256.New()
	dst := io.MultiWriter(f, h)
	var total int64
	for {
		chunk, err := recv()
		if err == io.EOF {
			break
		}
		if err != nil || len(chunk.GetData()) == 0 || len(chunk.Data) > 128<<10 {
			return review.Invalid
		}
		total += int64(len(chunk.Data))
		if total > r.Size {
			return review.Invalid
		}
		if _, err = dst.Write(chunk.Data); err != nil {
			return err
		}
		progress(total)
	}
	if total != r.Size || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return review.Invalid
	}
	m, e := projectbundle.Inspect(f, total)
	actual, marshalErr := json.Marshal(m)
	expected, expectedErr := json.Marshal(r.Manifest)
	if e != nil || marshalErr != nil || expectedErr != nil || !bytes.Equal(actual, expected) {
		return review.Invalid
	}
	return f.Sync()
}
