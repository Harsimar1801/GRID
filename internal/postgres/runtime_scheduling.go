package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

// Derive admission requirements from the immutable job, never from an offer.
func runtimeTask(l *execution.Lease, base scheduler.Task) (scheduler.RuntimeTask, error) {
	t := scheduler.RuntimeTask{Task: base}
	raw := l.Partition.Operation
	var cpu, ram int
	switch l.Partition.Adapter {
	case nativejob.C, nativejob.CPP:
		a, e := nativejob.Parse(raw)
		if e != nil || a.Adapter != l.Partition.Adapter {
			return t, workload.ErrInvalid
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = a.Compiler, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
	case pythonjob.Name:
		a, e := pythonjob.Parse(raw)
		if e != nil {
			return t, e
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = runtimeprofile.Python, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
	case javajob.Name:
		a, e := javajob.Parse(raw)
		if e != nil {
			return t, e
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = runtimeprofile.Java, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
	case buildjob.Name:
		a, e := buildjob.Parse(raw)
		if e != nil {
			return t, e
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = a.Profile, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
	case videojob.Name:
		a, e := videojob.Parse(raw)
		if e != nil {
			return t, e
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = runtimeprofile.FFmpeg, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
		// Existing jobs predate input size accounting.
		if t.Bytes == 0 {
			t.Bytes = videojob.MaxInput
		}
	case renderjob.Name:
		a, e := renderjob.Parse(raw)
		if e != nil {
			return t, e
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = runtimeprofile.Blender, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
		t.Device = a.Device
	case sciencejob.Name:
		a, e := sciencejob.Parse(raw)
		if e != nil {
			return t, e
		}
		t.Profile.Kind, t.Profile.ImageID, t.Version, t.Approval, t.Placement, t.Owner, cpu, ram = runtimeprofile.Scientific, a.Image, a.Version, a.ID(), a.Placement, a.Worker, a.CPU, a.RAM
		t.Device = a.Device
	default:
		return t, workload.ErrUnsupported
	}
	if t.Approval != l.ProjectSHA256 || float64(cpu)/100 != t.CPU || ram != t.RAM {
		return t, workload.ErrInvalid
	}
	return t, nil
}

// The registration and job are locked by acquire. Peers can change while
// scoring, but only the locked poller can receive this attempt.
func selectRuntime(ctx context.Context, tx pgx.Tx, now time.Time, policy scheduler.Policy, caller string, l *execution.Lease, base scheduler.Task, workers []scheduler.Worker, pending bool, kind string, dependencies, ordinal int) ([]byte, error) {
	t, err := runtimeTask(l, base)
	if err != nil {
		return nil, err
	}
	t.Graph = runtimeGraph(kind)
	t.Dependencies = dependencies
	if pending && policy.Elastic.Enabled && policy.Strategy == scheduler.CompletionTime {
		err = tx.QueryRow(ctx, "SELECT worker_id,planned_at FROM pending_routes WHERE task_id=$1", l.TaskID).Scan(&t.Preferred, &t.PlannedAt)
		if err != nil && err != pgx.ErrNoRows {
			return nil, err
		}
	}
	// Only inspect the last 32 closed attempts per authorized poller. A
	// successful invocation is one unit of work. Match build cache class
	// and graph role. Distinct native units and custom tasks can have very
	// different costs, including a previously cached object at this ordinal.
	rows, err := tx.Query(ctx, `SELECT w.id, coalesce(w.hardware_profile->>'cpu_architecture',''),
 coalesce((w.hardware_profile->>'storage_available_bytes')::float8,0), c.cap,
 hist.samples, coalesce(hist.service,0),coalesce(hist.output_bytes,0)
 FROM workers w
 LEFT JOIN LATERAL (SELECT value cap FROM jsonb_array_elements(w.runtime_capabilities->'profiles')
 WHERE value->>'kind'=$2 LIMIT 1) c ON true
 CROSS JOIN LATERAL (
 SELECT count(*) AS samples,
 avg(greatest(0.01,extract(epoch from a.ended_at-a.started_at)-coalesce(a.transfer_seconds,CASE WHEN $8>0 THEN (a.scheduling_decision->>'transfer_seconds')::float8 END,0)
 -coalesce((a.scheduling_decision->'runtime'->>'artifact_seconds')::float8,0)))::float8 service,
 avg(CASE WHEN j.adapter='grid.video.v1' THEN (convert_from(a.structured_result,'UTF8')::jsonb->>'size_bytes')::float8
 ELSE octet_length(a.structured_result) END) output_bytes
 FROM (SELECT task_id,started_at,ended_at,transfer_seconds,outcome,scheduling_decision,structured_result
 FROM task_attempts WHERE worker_id=w.id AND ended_at IS NOT NULL ORDER BY ended_at DESC,id LIMIT 32) a
 JOIN tasks old ON old.id=a.task_id JOIN jobs j ON j.id=old.job_id
 WHERE a.outcome='success' AND j.project_sha256=$1 AND j.application_kind=$7
 AND coalesce(cardinality(old.dag_parents),0)=$8
 AND ($7 NOT IN ('grid.native-units.v1','grid.project-parallel.v1') OR old.input_ordinal=$9)
 AND coalesce((a.scheduling_decision->'runtime'->>'build_cached')::bool,false)=coalesce((c.cap->>'build_cached')::bool,false)
 ) hist
 WHERE w.project_sha256=$1 AND w.unregistered_at IS NULL AND w.last_poll_at >= $3 AND w.telemetry_received_at >= $4
 AND w.runtime_observed_at >= $5 AND w.id=ANY($6::text[])`, t.Approval, string(t.Profile.Kind), now.Add(-policy.PollWindow), now.Add(-policy.TelemetryTTL), now.Add(-runtimeprofile.FreshFor), append([]string{t.Owner}, t.Placement.AdditionalWorkers...), kind, dependencies, ordinal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	observations := map[string]scheduler.RuntimeWorker{}
	for rows.Next() {
		var id string
		var w scheduler.RuntimeWorker
		var raw []byte
		if err = rows.Scan(&id, &w.Architecture, &w.StorageBytes, &raw, &w.Samples, &w.ServiceSeconds, &w.ResultBytes); err != nil {
			return nil, err
		}
		if raw != nil && json.Unmarshal(raw, &w.Capability) != nil {
			continue
		}
		observations[id] = w
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	fleet := make([]scheduler.RuntimeWorker, 0, len(workers))
	for _, base := range workers {
		w := observations[base.ID]
		w.Worker = base
		fleet = append(fleet, w)
	}
	d, err := policy.ChooseRuntime(now, t, fleet)
	if err != nil || d.Worker == "" {
		return nil, err
	}
	if d.Worker != caller {
		if pending && policy.Elastic.Enabled && policy.Strategy == scheduler.CompletionTime && d.Worker != t.Preferred {
			_, err = tx.Exec(ctx, `INSERT INTO pending_routes(task_id,worker_id) VALUES ($1,$2)
 ON CONFLICT(task_id) DO UPDATE SET worker_id=excluded.worker_id,planned_at=clock_timestamp()`, l.TaskID, d.Worker)
		}
		return nil, err
	}
	return json.Marshal(d)
}
