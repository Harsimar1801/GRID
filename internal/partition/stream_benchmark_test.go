package partition

import (
	"context"
	"io"
	"strconv"
	"strings"
	"testing"
)

type measuredSource struct {
	source
	opens int
	bytes int64
}

func (s *measuredSource) OpenRange(ctx context.Context, key string, off, n int64) (io.ReadCloser, error) {
	s.opens++
	s.bytes += n
	return s.source.OpenRange(ctx, key, off, n)
}

func BenchmarkStreamCSV(b *testing.B) {
	for _, rows := range []int{32, 4096} {
		b.Run(strconv.Itoa(rows), func(b *testing.B) {
			src, data := fixture("csv", "id,label\n"+strings.Repeat("1,measurement\n", rows))
			plan, err := (Engine{}).Plan(b.Context(), src, data, Options{TargetBytes: 128 << 10, Header: true})
			if err != nil || len(plan.Parts) != 1 {
				b.Fatal(err)
			}
			reader := &measuredSource{source: src}
			part := plan.Parts[0]
			b.SetBytes(part.Size)
			b.ReportAllocs()
			for b.Loop() {
				if err := part.Stream(b.Context(), reader, data.ID, io.Discard); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(reader.opens)/float64(b.N), "ranges/op")
			b.ReportMetric(float64(reader.bytes)/float64(b.N), "payload-B/op")
		})
	}
}
