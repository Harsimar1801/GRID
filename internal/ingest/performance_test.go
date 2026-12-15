package ingest

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// Exercise the same semantic validation used for staged multipart files.
// Fixture construction is outside the measured loop.
func BenchmarkValidateDataset(b *testing.B) {
	for _, input := range []struct{ name, format, filename, line string }{
		{"ascii", "text", "input.txt", "GRID performance measurements 12342\t\r\n"},
		{"unicode", "text", "input.txt", "UTF-8 café, 世界 and 😀\t\r\n"},
		{"jsonl", "jsonl", "input.jsonl", "{\"id\":42,\"name\":\"GRID\"}\n"},
		{"csv", "csv", "input.csv", "42,\"row\nGRID measurements\"\n"},
	} {
		for _, size := range []int{64 << 10, 8 << 20} {
			b.Run(fmt.Sprintf("%s/%d", input.name, size), func(b *testing.B) {
				data := []byte(strings.Repeat(input.line, size/len(input.line)))
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				reader := bytes.NewReader(data)
				for b.Loop() {
					reader.Reset(data)
					if err := validate(input.format, input.filename, reader); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// Model the staging write with hashing and a validation pass. This measures
// the local OS cache and filesystem together, without a durability flush.
func BenchmarkStageText(b *testing.B) {
	for _, size := range []int{64 << 10, 2 << 20} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			data := bytes.Repeat([]byte("one two\n"), size/8)
			dir := b.TempDir()
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				f, err := os.CreateTemp(dir, "stage-")
				if err != nil {
					b.Fatal(err)
				}
				hash := sha256.New()
				_, writeErr := io.Copy(io.MultiWriter(f, hash), bytes.NewReader(data))
				_, seekErr := f.Seek(0, io.SeekStart)
				validateErr := validate("text", "input.txt", f)
				closeErr := f.Close()
				removeErr := os.Remove(f.Name())
				if err := errors.Join(writeErr, seekErr, validateErr, closeErr, removeErr); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
