package predefined

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math/big"
	"os"
	"strings"

	"grid.local/grid/internal/workload"
)

// Stream delivers validated envelopes in pinned manifest order.
type Stream func(func(Result) error) error

func (c Config) Extension() string {
	switch {
	case c.Format() == "images":
		return "zip"
	case c.Kind == "csv.sort" || c.Aggregation() == workload.Independent:
		return c.Format()
	default:
		return "json"
	}
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > MaxGlobal-b.Len() {
		return 0, workload.ErrInvalid
	}
	return b.Buffer.Write(p)
}

func GlobalResult(ctx context.Context, c Config, parts Stream) ([]byte, error) {
	if c.Aggregation() != workload.Global {
		return nil, workload.ErrInvalid
	}
	var data limitedBuffer
	m, err := aggregate(ctx, c, parts, &data, true)
	if err != nil {
		return nil, err
	}
	return encode(c, "global", m, json.RawMessage(data.Bytes()), MaxGlobal)
}

func Reduce(c Config, parts [][]byte) ([]byte, error) {
	return GlobalResult(context.Background(), c, func(visit func(Result) error) error {
		for _, raw := range parts {
			r, err := ParseResult(raw)
			if err != nil {
				return err
			}
			if err = visit(r); err != nil {
				return err
			}
		}
		return nil
	})
}

// WriteArtifact writes to private staging. The caller must discard all
// bytes on error, including failures detected at the end of the stream.
func WriteArtifact(ctx context.Context, c Config, parts Stream, dst io.Writer) error {
	_, err := aggregate(ctx, c, parts, dst, false)
	return err
}

