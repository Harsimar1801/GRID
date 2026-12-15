package partition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"grid.local/grid/internal/ingest"
)

type source map[string]string

func (s source) Open(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := s[key]
	if !ok {
		return nil, io.ErrUnexpectedEOF
	}
	return io.NopCloser(strings.NewReader(data)), nil
}
func (s source) OpenRange(_ context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	data := s[key]
	if offset < 0 || offset+length > int64(len(data)) {
		return nil, io.ErrUnexpectedEOF
	}
	return io.NopCloser(strings.NewReader(data[offset : offset+length])), nil
}

func fixture(format string, inputs ...string) (source, ingest.Dataset) {
	s := source{}
	d := ingest.Dataset{ID: "test", Format: format}
	for i, input := range inputs {
		id := fmt.Sprintf("file-%03d", i)
		s[ingest.Key(d.ID, id)] = input
		d.Files = append(d.Files, ingest.File{ID: id, Name: id, Size: int64(len(input)), Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(input)))})
		d.Size += int64(len(input))
	}
	return s, d
}

func TestExactReconstruction(t *testing.T) {
	for _, tc := range []struct {
		format  string
		input   []string
		header  string
		records int64
	}{
		{"csv", []string{"id,\"na\r\nme\"\r\n1,\"東京\r\nline\"\r\n\r\n2,\"a\"\"b\"\n3,c\n\n"}, "id,\"na\r\nme\"\r\n", 3},
		{"csv", []string{"1,hello\n2,world"}, "", 2},
		{"csv", []string{"col1,col2\n"}, "col1,col2\n", 0},
		{"text", []string{"\n\nहिन्दी\r\n🙂\nend"}, "", 5},
		{"text", []string{strings.Repeat("x", 65535) + "🙂\n" + strings.Repeat("a", 2<<20)}, "", 2},
		{"jsonl", []string{"{\"x\":\"🌿\"}\r\n[1,2]\ntrue"}, "", 3},
		{"images", []string{"image1", "image1", "image3"}, "", 3},
		{"images", nil, "", 0},
		{"text", []string{""}, "", 0},
		{"csv", []string{""}, "", 0},
		{"jsonl", []string{""}, "", 0},
	} {
		t.Run(tc.format, func(t *testing.T) {
			s, d := fixture(tc.format, tc.input...)
			for _, target := range []int64{1, 7, 10000000} {
				opts := Options{TargetBytes: target, MaxRecords: 2, Header: tc.header != ""}
				m, err := (Engine{}).Plan(t.Context(), s, d, opts)
				if err != nil || m.Records != tc.records || m.HeaderBytes != int64(len(tc.header)) {
					t.Fatalf("records=%d header=%d err=%v", m.Records, m.HeaderBytes, err)
				}
				slices.Reverse(d.Files)
				retry, err := (Engine{}).Plan(t.Context(), s, d, opts)
				if err != nil || !reflect.DeepEqual(m, retry) {
					t.Fatal("retry changed manifest", err)
				}
				var rebuilt strings.Builder
				rebuilt.WriteString(tc.header)
				ids := map[string]bool{}
				var count int64
				for _, p := range m.Parts {
					if ids[p.ID] || p.First != count || p.Records < 1 || p.Records > 2 {
						t.Fatal(p)
					}
					ids[p.ID] = true
					count += p.Records
					var data bytes.Buffer
					if err := p.Stream(t.Context(), s, d.ID, &data); err != nil {
						t.Fatal(err)
					}
					if !strings.HasPrefix(data.String(), tc.header) {
						t.Fatal("missing header")
					}
					if tc.format == "csv" {
						rows, err := csv.NewReader(bytes.NewReader(data.Bytes())).ReadAll()
						if tc.header != "" {
							rows = rows[1:]
						}
						if err != nil || int64(len(rows)) != p.Records {
							t.Fatal("split logical row", err)
						}
					}
					rebuilt.Write(data.Bytes()[len(tc.header):])
				}
				if count != tc.records || rebuilt.String() != strings.Join(tc.input, "") {
					t.Fatal("lost or duplicated data")
				}
			}
		})
	}
}

func TestFailureIsAtomic(t *testing.T) {
	for _, tc := range [][2]string{
		{"csv", "a,b\n1,2\n3,\"broken"}, {"csv", "a,b\n1,2\n3"},
		{"jsonl", "{}\n[]\n\n"}, {"jsonl", "1\n{bad}"}, {"text", "ok\n\xff"},
		{"text", strings.Repeat("x\n", MaxPartitions+1)},
	} {
		s, d := fixture(tc[0], tc[1])
		m, err := (Engine{}).Plan(t.Context(), s, d, Options{TargetBytes: 1})
		if err == nil || len(m.Parts) != 0 {
			t.Fatal(tc[0], err)
		}
	}
	s, d := fixture("text", "a\nb")
	opts := Options{TargetBytes: 1}
	m, err := (Engine{}).Plan(t.Context(), s, d, opts)
	if err != nil {
		t.Fatal(err)
	}
	key := ingest.Key(d.ID, d.Files[0].ID)
	s[key] = "c\nb"
	if err := m.Parts[0].Stream(t.Context(), s, d.ID, io.Discard); !errors.Is(err, ingest.ErrIntegrity) {
		t.Fatal(err)
	}
	if _, err := (Engine{}).Plan(t.Context(), s, d, opts); !errors.Is(err, ingest.ErrIntegrity) {
		t.Fatal(err)
	}
}

func TestLargeCSV(t *testing.T) {
	s, d := fixture("csv", "id,name\n"+strings.Repeat("1,hello\n", 500003))
	m, err := (Engine{}).Plan(t.Context(), s, d, Options{TargetBytes: 1 << 20, Header: true})
	if err != nil || m.Records != 500003 || len(m.Parts) != 4 || m.Parts[3].Records != 106787 {
		t.Fatal(m.Records, len(m.Parts), err)
	}
}

func BenchmarkPlan(b *testing.B) {
	for _, tc := range [][2]string{{"csv", "1,\"test\nline\",42\n"}, {"jsonl", "{\"n\":42,\"name\":\"item\"}\n"}, {"text", "hello 世界\n"}} {
		b.Run(tc[0], func(b *testing.B) {
			s, d := fixture(tc[0], strings.Repeat(tc[1], 250000))
			b.SetBytes(d.Size)
			b.ReportAllocs()
			for b.Loop() {
				m, err := (Engine{}).Plan(b.Context(), s, d, Options{TargetBytes: 1 << 20})
				if err != nil || m.Records != 250000 {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkImages(b *testing.B) {
	images := make([]string, 64)
	for i := range images {
		images[i] = strings.Repeat("x", 128<<10)
	}
	s, d := fixture("images", images...)
	b.SetBytes(d.Size)
	b.ReportAllocs()
	for b.Loop() {
		m, err := (Engine{}).Plan(b.Context(), s, d, Options{TargetBytes: 1 << 20})
		if err != nil || m.Records != 64 || len(m.Parts) != 8 {
			b.Fatal(err)
		}
	}
}
