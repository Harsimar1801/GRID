// Package partition builds immutable, byte-exact views over managed objects.
package partition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"slices"
	"strings"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/workload"
)

const MaxPartitions = 10000

var ErrTooMany = errors.New("partition limit exceeded")

type Options struct {
	TargetBytes       int64 `json:"target_bytes"`
	MaxRecords        int64 `json:"max_records"`
	Header            bool  `json:"header"`
	CheckpointRecords int64 `json:"checkpoint_records,omitempty"`
	AdaptiveImages    bool  `json:"adaptive_images,omitempty"`
	ImageBatchLimit   int64 `json:"image_batch_limit,omitempty"`
}

type Span struct {
	FileID string `json:"file_id"`
	Offset int64  `json:"offset"`
	Length int64  `json:"length"`
}

type Part struct {
	ID           string  `json:"id"`
	First        int64   `json:"first_record"`
	Records      int64   `json:"records"`
	Size         int64   `json:"size_bytes"`
	SHA256       string  `json:"sha256"`
	Spans        []Span  `json:"spans"`
	BatchEnds    []int64 `json:"batch_ends,omitempty"`
	BatchRecords int64   `json:"batch_records,omitempty"`
	HeaderBytes  int64   `json:"header_bytes,omitempty"`
}

type Manifest struct {
	Version     int           `json:"version"`
	DatasetID   string        `json:"dataset_id"`
	Format      string        `json:"format"`
	Options     Options       `json:"options"`
	Files       []ingest.File `json:"files"`
	HeaderBytes int64         `json:"header_bytes"`
	Records     int64         `json:"records"`
	Parts       []Part        `json:"partitions"`
}

// Planner operates only on a trusted catalog snapshot. No partial manifest
// escapes when a read, parse, size check or source checksum fails.
type Planner interface {
	Plan(context.Context, workload.Source, ingest.Dataset, Options) (Manifest, error)
}

// Operation binds an adapter's accepted input formats to its result policy.
// Global operations must also implement workload.Reducer.
type Operation interface {
	workload.Operation
	PlanDataset(context.Context, workload.Source, ingest.Dataset, Options) (Manifest, error)
}

type Engine struct{}

var _ Planner = Engine{}

type builder struct {
	manifest    Manifest
	current     Part
	digest      hash.Hash
	header      []byte
	imageBuffer []byte
}

func (Engine) Plan(ctx context.Context, src workload.Source, d ingest.Dataset, opts Options) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	if opts.CheckpointRecords < 0 || opts.CheckpointRecords > 10000 || opts.TargetBytes < 1 || opts.MaxRecords < 0 || opts.Header && d.Format != "csv" || opts.AdaptiveImages && (d.Format != "images" || opts.CheckpointRecords != 1 || opts.MaxRecords < 1 || opts.MaxRecords > 4) {
		return Manifest{}, ingest.ErrInvalid
	}
	switch d.Format {
	case "csv", "jsonl", "text":
		if len(d.Files) > 1 {
			return Manifest{}, ingest.ErrInvalid
		}
	case "images":
	default:
		return Manifest{}, ingest.ErrInvalid
	}
	files := slices.Clone(d.Files)
	slices.SortFunc(files, func(a, b ingest.File) int { return strings.Compare(a.Name, b.Name) })
	b := builder{manifest: Manifest{Version: 1, DatasetID: d.ID, Format: d.Format, Files: files, Options: opts, Parts: []Part{}}, digest: sha256.New()}
	seen := make(map[string]bool)
	var total int64
	for i, f := range files {
		if f.ID == "" || seen[f.ID] || i > 0 && files[i-1].Name == f.Name || f.Size < 0 || f.Size > d.Size-total {
			return Manifest{}, ingest.ErrInvalid
		}
		seen[f.ID] = true
		total += f.Size
		if err := b.readFile(ctx, src, f); err != nil {
			return Manifest{}, err
		}
	}
	if total != d.Size {
		return Manifest{}, ingest.ErrIntegrity
	}
	if err := b.finish(); err != nil {
		return Manifest{}, err
	}
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	return b.manifest, nil
}

