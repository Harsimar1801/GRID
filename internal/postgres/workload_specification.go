package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/catalog"
	"grid.local/grid/internal/workload/sciencejob"
)

// Pre-030 runtime jobs have an immutable nominal budget but no explicit
// side-effect declaration. Never infer permission from that old default.
const attemptLimit = `(CASE WHEN j.project_sha256='' OR j.adapter='grid.cpu.v1'
 OR (j.workload_spec->'retry'->'side_effect_free')::text='true' THEN j.max_attempts ELSE 1 END)`

func recoveryClass(s workload.Specification) string {
	if s.Retry.MaxAttempts <= 1 || s.Category != workload.DatasetProcessing && !s.Retry.SideEffectFree {
		return workload.NonRestartable
	}
	switch s.Category {
	case workload.SoftwareBuild:
		return workload.StageResumable
	case workload.DatasetProcessing:
		if s.Recovery.BatchCheckpoints {
			return workload.ApplicationCheckpointable
		}
	case workload.ScientificComputing:
		if a, err := sciencejob.Parse(s.Execution.Operation); err == nil && a.Checkpointable() {
			return workload.ApplicationCheckpointable
		}
	}
	return workload.Restartable
}

func specification(adapter, datasetID, projectID string, keys []string, cfg workload.ExecutionConfig, policy execution.Policy, batched bool) (workload.Specification, error) {
	d, ok := catalog.ForExecution(adapter)
	if !ok {
		return workload.Specification{}, workload.ErrUnsupported
	}
	inputs := make([]workload.InputArtifact, 0, max(1, len(keys)))
	if datasetID != "" {
		inputs = append(inputs, workload.InputArtifact{Kind: d.InputKind, Ref: datasetID})
	} else {
		for _, key := range keys {
			inputs = append(inputs, workload.InputArtifact{Kind: d.InputKind, Ref: key})
		}
	}
	attempts, delay := policy.MaxAttempts, policy.RetrySeconds
	if attempts == 0 {
		attempts = 3
	}
	if delay == 0 {
		delay = 1
	}
	s := workload.Specification{
		Version: workload.SpecificationVersion, Category: d.Category,
		Runtime: workload.RuntimeRequirements{Adapter: d.Adapter, ProjectSHA256: projectID,
			Compatibility: workload.RuntimeCompatibility{Environment: d.Environment}},
		Resources: workload.Resources{MinCPUPercent: max(10, policy.MinCPU), MinRAMMiB: max(64, policy.MinRAM)},
		Inputs:    inputs, Execution: cfg, Outputs: []workload.OutputArtifact{{Kind: d.OutputKind}},
		Timeout: workload.TimeoutPolicy{Mode: workload.WorkerLeaseTimeout},
		Retry:   workload.RetryPolicy{MaxAttempts: attempts, BaseDelaySeconds: delay, SideEffectFree: policy.SideEffectFree}, Priority: policy.Priority,
		Recovery: &workload.RecoveryCapabilities{Mode: workload.PartitionRetry, BatchCheckpoints: batched},
	}
	s.Recovery.Class = recoveryClass(s)
	if s.Category != workload.DatasetProcessing {
		s.Recovery.Mode = s.Recovery.Class
	}
	return s, nil
}

func (s Store) WorkloadSpecification(ctx context.Context, id string) (workload.Specification, error) {
	var raw, operation []byte
	var adapter, datasetID, projectID string
	var policy execution.Policy
	var batched bool
	var spec workload.Specification
	err := s.Pool.QueryRow(ctx, `SELECT workload_spec,adapter,coalesce(dataset_id::text,''),project_sha256,operation_config,
 priority,`+attemptLimit+`,retry_seconds,min_cpu,min_ram_mib,batch_checkpoints FROM jobs j WHERE id=$1`, id).
		Scan(&raw, &adapter, &datasetID, &projectID, &operation, &policy.Priority, &policy.MaxAttempts, &policy.RetrySeconds, &policy.MinCPU, &policy.MinRAM, &batched)
	if errors.Is(err, pgx.ErrNoRows) {
		return spec, execution.ErrMissing
	}
	if err != nil {
		return spec, err
	}
	if raw != nil {
		err = json.Unmarshal(raw, &spec)
		if err == nil && spec.Recovery != nil {
			spec.Retry.MaxAttempts = policy.MaxAttempts
			spec.Recovery.Class = recoveryClass(spec)
			if spec.Category != workload.DatasetProcessing {
				spec.Recovery.Mode = spec.Recovery.Class
			}
		}
		return spec, err
	}
	var keys []string
	if datasetID == "" {
		if err = s.Pool.QueryRow(ctx, "SELECT ARRAY(SELECT input_key FROM tasks WHERE job_id=$1 ORDER BY input_key,id)", id).Scan(&keys); err != nil {
			return spec, err
		}
	}
	return specification(adapter, datasetID, projectID, keys, workload.ExecutionConfig{Operation: operation}, policy, batched)
}
