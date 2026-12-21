package predefined

import (
	"context"
	"encoding/json"
	"io"

	"grid.local/grid/internal/workload"
)

// MergeBatch combines a verified prefix and one new sandbox output. The result
// remains a partition envelope, with repeated CSV header bytes counted once.
func MergeBatch(ctx context.Context, c Config, prefix, batch []byte, header int64) ([]byte, error) {
	if c.Validate() != nil {
		return nil, workload.ErrInvalid
	}
	parts := [][]byte{batch}
	if len(prefix) > 0 {
		parts = [][]byte{prefix, batch}
	}
	var records []Result
	for _, raw := range parts {
		r, err := ParseResult(raw)
		if err != nil || r.Kind != c.Kind {
			return nil, workload.ErrInvalid
		}
		records = append(records, r)
	}
	stream := func(visit func(Result) error) error {
		for _, r := range records {
			if err := visit(r); err != nil {
				return err
			}
		}
		return nil
	}
	if c.Format() == "images" {
		return mergeImages(c, records)
	}
	var data any
	var m Metrics
	var err error
	if c.Aggregation() == workload.Global {
		var b limitedBuffer
		m, err = aggregate(ctx, c, stream, &b, true)
		data = json.RawMessage(b.Bytes())
	} else {
		// Validate headers, row widths and counts via the artifact writer.
		m, err = aggregate(ctx, c, stream, io.Discard, false)
		if err == nil {
			switch c.Format() {
			case "csv":
				var table Table
				for _, r := range records {
					var t Table
					if err := json.Unmarshal(r.Data, &t); err != nil {
						return nil, err
					}
					if table.Header == nil {
						table = t
					} else {
						table.Rows = append(table.Rows, t.Rows...)
					}
				}
				data = table
			case "jsonl":
				rows := []json.RawMessage{}
				for _, r := range records {
					var local []json.RawMessage
					if err := json.Unmarshal(r.Data, &local); err != nil {
						return nil, err
					}
					rows = append(rows, local...)
				}
				data = rows
			default:
				return nil, workload.ErrInvalid
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(prefix) > 0 {
		m.InputBytes -= header
	}
	return encode(c, "partition", m, data, MaxResult)
}
