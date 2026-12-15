package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"grid.local/grid/internal/execution"
)

func (s Store) ConfigureHealth(ctx context.Context, p execution.HealthPolicy, ttl time.Duration) error {
	if !p.Valid() || ttl <= 0 {
		return errors.New("invalid worker health policy")
	}
	_, err := s.Pool.Exec(ctx, `UPDATE cluster SET heartbeat_seconds=$1,suspect_after=$2,offline_after=$3,
 telemetry_ttl=make_interval(secs=>$4) WHERE singleton`, int(p.Interval/time.Second), p.SuspectAfter, p.OfflineAfter, ttl.Seconds())
	return err
}

// Drain is operator intent tied to an identity, independent of session changes.
func (s Store) SetDraining(ctx context.Context, id string, drain bool) (bool, error) {
	tag, err := s.Pool.Exec(ctx, "UPDATE workers SET draining=$2 WHERE id=$1", id, drain)
	return tag.RowsAffected() == 1, err
}

// Registration and frame updates publish synchronously. Sweep for changes
// caused by time passing or task completion without locking busy sessions.
func (s Store) RefreshHealth(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `SELECT refresh_worker_health(changed.id) FROM (
 SELECT w.id FROM workers w JOIN worker_health h ON h.id=w.id
 WHERE w.published_health IS DISTINCT FROM h.health
 ORDER BY w.id FOR UPDATE OF w SKIP LOCKED) AS changed`)
	return err
}

func (s Store) MonitorHealth(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.RefreshHealth(check)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("worker health refresh failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
