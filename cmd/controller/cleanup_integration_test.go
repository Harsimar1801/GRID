package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/storage"
)

// A controller may die just after claiming cleanup, before aborting an
// unfinished multipart upload. Either retry path must finish the same work.
func TestMultipartReconciliation(t *testing.T) {
	c := storageConfig(t)
	ctx := t.Context()
	s := credentialStore(t, c)
	if err := postgres.Migrate(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	objects, err := storage.Connect(c.Objects)
	if err != nil {
		t.Fatal(err)
	}
	if err = objects.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	bucket := c.Objects.Bucket
	core, err := minio.NewCore(c.Objects.Address, &minio.Options{Creds: credentials.NewStaticV4(c.Objects.Access, c.Objects.Secret, ""), Secure: c.Objects.Secure, Region: "us-east-1", BucketLookup: minio.BucketLookupPath})
	if err != nil {
		t.Fatal(err)
	}
	svc := ingest.New(s, objects, 2, 2)
	for _, mode := range []string{"operator", "sweep"} {
		t.Run(mode, func(t *testing.T) {
			d := ingest.Dataset{ID: uuid.NewString(), Name: "partial", Format: "text"}
			f := ingest.File{ID: uuid.NewString(), Name: "in.txt", Size: 2, Hash: strings.Repeat("1", 64)}
			if err := s.Create(ctx, &d); err != nil {
				t.Fatal(err)
			}
			if err := s.Reserve(ctx, d.ID, f, 2); err != nil {
				t.Fatal(err)
			}
			key := ingest.Key(d.ID, f.ID)
			upload, err := core.NewMultipartUpload(ctx, bucket, key, minio.PutObjectOptions{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = core.AbortMultipartUpload(cleanup, bucket, key, upload)
			})
			pending := func() bool {
				list, err := core.ListMultipartUploads(ctx, bucket, key, "", "", "", 10)
				if err != nil {
					t.Fatal(err)
				}
				for _, u := range list.Uploads {
					if u.Key == key && u.UploadID == upload {
						return true
					}
				}
				return false
			}
			if !pending() {
				t.Fatal("missing multipart fixture")
			}
			if _, err := s.Pool.Exec(ctx, "UPDATE datasets SET created_at=now()-interval '1 hour' WHERE id=$1", d.ID); err != nil {
				t.Fatal(err)
			}
			if mode == "operator" {
				if id, err := s.ClaimCleanup(ctx); err != nil || id != d.ID {
					t.Fatal(id, err)
				}
				if err := svc.Remove(ctx, d.ID); err != nil {
					t.Fatal(err)
				}
			} else if err := svc.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			if pending() {
				t.Fatal("quota released with a live multipart upload")
			}
			if n, err := s.ReservedBytes(ctx); err != nil || n != 0 {
				t.Fatal(n, err)
			}
		})
	}
}
