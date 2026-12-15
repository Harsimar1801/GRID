package partition

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"unicode/utf8"

	"grid.local/grid/internal/ingest"
)

func (b *builder) csv(ctx context.Context, src io.Reader, file string) error {
	// InputOffset excludes read-ahead. Keep original bytes so escaped quotes,
	// CRLF and embedded newlines survive without re-encoding.
	var pending bytes.Buffer
	budget := &io.LimitedReader{R: io.TeeReader(src, &pending), N: ingest.RecordLimit}
	parser := csv.NewReader(budget)
	parser.ReuseRecord = true
	var offset int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := parser.Read()
		if budget.N == 0 || err != nil && err != io.EOF {
			return ingest.ErrInvalid
		}
		budget.N = ingest.RecordLimit
		end := parser.InputOffset()
		raw := pending.Next(int(end - offset))
		if int64(len(raw)) != end-offset || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			return ingest.ErrInvalid
		}
		if err == io.EOF {
			if pending.Len() != 0 {
				return ingest.ErrIntegrity
			}
			if len(raw) > 0 {
				if b.current.Records == 0 {
					if len(b.header) == 0 {
						return ingest.ErrInvalid
					}
					b.manifest.HeaderBytes = end
				} else {
					b.digest.Write(raw)
					b.add(int64(len(raw)), false)
				}
			}
			return nil
		}
		if offset == 0 && b.manifest.Options.Header {
			b.header = bytes.Clone(raw)
			b.manifest.HeaderBytes = end
		} else {
			if err := b.begin(file, offset); err != nil {
				return err
			}
			b.digest.Write(raw)
			b.add(end-offset, true)
		}
		offset = end
	}
}

func (b *builder) lines(ctx context.Context, src io.Reader, file string) error {
	reader := bufio.NewReaderSize(src, 64<<10)
	var offset int64
	var jsonRecord []byte
	var carry []byte
	var continued bool
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := reader.ReadSlice('\n')
		if err != nil && err != io.EOF && err != bufio.ErrBufferFull {
			return err
		}
		if len(raw) == 0 && !continued {
			return nil
		}
		if !continued {
			if err := b.begin(file, offset); err != nil {
				return err
			}
		}
		continued = err == bufio.ErrBufferFull
		if b.manifest.Format == "jsonl" {
			if len(jsonRecord)+len(raw) > ingest.RecordLimit {
				return ingest.ErrInvalid
			}
			jsonRecord = append(jsonRecord, raw...)
			if !continued {
				if !utf8.Valid(jsonRecord) || !json.Valid(jsonRecord) {
					return ingest.ErrInvalid
				}
				jsonRecord = jsonRecord[:0]
			}
		} else {
			if bytes.IndexByte(raw, 0) >= 0 {
				return ingest.ErrInvalid
			}
			chunk := raw
			if len(carry) > 0 {
				chunk = append(carry, raw...)
				carry = nil
			}
			if continued {
				start := len(chunk) - 1
				for start > 0 && start > len(chunk)-utf8.UTFMax && !utf8.RuneStart(chunk[start]) {
					start--
				}
				if !utf8.FullRune(chunk[start:]) {
					carry = bytes.Clone(chunk[start:])
					chunk = chunk[:start]
				}
			}
			if !utf8.Valid(chunk) {
				return ingest.ErrInvalid
			}
		}
		b.digest.Write(raw)
		b.add(int64(len(raw)), !continued)
		offset += int64(len(raw))
		if err == io.EOF {
			return nil
		}
	}
}
