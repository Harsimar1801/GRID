package transport

import (
	"bytes"
	"compress/gzip"
	"io"
	"math/rand"
	"testing"

	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
)

// Measure codec CPU and byte count separately from TLS, PostgreSQL lease
// checks, object storage, and the gRPC transport.
func BenchmarkTransferEncoding(b *testing.B) {
	text := bytes.Repeat([]byte("GRID,42,measurement data\n"), 3000)[:64<<10]
	entropy := make([]byte, 64<<10)
	rand.New(rand.NewSource(42)).Read(entropy)
	for _, input := range []struct {
		name string
		data []byte
	}{{"repetitive", text}, {"high_entropy", entropy}} {
		for _, compression := range []string{"plain", "gzip"} {
			b.Run(input.name+"/"+compression, func(b *testing.B) {
				b.SetBytes(int64(len(input.data)))
				b.ReportAllocs()
				frame := &pb.FetchInputResponse{Data: input.data}
				var result pb.FetchInputResponse
				var wire bytes.Buffer
				gz := gzip.NewWriter(&wire)
				var unzip gzip.Reader
				decoded := make([]byte, len(input.data)+128)
				var wireBytes int
				for b.Loop() {
					raw, err := proto.Marshal(frame)
					if err != nil {
						b.Fatal(err)
					}
					wireBytes = len(raw)
					if compression == "gzip" {
						wire.Reset()
						gz.Reset(&wire)
						if _, err := gz.Write(raw); err != nil {
							b.Fatal(err)
						}
						if err := gz.Close(); err != nil {
							b.Fatal(err)
						}
						wireBytes = wire.Len()
						if err := unzip.Reset(&wire); err != nil {
							b.Fatal(err)
						}
						n, err := io.ReadFull(&unzip, decoded)
						if err != io.ErrUnexpectedEOF {
							b.Fatal(err)
						}
						raw = decoded[:n]
					}
					if err := proto.Unmarshal(raw, &result); err != nil {
						b.Fatal(err)
					}
				}
				if !bytes.Equal(result.Data, input.data) {
					b.Fatal("decoded data differs")
				}
				b.ReportMetric(float64(wireBytes), "encoded-B/op")
			})
		}
	}
}
