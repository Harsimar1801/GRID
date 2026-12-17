package postgres

import (
	"context"
	"time"
)

// RuntimeCounts is discovery, not a reservation. A busy worker can report
// its capability without becoming eligible for another assignment.
func (s Store) RuntimeCounts(ctx context.Context, digest string, window time.Duration) (int, int, error) {
	if window <= 0 {
		window = 5 * time.Second
	}
	var managed, approved int
	err := s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER(WHERE $1::text<>'' AND w.project_sha256=$1)
 FROM workers w JOIN worker_health h ON h.id=w.id
 WHERE w.unregistered_at IS NULL AND w.dataset_execution AND w.predefined_operations
 AND w.last_poll_at IS NOT NULL AND (h.health='BUSY' OR
 (h.health='ONLINE' AND w.last_poll_at>=statement_timestamp()-make_interval(secs=>$2)))`, digest, window.Seconds()).Scan(&managed, &approved)
	return managed, approved, err
}
