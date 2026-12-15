package checkpoint

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"time"

	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/predefined"
)

const Version = 1
const MaxBatches = 64

type Plan struct {
	Ends        []int64
	HeaderBytes int64
	Completed   int
}

type Batch struct {
	Version int
	Ordinal int
	Output  []byte
}

// Manifest binds a cumulative partial output to the pinned operation,
// input and exact completed boundary. A generation has no parent dependency.
type Manifest struct {
	Version         int      `json:"version"`
	Task            string   `json:"task"`
	Attempt         string   `json:"attempt"`
	Partition       string   `json:"partition"`
	InputSHA256     string   `json:"input_sha256"`
	OperationSHA256 [32]byte `json:"operation_sha256"`
	Batches         int      `json:"completed_batches"`
	Records         int64    `json:"completed_records"`
	Offset          int64    `json:"input_offset"`
	LastBatchSHA256 [32]byte `json:"batch_sha256"`
	OutputSHA256    [32]byte `json:"output_sha256"`
	OutputBytes     int      `json:"output_bytes"`
	OutputRecords   int64    `json:"output_records"`
}

type Snapshot struct {
	Manifest
	Output    []byte
	Published time.Time // Database observation, outside the checksummed manifest.
}

func ValidPlan(p partition.Part) bool {
	if len(p.BatchEnds) < 2 || len(p.BatchEnds) > MaxBatches || p.HeaderBytes < 0 || p.BatchRecords <= 0 || p.BatchRecords > 10000 || p.Records <= 0 || p.Records > 10000 ||
		(p.Records-1)/p.BatchRecords+1 != int64(len(p.BatchEnds)) || p.SHA256 == "" {
		return false
	}
	last := p.HeaderBytes
	for _, end := range p.BatchEnds {
		if end <= last {
			return false
		}
		last = end
	}
	return last == p.Size
}

func (b Batch) ValidFor(c predefined.Config, p partition.Part) bool {
	if b.Version != Version || !ValidPlan(p) || b.Ordinal < 1 || b.Ordinal > len(p.BatchEnds) {
		return false
	}
	offset := p.HeaderBytes
	if b.Ordinal > 1 {
		offset = p.BatchEnds[b.Ordinal-2]
	}
	r, err := predefined.ParseResult(b.Output)
	return err == nil && r.Kind == c.Kind && r.Metrics.InputBytes == p.HeaderBytes+p.BatchEnds[b.Ordinal-1]-offset &&
		r.Metrics.RecordsIn == min(p.BatchRecords, p.Records-int64(b.Ordinal-1)*p.BatchRecords)
}

func NewSnapshot(task, attempt string, p partition.Part, config []byte, b Batch, output []byte) (Snapshot, error) {
	r, err := predefined.ParseResult(output)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Manifest: Manifest{
		Version: Version, Task: task, Attempt: attempt, Partition: p.ID, InputSHA256: p.SHA256, OperationSHA256: sha256.Sum256(config),
		Batches: b.Ordinal, Records: r.Metrics.RecordsIn, Offset: r.Metrics.InputBytes,
		LastBatchSHA256: sha256.Sum256(b.Output), OutputSHA256: sha256.Sum256(output), OutputBytes: len(output), OutputRecords: r.Metrics.RecordsOut,
	}, Output: output}, nil
}

func (s Snapshot) Encode() ([]byte, []byte) {
	raw, _ := json.Marshal(s.Manifest)
	sum := sha256.Sum256(raw)
	return raw, sum[:]
}

func (s Snapshot) Valid(task, attempt string, p partition.Part, config []byte) bool {
	if !ValidPlan(p) || s.Version != Version || s.Task != task || s.Attempt != attempt || s.Partition != p.ID ||
		s.InputSHA256 != p.SHA256 || s.OperationSHA256 != sha256.Sum256(config) || s.Batches < 1 || s.Batches >= len(p.BatchEnds) ||
		s.Records != int64(s.Batches)*p.BatchRecords || s.Offset != p.BatchEnds[s.Batches-1] ||
		s.OutputBytes != len(s.Output) || s.OutputSHA256 != sha256.Sum256(s.Output) {
		return false
	}
	c, err := predefined.Decode(config)
	if err != nil {
		return false
	}
	r, err := predefined.ParseResult(s.Output)
	return err == nil && r.Kind == c.Kind && r.Metrics.RecordsIn == s.Records && r.Metrics.InputBytes == s.Offset && r.Metrics.RecordsOut == s.OutputRecords
}

func Decode(raw, digest, output []byte) (Snapshot, bool) {
	s := Snapshot{Output: output}
	sum := sha256.Sum256(raw)
	if !bytes.Equal(sum[:], digest) || json.Unmarshal(raw, &s.Manifest) != nil {
		return Snapshot{}, false
	}
	return s, true
}

// Progress is the operator projection of the latest verified partial output.
// Completed task results have their own immutable receipt.
type Progress struct {
	Version          int    `json:"version"`
	CompletedBatches int    `json:"completed_batches"`
	CompletedRecords int64  `json:"completed_records"`
	InputOffset      int64  `json:"input_offset"`
	OutputBytes      int    `json:"output_bytes"`
	OutputRecords    int64  `json:"output_records"`
	OutputSHA256     string `json:"output_sha256"`
	Checksum         string `json:"checkpoint_sha256"`
}
