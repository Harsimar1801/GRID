package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
)

func (s Store) SaveRuntimeCapabilities(ctx context.Context, id, session string, snapshot []byte) error {
	return s.updateSession(ctx, `UPDATE workers SET runtime_capabilities=$3,runtime_observed_at=clock_timestamp()
 WHERE id=$1 AND session_id=$2 AND unregistered_at IS NULL`, id, session, snapshot)
}

func (s Store) RuntimeCapabilities(ctx context.Context, id string) (runtimeprofile.Observation, error) {
	var out runtimeprofile.Observation
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT w.runtime_capabilities,w.runtime_observed_at,
 coalesce(w.runtime_observed_at>=statement_timestamp()-make_interval(secs=>$2),false)
 AND w.unregistered_at IS NULL AND h.health IN ('ONLINE','BUSY','DEGRADED','DRAINING')
 FROM workers w JOIN worker_health h ON h.id=w.id WHERE w.id=$1`, id, runtimeprofile.FreshFor.Seconds()).
		Scan(&raw, &out.ObservedAt, &out.Fresh)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, execution.ErrWorkerMissing
	}
	if err != nil {
		return out, err
	}
	if out.Fresh {
		err = json.Unmarshal(raw, &out.Snapshot)
	}
	if out.Profiles == nil {
		out.Profiles = []runtimeprofile.Capability{}
	}
	return out, err
}