func (b *builder) readFile(ctx context.Context, src workload.Source, f ingest.File) error {
	r, err := src.Open(ctx, ingest.Key(b.manifest.DatasetID, f.ID))
	if err != nil {
		return err
	}
	defer r.Close()
	h := sha256.New()
	limited := &io.LimitedReader{R: r, N: f.Size + 1}
	input := io.TeeReader(limited, h)
	switch b.manifest.Format {
	case "images":
		if f.Size == 0 {
			return ingest.ErrInvalid
		}
		if b.manifest.Options.AdaptiveImages && b.current.Records > 0 && b.current.Size+f.Size > max(b.manifest.Options.TargetBytes, f.Size) {
			if err := b.finish(); err != nil {
				return err
			}
		}
		if err = b.begin(f.ID, 0); err != nil {
			return err
		}
		if b.imageBuffer == nil {
			b.imageBuffer = make([]byte, 64<<10)
		}
		_, err = io.CopyBuffer(b.digest, input, b.imageBuffer)
		b.add(f.Size, true)
	case "csv":
		err = b.csv(ctx, input, f.ID)
	default:
		err = b.lines(ctx, input, f.ID)
	}
	if err != nil {
		return err
	}
	if limited.N != 1 || hex.EncodeToString(h.Sum(nil)) != f.Hash {
		return ingest.ErrIntegrity
	}
	return nil
}

// Split before starting the next record, never in the middle of a record.
// Delay finalization so trailing CSV blank lines stay with the last row.
func (b *builder) begin(file string, offset int64) error {
	o := b.manifest.Options
	if b.current.Records > 0 && (b.current.Size-b.manifest.HeaderBytes >= o.TargetBytes || o.MaxRecords > 0 && b.current.Records >= o.MaxRecords) {
		if err := b.finish(); err != nil {
			return err
		}
	}
	if b.current.Records == 0 {
		b.current.First = b.manifest.Records
		if len(b.header) > 0 {
			b.digest.Write(b.header)
			b.current.Spans = append(b.current.Spans, Span{FileID: file, Length: b.manifest.HeaderBytes})
			b.current.Size = b.manifest.HeaderBytes
		}
	}
	// Only record a cut when another logical record actually starts.
	// Trailing blank CSV lines remain in the final batch.
	if o.CheckpointRecords > 0 && (b.manifest.Format != "images" || o.AdaptiveImages) && b.current.Records > 0 &&
		b.current.Records%o.CheckpointRecords == 0 {
		if len(b.current.BatchEnds) >= 63 {
			return ErrTooMany
		}
		b.current.BatchEnds = append(b.current.BatchEnds, b.current.Size)
	}
	if b.current.Records == 0 || b.manifest.Format == "images" {
		b.current.Spans = append(b.current.Spans, Span{FileID: file, Offset: offset})
	}
	return nil
}

func (b *builder) add(size int64, record bool) {
	b.current.Spans[len(b.current.Spans)-1].Length += size
	b.current.Size += size
	if record {
		b.current.Records++
		b.manifest.Records++
	}
}

func (b *builder) finish() error {
	if b.current.Records == 0 {
		return nil
	}
	if len(b.manifest.Parts) >= MaxPartitions {
		return ErrTooMany
	}
	if len(b.current.BatchEnds) > 0 {
		b.current.BatchEnds = append(b.current.BatchEnds, b.current.Size)
		b.current.BatchRecords = b.manifest.Options.CheckpointRecords
		b.current.HeaderBytes = b.manifest.HeaderBytes
	}
	b.current.SHA256 = hex.EncodeToString(b.digest.Sum(nil))
	identity := struct {
		Version         int
		Dataset, Format string
		Options         Options
		Part            Part
	}{b.manifest.Version, b.manifest.DatasetID, b.manifest.Format, b.manifest.Options, b.current}
	encoded, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	id := sha256.Sum256(encoded)
	b.current.ID = hex.EncodeToString(id[:])
	b.manifest.Parts = append(b.manifest.Parts, b.current)
	b.current = Part{}
	b.digest.Reset()
	return nil
}
