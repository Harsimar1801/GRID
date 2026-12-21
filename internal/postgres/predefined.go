package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

func (s Store) SubmitOperation(ctx context.Context, m partition.Manifest, config []byte, policy execution.Policy) (string, error) {
	return s.submitOperation(ctx, m, config, policy, predefined.Name, "")
}
func (s Store) SubmitProject(ctx context.Context, m partition.Manifest, p *project.Package, policy execution.Policy) (string, error) {
	if p.ID() == "" {
		return "", workload.ErrInvalid
	}
	return s.submitOperation(ctx, m, p.Operation(), policy, project.Runtime, p.ID())
}

func (s Store) SubmitPython(ctx context.Context, m partition.Manifest, p *pythonjob.Approval, policy execution.Policy) (string, error) {
	if p == nil || p.Parallel != nil || len(m.Parts) != 1 || m.Parts[0].SHA256 != p.Input || m.Parts[0].Size < 1 ||
		m.Parts[0].Size > pythonjob.MaxInput || len(m.Parts[0].BatchEnds) != 0 {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	return s.submitOperation(ctx, m, p.Bytes(), policy, pythonjob.Name, p.ID())
}
func (s Store) SubmitNative(ctx context.Context, p *nativejob.Approval, policy execution.Policy) (string, error) {
	if p == nil || !p.Valid() || p.Parallel != nil {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	m := partition.Manifest{Version: 1, Parts: []partition.Part{{ID: p.Package}}}
	return s.submitOperation(ctx, m, p.Bytes(), policy, p.Adapter, p.ID())
}
func (s Store) SubmitVideo(ctx context.Context, p *videojob.Approval, policy execution.Policy, size int64) (string, error) {
	if !p.Valid() || size < 1 || size > videojob.MaxInput {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	m := partition.Manifest{Version: 1, Parts: []partition.Part{{ID: p.Input, Size: size}}}
	return s.submitOperation(ctx, m, p.Bytes(), policy, videojob.Name, p.ID())
}
func (s Store) SubmitScientific(ctx context.Context, p *sciencejob.Approval, policy execution.Policy) (string, error) {
	if !p.Valid() || p.Parallel != nil && len(p.Parallel.UpperBounds) > 0 {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	id := p.ID()
	m := partition.Manifest{Version: 1, Parts: []partition.Part{{ID: id}}}
	return s.submitOperation(ctx, m, p.Bytes(), policy, sciencejob.Name, id)
}
func (s Store) SubmitBuild(ctx context.Context, p *buildjob.Approval, policy execution.Policy) (string, error) {
	if !p.Valid() {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	m := partition.Manifest{Version: 1, Parts: []partition.Part{{ID: p.Package}}}
	return s.submitOperation(ctx, m, p.Bytes(), policy, buildjob.Name, p.ID())
}
func (s Store) SubmitJava(ctx context.Context, p *javajob.Approval, policy execution.Policy) (string, error) {
	if p == nil || !p.Valid() || p.Parallel != nil {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	m := partition.Manifest{Version: 1, Parts: []partition.Part{{ID: p.Package}}}
	return s.submitOperation(ctx, m, p.Bytes(), policy, javajob.Name, p.ID())
}
func (s Store) submitOperation(ctx context.Context, m partition.Manifest, config []byte, policy execution.Policy, adapter, approval string) (string, error) {
	return s.submitGraph(ctx, m, config, policy, adapter, approval, nil)
}

func (s Store) submitGraph(ctx context.Context, m partition.Manifest, config []byte, policy execution.Policy, adapter, approval string, graph *application.Plan) (string, error) {
	if len(m.Parts) == 0 || len(m.Parts) > predefined.MaxPartitions || !policy.Valid() {
		return "", workload.ErrInvalid
	}
	batched := false
	for _, part := range m.Parts {
		if len(part.BatchEnds) > 0 {
			batched = true
			break
		}
	}
	cfg := workload.ExecutionConfig{Operation: config, MaxRecords: m.Options.MaxRecords, CheckpointRecords: &m.Options.CheckpointRecords}
	if m.Options.AdaptiveImages {
		cfg.PartitionProfile = "adaptive-images"
	}
	// Preserve the original submission digest for legacy key replays. The
	// effective policy is persisted separately and cannot be widened on retry.
	requestPolicy := policy
	if adapter != predefined.Name && adapter != project.Runtime {
		if policy.MaxAttempts > 1 && !policy.SideEffectFree {
			return "", workload.ErrInvalid
		}
		if policy.MaxAttempts == 0 {
			policy.MaxAttempts = 1
			if policy.SideEffectFree {
				requestPolicy.MaxAttempts = 1
			}
		}
	}
	var keys []string
	projectGraph := graph != nil && graph.Kind == paralleljob.GraphKind
	standalone := projectGraph || nativejob.Supports(adapter) || adapter == javajob.Name || adapter == buildjob.Name || adapter == videojob.Name || adapter == sciencejob.Name || adapter == renderjob.Name
	if standalone {
		key := m.Parts[0].ID
		if graph != nil && graph.Kind == videojob.GraphKind {
			p, e := videojob.Parse(config)
			if e != nil {
				return "", e
			}
			key = p.Input
		}
		keys = []string{key}
	}
	spec, err := specification(adapter, m.DatasetID, approval, keys, cfg, policy, batched)
	if err != nil {
		return "", err
	}
	if projectGraph {
		spec.Inputs[0].Kind = "project-package"
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return "", workload.ErrInvalid
	}
	var job string
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var replay bool
		var err error
		// Video source size is a scheduling hint. Preserve the original
		// submission digest for replay of pre-upgrade jobs.
		identity := m
		if m.Options.AdaptiveImages {
			identity.Parts = nil
			identity.Options.TargetBytes = 0
			identity.Options.MaxRecords = 0
		}
		if adapter == videojob.Name {
			identity.Parts = []partition.Part{{ID: m.Parts[0].ID}}
		}
		identityGraph := graph
		// An auto replay identifies the approved operation and requested mode.
		// Capacity or history may have changed since the first immutable plan.
		adaptiveScience := graph != nil && graph.Kind == sciencejob.GraphKind && graph.Profile == "auto"
		if adaptiveScience || graph != nil && graph.Kind == videojob.GraphKind {
			identity.Parts = []partition.Part{{ID: keys[0]}}
			identityGraph = &application.Plan{Kind: graph.Kind, Profile: graph.Profile}
		}
		if adaptiveScience && len(m.Parts) == 1 {
			graph = nil // Whole invocation uses the original non-sharded worker path.
		}
		job, replay, err = reserveSubmission(ctx, tx, requestPolicy, struct {
			Manifest partition.Manifest
			Config   []byte
			Project  string            `json:"project,omitempty"`
			Graph    *application.Plan `json:"graph,omitempty"`
		}{identity, config, approval, identityGraph})
		if err != nil || replay {
			return err
		}
		if !standalone {
			var found string
			err = tx.QueryRow(ctx, "SELECT id FROM datasets WHERE id=$1 AND state='ready' FOR UPDATE", m.DatasetID).Scan(&found)
			if errors.Is(err, pgx.ErrNoRows) {
				return ingest.ErrMissing
			}
			if err != nil {
				return err
			}
		}
		kind := ""
		if graph != nil {
			kind = graph.Kind
		}
		err = tx.QueryRow(ctx, `INSERT INTO jobs(adapter,dataset_id,operation_config,priority,max_attempts,retry_seconds,batch_checkpoints,id,min_cpu,min_ram_mib,project_sha256,workload_spec,application_kind)
 VALUES($1,nullif($2,'')::uuid,$3,$4,coalesce(nullif($5,0),3),coalesce(nullif($6,0),1),$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
			adapter, m.DatasetID, config, policy.Priority, policy.MaxAttempts, policy.RetrySeconds, batched, job, max(10, policy.MinCPU), max(64, policy.MinRAM), approval, raw, kind).Scan(&job)
		if err != nil {
			return err
		}
		ids := make([]string, len(m.Parts))
		for i, p := range m.Parts {
			ids[i] = p.ID
		}
		if _, err = tx.Exec(ctx, "INSERT INTO result_manifests VALUES ($1,$2)", job, ids); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for i, p := range m.Parts {
			if p.Size > 256<<20 {
				return workload.ErrInvalid
			}
			body, err := json.Marshal(p)
			if err != nil {
				return err
			}
			var node application.Node
			if graph != nil {
				node = graph.Nodes[i]
			}
			batch.Queue(`INSERT INTO tasks(job_id,input_key,input_manifest,input_ordinal,input_bytes,dag_parents,node_attempts)
 VALUES($1,$2,$3::jsonb,$4,$5,$6,nullif($7::int,0))`, job, p.ID, body, i, p.Size, node.Parents, node.Attempts)
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	return job, err
}

// Run the same artifact checks as download before a receipt becomes immutable.
// Graph joins can validate up to 16 bounded predecessor receipts.
func validateReceipt(ctx context.Context, tx pgx.Tx, job, task string, raw []byte) error {
	var config []byte
	var adapter, kind string
	var expected *string
	// Compare the pinned order with the actual task keys while holding the
	// parent lock. This reads metadata only, never all partition payloads.
	var matches bool
	if err := tx.QueryRow(ctx, `SELECT j.operation_config,j.adapter,j.application_kind,(SELECT input_manifest->>'expected' FROM tasks WHERE id=$2 AND cardinality(dag_parents)>0),
 EXISTS (SELECT FROM result_manifests m WHERE m.job_id=j.id
 AND m.partitions=ARRAY(SELECT t.input_key FROM tasks t WHERE t.job_id=j.id ORDER BY t.input_ordinal))
 FROM jobs j WHERE j.id=$1`, job, task).Scan(&config, &adapter, &kind, &expected, &matches); err != nil {
		return err
	}
	if kind == application.SumKind {
		total, err := application.Total(raw)
		if err != nil || expected != nil && total != *expected {
			return workload.ErrInvalid
		}
	}
	if !matches {
		return workload.ErrInvalid
	}
	if runtimeGraph(kind) {
		return validateRuntimeGraphResult(ctx, tx, job, task, kind, adapter, config, raw)
	}
	if nativejob.Supports(adapter) {
		report, err := nativejob.ParseResult(raw)
		p, approvalErr := nativejob.Parse(config)
		if err != nil || approvalErr != nil || report.Adapter != adapter ||
			(report.Run != nil) != (p.Run && *report.Compile.Exit == 0) {
			return workload.ErrInvalid
		}
		return nil
	}
	if adapter == sciencejob.Name {
		p, err := sciencejob.Parse(config)
		if err != nil {
			return workload.ErrInvalid
		}
		if _, err = p.Verify(raw); err != nil {
			return workload.ErrInvalid
		}
		return nil
	}
	if adapter == videojob.Name {
		p, err := videojob.Parse(config)
		if err != nil {
			return workload.ErrInvalid
		}
		result, err := p.Verify(raw)
		if err != nil {
			return workload.ErrInvalid
		}
		var shard *videojob.Shard
		if kind == videojob.GraphKind {
			shard, err = videoShard(ctx, tx, job, task)
			if err != nil {
				return err
			}
		}
		if !videojob.MatchesShard(result, shard) {
			return workload.ErrInvalid
		}
		if shard != nil && shard.Assembly() {
			return verifyVideoSegments(ctx, tx, job, *shard, &result)
		}
		return nil
	}
	if adapter == buildjob.Name {
		p, err := buildjob.Parse(config)
		if err != nil {
			return workload.ErrInvalid
		}
		if _, err = p.Verify(raw); err != nil {
			return workload.ErrInvalid
		}
		return nil
	}
	if adapter == javajob.Name {
		report, err := javajob.ParseResult(raw)
		if err != nil || (report.Run != nil) != (*report.Compile.Exit == 0) {
			return workload.ErrInvalid
		}
		return nil
	}
	if adapter == pythonjob.Name {
		if _, err := pythonjob.ParseResult(raw); err != nil {
			return workload.ErrInvalid
		}
		return nil
	}
	c, err := predefined.Decode(config)
	if err != nil {
		return err
	}
	return predefined.WriteArtifact(ctx, c, func(visit func(predefined.Result) error) error {
		check := func(b []byte) error {
			result, err := predefined.ParseResult(b)
			if err != nil {
				return err
			}
			return visit(result)
		}
		if c.Format() == "csv" && c.Kind != "csv.aggregate" && c.Kind != "csv.group" {
			var sibling, digest []byte
			err := tx.QueryRow(ctx, `SELECT a.structured_result,r.digest FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.job_id=$1 AND a.outcome='success' ORDER BY t.input_ordinal LIMIT 1`, job).Scan(&sibling, &digest)
			if err == nil {
				if !verified(sibling, digest) {
					return workload.ErrInvalid
				}
				if err = check(sibling); err != nil {
					return err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		return check(raw)
	}, io.Discard)
}

func verified(raw, digest []byte) bool {
	sum := sha256.Sum256(raw)
	return len(raw) > 0 && bytes.Equal(sum[:], digest)
}

func (s Store) PartitionResult(ctx context.Context, id string) ([]byte, error) {
	var result, digest []byte
	err := s.Pool.QueryRow(ctx, `SELECT a.structured_result,r.digest FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.id=$1 AND t.state='completed' AND a.structured_result IS NOT NULL`, id).Scan(&result, &digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, execution.ErrTaskMissing
	}
	if err != nil {
		return nil, err
	}
	if !verified(result, digest) {
		return nil, workload.ErrInvalid
	}
	return result, nil
}

func (s Store) OperationResults(ctx context.Context, id string) (predefined.Config, predefined.Stream, error) {
	var cfg predefined.Config
	var raw []byte
	var state execution.State
	var ids []string
	err := s.Pool.QueryRow(ctx, `SELECT operation_config,state,m.partitions FROM jobs j
 LEFT JOIN result_manifests m ON m.job_id=j.id WHERE j.id=$1`, id).Scan(&raw, &state, &ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return cfg, nil, execution.ErrMissing
	}
	if err != nil {
		return cfg, nil, err
	}
	if raw == nil || state != execution.Succeeded {
		return cfg, nil, execution.ErrTerminal
	}
	cfg, err = predefined.Decode(raw)
	if err != nil || len(ids) == 0 || len(ids) > predefined.MaxPartitions {
		return cfg, nil, workload.ErrInvalid
	}
	// Terminal execution rows are immutable. Read all committed outputs in one
	// statement snapshot and release the connection before final merging.
	return cfg, func(visit func(predefined.Result) error) error {
		rows, err := s.Pool.Query(ctx, `SELECT t.input_ordinal,t.input_key,t.input_manifest,a.structured_result,r.digest,coalesce(cardinality(t.dag_parents)>0,false)
 FROM tasks t LEFT JOIN task_attempts a ON a.id=t.attempt_id AND t.state='completed' AND a.outcome='success'
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.job_id=$1 ORDER BY t.input_ordinal`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[string]bool{}
		var first int64
		for rows.Next() {
			var join bool
			var ordinal int
			var key string
			var manifest, body, digest []byte
			if err := rows.Scan(&ordinal, &key, &manifest, &body, &digest, &join); err != nil {
				return err
			}
			var p partition.Part
			if ordinal != len(seen) || ordinal >= len(ids) || ids[ordinal] != key || seen[key] || !verified(body, digest) ||
				json.Unmarshal(manifest, &p) != nil || p.ID != key || (!join && p.First != first) {
				return workload.ErrInvalid
			}
			result, err := predefined.ParseResult(body)
			if err != nil || result.Kind != cfg.Kind || result.Metrics.RecordsIn != p.Records || result.Metrics.InputBytes != p.Size {
				return workload.ErrInvalid
			}
			// Joins consume source totals. Never count them as extra source rows.
			if join {
				var in application.Input
				if json.Unmarshal(manifest, &in) != nil || !in.Valid(key) {
					return workload.ErrInvalid
				}
				total, e := application.Total(body)
				if e != nil || total != in.Expected {
					return workload.ErrInvalid
				}
				seen[key] = true
				continue
			}
			if err := visit(result); err != nil {
				return err
			}
			seen[key] = true
			first += p.Records
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(seen) != len(ids) {
			return workload.ErrInvalid
		}
		return nil
	}, nil
}
