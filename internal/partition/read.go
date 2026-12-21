package partition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math"

	"grid.local/grid/internal/ingest"
)

type RangeSource interface {
	OpenRange(context.Context, string, int64, int64) (io.ReadCloser, error)
}

type Input struct {
	Job         string
	Application string
	Join        bool
	Adapter     string
	Approval    string
	Key         string
	DatasetID   string
	Manifest    []byte
}

// Stream writes a trusted plan in span order. Commit the output only on
// success. Image boundaries are the individual span lengths.
func (p Part) Stream(ctx context.Context, src RangeSource, datasetID string, dst io.Writer) error {
	h := sha256.New()
	out := io.MultiWriter(dst, h)
	var total int64
	for i := 0; i < len(p.Spans); i++ {
		span := p.Spans[i]
		if err := ctx.Err(); err != nil {
			return err
		}
		if span.Length <= 0 || span.Length > p.Size-total || span.Offset < 0 ||
			span.Length > math.MaxInt64-span.Offset {
			return ingest.ErrInvalid
		}
		// The first CSV body span may follow its header immediately. Fetch
		// adjacent bytes in one request without changing manifest identities
		// or widening a range across another partition's bytes.
		for i+1 < len(p.Spans) {
			next := p.Spans[i+1]
			if next.FileID != span.FileID || next.Offset != span.Offset+span.Length ||
				next.Length <= 0 || next.Length > p.Size-total-span.Length ||
				next.Length > math.MaxInt64-next.Offset {
				break
			}
			span.Length += next.Length
			i++
		}
		r, err := src.OpenRange(ctx, ingest.Key(datasetID, span.FileID), span.Offset, span.Length)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(r, span.Length))
		// Probe for an overlong response privately. The next byte belongs
		// outside this span and must never reach the destination.
		if err == nil && n == span.Length {
			var extra [1]byte
			if _, tailErr := io.ReadFull(r, extra[:]); tailErr != io.EOF {
				err = ingest.ErrIntegrity
			}
		}
		closeErr := r.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if n != span.Length {
			return ingest.ErrIntegrity
		}
		total += n
	}
	if total != p.Size || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return ingest.ErrIntegrity
	}
	return nil
}
