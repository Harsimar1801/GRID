package postgres

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"grid.local/grid/internal/ingest"
	"strings"
	"testing"
)

type cleanupObjects struct {
	ingest.Objects
	fail             bool
	abortErr         error
	aborted, deleted string
}

func (o *cleanupObjects) AbortUpload(_ context.Context, key string) error {
	o.aborted = key
	return o.abortErr
}
func (o *cleanupObjects) Delete(_ context.Context, key string) error {
	if o.fail {
		return errors.New("interrupted")
	}
	o.deleted = key
	return nil
}
func TestAbandonedReservationRecovery(t *testing.T) {
	ctx := t.Context()
	s := database(t)
	d := ingest.Dataset{ID: uuid.NewString(), Name: "demo", Format: "text"}
	f := ingest.File{ID: uuid.NewString(), Name: "demo.txt", Size: 2, Hash: strings.Repeat("a", 64)}
	if err := s.Create(ctx, &d); err != nil {
		t.Fatal(err)
	}
	if err := s.Reserve(ctx, d.ID, f, 2); err != nil {
		t.Fatal(err)
	}
	obj := &cleanupObjects{fail: true}
	svc := ingest.New(s, obj, 2, 2)
	if err := svc.Reconcile(ctx); err != nil || obj.aborted != "" {
		t.Fatal("active upload touched", err)
	}
	execFixture(t, s, "UPDATE datasets SET created_at=now()-interval '1 hour'")
	if err := svc.Reconcile(ctx); err == nil {
		t.Fatal("ignored delete failure")
	}
	if n, err := s.ReservedBytes(ctx); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if err := s.Publish(ctx, d.ID); err == nil {
		t.Fatal("published during cleanup")
	}
	if err := svc.Reconcile(ctx); err != nil {
		t.Fatal("ignored backoff", err)
	}
	obj.fail = false
	obj.abortErr = errors.New("multipart service unavailable")
	if err := svc.Remove(ctx, d.ID); !errors.Is(err, obj.abortErr) || obj.deleted != "" {
		t.Fatal("operator retry continued after failed abort", err)
	}
	if n, err := s.ReservedBytes(ctx); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	obj.abortErr = nil
	execFixture(t, s, "UPDATE datasets SET reconcile_after=now()")
	if err := svc.Reconcile(ctx); err != nil || obj.deleted != ingest.Key(d.ID, f.ID) || obj.aborted != obj.deleted {
		t.Fatal(err)
	}
	if n, err := s.ReservedBytes(ctx); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	d.ID = uuid.NewString()
	if err := s.Create(ctx, &d); err != nil {
		t.Fatal(err)
	}
	if err := s.Reserve(ctx, d.ID, f, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	execFixture(t, s, "UPDATE datasets SET created_at=now()-interval '1 hour'")
	if err := svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
}