func aggregate(ctx context.Context, c Config, parts Stream, dst io.Writer, envelope bool) (Metrics, error) {
	var m Metrics
	if c.Validate() != nil {
		return m, workload.ErrInvalid
	}
	out := bufio.NewWriterSize(dst, 64<<10)
	table := csv.NewWriter(out)

	var archive *zip.Writer
	if c.Format() == "images" {
		archive = zip.NewWriter(dst)
	}
	runs := runs{cfg: c}
	switch c.Kind {
	case "csv.sort", "text.words", "csv.group":
		f, err := os.CreateTemp("", "grid-runs-*")
		if err != nil {
			return m, err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		runs.file = f
	}
	var summary Summary
	var stats Statistics
	var validation Validation
	var count int
	err := parts(func(r Result) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if bytes.Equal(r.Data, []byte("null")) || count > MaxPartitions || r.Kind != c.Kind || r.Scope != "partition" {
			return workload.ErrInvalid
		}
		m.InputBytes += r.Metrics.InputBytes
		m.RecordsIn += r.Metrics.RecordsIn
		m.ElapsedMicros += r.Metrics.ElapsedMicros
		n := r.Metrics.RecordsOut
		if runs.file == nil && c.Aggregation() == workload.Global && n != 1 {
			return workload.ErrInvalid
		}
		switch c.Kind {
		case "csv.aggregate":
			var local Summary
			if strict(r.Data, &local) != nil || local.Count != r.Metrics.RecordsIn {
				return workload.ErrInvalid
			}
			return merge(&summary, local)
		case "text.lines":
			var lines int64
			if strict(r.Data, &lines) != nil || lines != r.Metrics.RecordsIn {
				return workload.ErrInvalid
			}
		case "text.stats":
			var local Statistics
			if strict(r.Data, &local) != nil || local.Bytes != r.Metrics.InputBytes || local.Lines != r.Metrics.RecordsIn ||
				local.Words < 0 || local.Runes < local.Words || local.Runes > local.Bytes {
				return workload.ErrInvalid
			}
			stats.Lines += local.Lines
			stats.Bytes += local.Bytes
			stats.Runes += local.Runes
			stats.Words += local.Words
		case "jsonl.validate":
			var local Validation
			if strict(r.Data, &local) != nil || local.Valid < 0 || local.Valid > r.Metrics.RecordsIn || local.Invalid != r.Metrics.RecordsIn-local.Valid {
				return workload.ErrInvalid
			}
			validation.Valid += local.Valid
			validation.Invalid += local.Invalid
		case "csv.group", "text.words":
			return runs.add(r, nil)
		default:
			if n > r.Metrics.RecordsIn || n != r.Metrics.RecordsIn && !strings.HasSuffix(c.Kind, ".filter") {
				return workload.ErrInvalid
			}
			switch c.Format() {
			case "csv":
				if err := runs.acceptTable(r, out, table, envelope); err != nil {
					return err
				}
				if c.Kind == "csv.sort" {
					return nil
				}
			case "jsonl":
				if err := writeJSONLines(out, c, r); err != nil {
					return err
				}
			case "images":
				images, err := imageResults(r)
				if err != nil {
					return err
				}
				for i, img := range images {
					if err := writeImage(archive, c, int(m.RecordsOut)+i+1, img); err != nil {
						return err
					}
				}
			}
			m.RecordsOut += n
		}
		return nil
	})
	if err != nil {
		return m, err
	}
	if count == 0 {
		return m, workload.ErrInvalid
	}
	if archive != nil {
		return m, archive.Close()
	}
	if runs.file != nil {
		switch c.Kind {
		case "csv.sort":
			if envelope {
				h, _ := json.Marshal(runs.header)
				fmt.Fprintf(out, "{\"header\":%s,\"rows\":[", h)
			}
		case "csv.group":
			out.WriteByte('[')
		case "text.words":
			out.WriteByte('{')
		}
		err = runs.mergeAll(ctx, func(e entry) error {
			m.RecordsOut++
			if c.Kind == "csv.sort" && !envelope {
				return writeRow(out, table, e.Row)
			}
			if m.RecordsOut > 1 {
				out.WriteByte(',')
			}
			switch c.Kind {
			case "text.words":
				key, _ := json.Marshal(e.Word)
				_, err := fmt.Fprintf(out, "%s:%d", key, e.Count)
				return err
			case "csv.group":
				return json.NewEncoder(out).Encode(e.Group)
			default:
				return json.NewEncoder(out).Encode(e.Row)
			}
		})
		if err != nil {
			return m, err
		}
		switch c.Kind {
		case "csv.sort":
			if envelope {
				out.WriteString("]}")
			}
		case "csv.group":
			out.WriteByte(']')
		case "text.words":
			out.WriteByte('}')
		}
	} else if c.Aggregation() == workload.Global {
		m.RecordsOut = 1
		var data any
		switch c.Kind {
		case "text.lines":
			data = m.RecordsIn
		case "text.stats":
			data = stats
		case "jsonl.validate":
			data = validation
		case "csv.aggregate":
			finishSummary(&summary)
			data = summary
		}
		if err := json.NewEncoder(out).Encode(data); err != nil {
			return m, err
		}
	}
	table.Flush()
	if err := table.Error(); err != nil {
		return m, err
	}
	return m, out.Flush()
}

// encoding/csv emits a blank line for a lone empty field, which readers skip.
func writeRow(out *bufio.Writer, w *csv.Writer, row []string) error {
	if len(row) == 1 && row[0] == "" {
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
		_, err := out.WriteString("\"\"\n")
		return err
	}
	return w.Write(row)
}

func merge(dst *Summary, s Summary) error {
	if s.Count < 0 || s.Count > 256<<20 {
		return workload.ErrInvalid
	}
	if s.Count == 0 {
		if s.Sum != "0" || s.Min != "" || s.Max != "" || s.Mean != "" {
			return workload.ErrInvalid
		}
		return nil
	}
	parse := func(value string) (*big.Rat, bool) {
		if len(value) > 512 || strings.ContainsAny(value, "eEpP") {
			return nil, false
		}
		return new(big.Rat).SetString(value)
	}
	sum, a := parse(s.Sum)
	lo, b := parse(s.Min)
	hi, c := parse(s.Max)
	if !a || !b || !c || s.Mean != new(big.Rat).Quo(sum, big.NewRat(s.Count, 1)).RatString() || lo.Cmp(hi) > 0 || new(big.Rat).Mul(lo, big.NewRat(s.Count, 1)).Cmp(sum) > 0 || new(big.Rat).Mul(hi, big.NewRat(s.Count, 1)).Cmp(sum) < 0 {
		return workload.ErrInvalid
	}
	addSummary(dst, s.Count, sum, lo, hi)
	return nil
}

