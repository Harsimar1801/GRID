package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/nativejob"
)

type artifactCleanupFixture struct {
	artifact.Objects
	deleteErr error
	removed   []string
}

func (f *artifactCleanupFixture) AbortUpload(context.Context, string) error { return nil }
func (f *artifactCleanupFixture) Delete(_ context.Context, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.removed = append(f.removed, key)
	return nil
}

func TestArtifactQuotaAndRetention(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job, r := runningBuild(t, s)
	e := artifact.New("report", "test.json", "report", []byte("fixture"))
	entries := []artifact.Entry{e}
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			id, err := s.ReserveArtifacts(ctx, r.TaskID, r.AttemptID, entries, e.Size)
			if err == nil {
				ids <- id
			} else if !errors.Is(err, artifact.ErrQuota) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	close(ids)
	if len(ids) != 1 {
		t.Fatal("quota allowed competing reservations", len(ids))
	}
	first := <-ids
	if _, _, err := s.ArtifactManifest(ctx, job, r.TaskID); !errors.Is(err, execution.ErrTaskMissing) {
		t.Fatal("staging visible", err)
	}
	if err := s.AbandonArtifacts(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE artifact_publications SET staging_until=now() WHERE id=$1", first); err != nil {
		t.Fatal(err)
	}
	f := &artifactCleanupFixture{deleteErr: errors.New("object store down")}
	if _, err := s.PurgeArtifacts(ctx, f); !errors.Is(err, f.deleteErr) {
		t.Fatal(err)
	}
	if _, err := s.ReserveArtifacts(ctx, r.TaskID, r.AttemptID, entries, e.Size); !errors.Is(err, artifact.ErrQuota) {
		t.Fatal("unreleased bytes", err)
	}
	f.deleteErr = nil
	if removed, err := s.PurgeArtifacts(ctx, f); err != nil || !removed {
		t.Fatal(removed, err)
	}
	second, err := s.ReserveArtifacts(ctx, r.TaskID, r.AttemptID, entries, 3*e.Size)
	if err != nil {
		t.Fatal(err)
	}
	competing, err := s.ReserveArtifacts(ctx, r.TaskID, r.AttemptID, entries, 3*e.Size)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Cancel(ctx, job); err != nil {
		t.Fatal(err)
	}
	winners := make(chan string, 2)
	for _, id := range []string{second, competing} {
		wg.Go(func() {
			err := s.PublishArtifacts(ctx, id, r.TaskID, r.AttemptID, time.Hour)
			if err == nil {
				winners <- id
			} else if !errors.Is(err, artifact.ErrConcurrent) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatal("manifest publication race", len(winners))
	}
	winner := <-winners
	m, published, err := s.ArtifactManifest(ctx, job, r.TaskID)
	if err != nil || published != winner || len(m.Entries) != 1 || m.Entries[0] != e {
		t.Fatal(m, err)
	}
	if _, err = s.Pool.Exec(ctx, "UPDATE artifact_publications SET expires_at=now()-interval '1 hour' WHERE id=$1", winner); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ArtifactManifest(ctx, job, r.TaskID); !errors.Is(err, artifact.ErrExpired) {
		t.Fatal("expired manifest visible", err)
	}
	if removed, err := s.PurgeArtifacts(ctx, f); err != nil || !removed || f.removed[len(f.removed)-1] != artifact.Key(winner, e.ID) {
		t.Fatal(f.removed, err)
	}
	if _, _, err = s.ArtifactManifest(ctx, job, r.TaskID); !errors.Is(err, artifact.ErrExpired) {
		t.Fatal("missing retention tombstone", err)
	}
}

func TestArtifactRejectsUnverifiedReceipt(t *testing.T) {
	s := database(t)
	job, r := runningBuild(t, s)
	ctx := t.Context()
	exit := 1
	zero := int64(0)
	var id string
	if err := s.Pool.QueryRow(ctx, "SELECT project_sha256 FROM jobs WHERE id=$1", job).Scan(&id); err != nil {
		t.Fatal(err)
	}
	r.Value = &zero
	r.Structured, _ = json.Marshal(buildjob.Result{Adapter: buildjob.Name, Profile: "node", Approval: id, Build: nativejob.StageResult{Exit: &exit, Stdout: []byte{}, Stderr: []byte("compile failed")}})
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	info, err := s.ArtifactTask(ctx, job, r.TaskID)
	if err != nil || len(info.Result) == 0 {
		t.Fatal(err)
	}
	// Simulate database corruption in the isolated fixture.
	if _, err = s.Pool.Exec(ctx, "UPDATE result_receipts SET digest=decode(repeat('01',32),'hex') WHERE attempt_id=$1", r.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ArtifactTask(ctx, job, r.TaskID); !errors.Is(err, artifact.ErrIntegrity) {
		t.Fatal(err)
	}
}
