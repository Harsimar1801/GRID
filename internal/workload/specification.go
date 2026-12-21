package workload

import "encoding/json"

const SpecificationVersion = 1

type Category string

const (
	DatasetProcessing   Category = "dataset"
	Python              Category = "python"
	CCPP                Category = "c-cpp"
	Java                Category = "java"
	SoftwareBuild       Category = "software-build"
	VideoProcessing     Category = "video"
	ScientificComputing Category = "scientific"
	Rendering           Category = "render"
)

func Categories() []Category {
	return []Category{DatasetProcessing, Python, CCPP, Java, SoftwareBuild, VideoProcessing, ScientificComputing, Rendering}
}

type AdapterVersion struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}

type RuntimeRequirements struct {
	Adapter       AdapterVersion       `json:"adapter"`
	ProjectSHA256 string               `json:"project_sha256,omitempty"`
	Compatibility RuntimeCompatibility `json:"compatibility"`
}

type RuntimeCompatibility struct {
	Environment string `json:"environment,omitempty"`
}

const LinuxContainer = "linux-container"

type Resources struct {
	MinCPUPercent int `json:"min_cpu_percent"`
	MinRAMMiB     int `json:"min_ram_mib"`
}

type InputArtifact struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

const (
	ManagedDataset = "dataset"
	DatasetObject  = "dataset-object"
	JobArtifact    = "job-artifact"
	LineCount      = "line-count"
)

type OutputArtifact struct {
	Kind string `json:"kind"`
}

type ExecutionConfig struct {
	Operation         json.RawMessage `json:"operation,omitempty"`
	MaxRecords        int64           `json:"max_records,omitempty"`
	CheckpointRecords *int64          `json:"checkpoint_records,omitempty"`
	PartitionProfile  string          `json:"partition_profile,omitempty"`
}

type RetryPolicy struct {
	MaxAttempts      int32 `json:"max_attempts"`
	BaseDelaySeconds int32 `json:"base_delay_seconds"`
	SideEffectFree   bool  `json:"side_effect_free,omitempty"`
}

type TimeoutPolicy struct {
	Mode string `json:"mode,omitempty"`
}

const WorkerLeaseTimeout = "worker-lease"

type Permissions struct {
	Network        bool `json:"network"`
	HostFilesystem bool `json:"host_filesystem"`
}

type RecoveryCapabilities struct {
	Class            string `json:"class,omitempty"`
	Mode             string `json:"mode,omitempty"`
	BatchCheckpoints bool   `json:"batch_checkpoints"`
}

const (
	PartitionRetry            = "partition-retry"
	Restartable               = "restartable"
	StageResumable            = "stage-resumable"
	ApplicationCheckpointable = "application-checkpointable"
	NonRestartable            = "non-restartable"
)

// Specification describes an admitted job or a versioned submission. On submit,
// recovery is derived from the planned partitions. Artifacts are logical GRID
// references. Their permissions come from the local adapter and existing leases.
type Specification struct {
	Version     int                   `json:"version"`
	Category    Category              `json:"category"`
	Runtime     RuntimeRequirements   `json:"runtime"`
	Resources   Resources             `json:"resources"`
	Inputs      []InputArtifact       `json:"inputs"`
	Execution   ExecutionConfig       `json:"execution"`
	Outputs     []OutputArtifact      `json:"outputs"`
	Timeout     TimeoutPolicy         `json:"timeout"`
	Retry       RetryPolicy           `json:"retry"`
	Priority    int32                 `json:"priority"`
	Recovery    *RecoveryCapabilities `json:"recovery,omitempty"`
	Permissions Permissions           `json:"permissions"`
}