// All table partitions must agree on one header, even when a filter
// produces zero rows. Sorted rows are deferred to the external merge.
func (r *runs) acceptTable(part Result, out *bufio.Writer, table *csv.Writer, envelope bool) error {
	c := r.cfg
	var t Table
	if strict(part.Data, &t) != nil || len(t.Header) == 0 || t.Rows == nil || int64(len(t.Rows)) != part.Metrics.RecordsOut {
		return workload.ErrInvalid
	}
	if r.header == nil {
		seen := map[string]bool{}
		for _, name := range t.Header {
			if !field(name) || seen[name] {
				return workload.ErrInvalid
			}
			seen[name] = true
		}
		// Filters and edits preserve the configured columns, even when
		// filtering produces an empty table.
		if c.Filter != nil && !seen[c.Filter.Field] {
			return workload.ErrInvalid
		}
		for _, edit := range c.CSVEdits {
			if !seen[edit.Column] {
				return workload.ErrInvalid
			}
		}
		r.header = t.Header
		if c.Kind == "csv.select" && !equalHeader(r.header, c.Fields) {
			return workload.ErrInvalid
		}
		if c.Sort != nil {
			r.col = column(r.header, c.Sort.Column)
			if r.col < 0 {
				return workload.ErrInvalid
			}
		}
		if !envelope {
			if err := table.Write(r.header); err != nil {
				return err
			}
		}
	}
	if !equalHeader(r.header, t.Header) {
		return workload.ErrInvalid
	}
	for _, row := range t.Rows {
		if len(row) != len(r.header) {
			return workload.ErrInvalid
		}
		if c.Kind != "csv.sort" {
			if err := writeRow(out, table, row); err != nil {
				return err
			}
		}
	}
	if c.Kind == "csv.sort" {
		return r.add(part, t.Rows)
	}

	return nil
}

func writeJSONLines(out io.Writer, c Config, r Result) error {
	var records []json.RawMessage
	if strict(r.Data, &records) != nil || records == nil || int64(len(records)) != r.Metrics.RecordsOut {
		return workload.ErrInvalid
	}
	enc := json.NewEncoder(out)
	for _, row := range records {
		if kind(row) != "object" {
			return workload.ErrInvalid
		}
		if c.Kind == "jsonl.extract" {
			var obj map[string]json.RawMessage
			if json.Unmarshal(row, &obj) != nil {
				return workload.ErrInvalid
			}
			for field := range obj {
				if column(c.Fields, field) < 0 {
					return workload.ErrInvalid
				}
			}
		}
		if err := enc.Encode(row); err != nil {
			return err
		}
	}

	return nil
}

func writeImage(archive *zip.Writer, c Config, count int, img ImageResult) error {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(img.Content))
	if err != nil || format != img.Format || cfg.Width != img.Width || cfg.Height != img.Height || cfg.Height <= 0 || cfg.Width > (2048*2048)/cfg.Height {
		return workload.ErrInvalid
	}
	if c.Kind == "image.compress" && format != "jpeg" || c.Image != nil && c.Image.Format != "" && c.Image.Format != format ||
		c.Kind == "image.resize" && (c.Image.Width != cfg.Width || c.Image.Height != cfg.Height) {
		return workload.ErrInvalid
	}
	if _, _, err = image.Decode(bytes.NewReader(img.Content)); err != nil {
		return workload.ErrInvalid
	}
	w, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%06d.%s", count, format), Method: zip.Store})
	if err != nil {
		return err
	}
	if _, err = w.Write(img.Content); err != nil {
		return err
	}
	return nil
}
