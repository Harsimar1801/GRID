// Package execution defines the durable orchestration vocabulary.
package execution

import (
	"encoding/json"
	"errors"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/videojob"
)

var (
	ErrWorkerMissing = errors.New("worker not found")
	ErrIdempotency   = errors.New("idempotency key already used with different parameters")
	ErrCredential    = errors.New("worker credential rejected")
	ErrStale         = errors.New("lease expired or superseded")
	ErrMissing       = errors.New("job not found")
	ErrTerminal      = errors.New("job already finished")
	ErrSession       = errors.New("inactive worker registration or mismatched limits")
	ErrTaskMissing   = errors.New("task not found")
	ErrTaskTerminal  = errors.New("task already finished")
)

type State string

const (
	Queued       State = "queued"
	Running      State = "running"
	Succeeded    State = "succeeded"
	Failed       State = "failed"
	Cancelled    State = "cancelled"
	Pending      State = "pending"
	Leased       State = "leased"
	Checkpointed State = "checkpointed"
	Completed    State = "completed"
	Retrying     State = "retrying"
)

func CanTransition(from, to State, task bool) bool {
	if task {
		switch from {
		case Pending, Retrying:
			return to == Leased || to == Cancelled || to == Failed
		case Leased, Running:
			return from == Leased && to == Running || to == Checkpointed || to == Completed || to == Retrying || to == Failed || to == Cancelled
		case Checkpointed:
			return to == Completed
		}
		return false
	}
	switch from {
	case Queued:
		return to == Running || to == Cancelled
	case Running:
		return to == Succeeded || to == Failed || to == Cancelled
	}
	return false
}

type NodePosition struct{ Ordinal, Sources int }

type Lease struct {
	ApplicationNode       *NodePosition
	VideoShard            *videojob.Shard
	Simulation            *checkpoint.Simulation
	ProjectSHA256         string
	TaskID, ID, AttemptID string
	FencingToken          uint32
	Partition             workload.Partition
	BatchPlan             *checkpoint.Plan
	Redistributed         bool
	RetryAvailable        bool
}

type Job struct {
	ID         string `json:"id"`
	State      State  `json:"state"`
	Partitions int32  `json:"partitions"`
	Completed  int32  `json:"completed"`
	Lines      int64  `json:"lines"`
}

type Task struct {
	RuntimeStages      json.RawMessage `json:"runtime_stages,omitempty"`
	VideoPercent       *int            `json:"video_percent,omitempty"`
	SchedulingDecision json.RawMessage `json:"scheduling_decision,omitempty"`
	AttemptID          *string         `json:"attempt_id"`
	RetryAt            *time.Time      `json:"retry_at"`
	Priority           int             `json:"priority"`
	MaxAttempts        int             `json:"max_attempts"`
	RetrySeconds       int             `json:"retry_seconds"`
	ID                 string          `json:"id"`
	JobID              string          `json:"job_id"`
	State              State           `json:"state"`
	Attempts           int             `json:"attempts"`
	WorkerID           *string         `json:"worker_id"`
	ExpiresAt          *time.Time      `json:"expires_at"`
	Lines              *int64          `json:"lines"`
}

type Policy struct {
	SideEffectFree bool   `json:"side_effect_free,omitempty"`
	MinCPU         int    `json:"min_cpu,omitempty"`
	MinRAM         int    `json:"min_ram_mib,omitempty"`
	IdempotencyKey string `json:"-"`
	Priority       int32  `json:"priority"`
	MaxAttempts    int32  `json:"max_attempts"`
	RetrySeconds   int32  `json:"retry_seconds"`
}

func (p Policy) Valid() bool {
	switch p.MinCPU {
	case 0, 10, 50, 100:
	default:
		return false
	}
	switch p.MinRAM {
	case 0, 64, 128, 256, 512, 1024, 2048, 4096:
	default:
		return false
	}
	if len(p.IdempotencyKey) > 128 {
		return false
	}
	for _, c := range p.IdempotencyKey {
		if c < 33 || c > 126 {
			return false
		}
	}
	return p.Priority >= 0 && p.Priority <= 100 && p.MaxAttempts >= 0 && p.MaxAttempts <= 10 && p.RetrySeconds >= 0 && p.RetrySeconds <= 3600
}

type Cluster struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

type Worker struct {
	ID                  string          `json:"id"`
	CPU                 *int            `json:"cpu_slots"`
	Memory              *int            `json:"memory_mib"`
	RegisteredAt        time.Time       `json:"registered_at"`
	LastSeen            time.Time       `json:"last_seen"`
	LeftAt              *time.Time      `json:"unregistered_at"`
	HardwareProfile     json.RawMessage `json:"hardware_profile"`
	TelemetryReceivedAt *time.Time      `json:"telemetry_received_at"`
	HeartbeatAt         *time.Time      `json:"heartbeat_at"`
	Health              Health          `json:"health"`
	HealthReason        string          `json:"health_reason"`
	MissedHeartbeats    int64           `json:"missed_heartbeats"`
	TelemetryExpired    bool            `json:"telemetry_expired"`
	Draining            bool            `json:"draining"`
	Overloaded          bool            `json:"overloaded"`
}
