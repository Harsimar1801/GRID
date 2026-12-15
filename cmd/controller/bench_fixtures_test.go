package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/big"
	"sort"
	"strconv"
	"testing"

	"grid.local/grid/internal/workload/predefined"
)

const benchRows = 512

type benchFile struct {
	Name string
	Data []byte
}
type benchCase struct {
	Kind, Format, Operation string
	Files                   []benchFile
	Reference               []byte
	Records                 int
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (c benchCase) input() (string, int) {
	h := sha256.New()
	size := 0
	for _, f := range c.Files {
		fmt.Fprintf(h, "%d:%s:%d:", len(f.Name), f.Name, len(f.Data))
		h.Write(f.Data)
		size += len(f.Data)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), size
}
func (c benchCase) verify(output []byte, header string) error {
	if header != digest(output) {
		return fmt.Errorf("%s download checksum mismatch", c.Kind)
	}
	if !bytes.Equal(output, c.Reference) {
		return fmt.Errorf("%s reference mismatch: got %s, want %s", c.Kind, header, digest(c.Reference))
	}
	return nil
}

// Generate the inputs and independent expected artifacts outside the timed
// section. Use original row numbers to make unstable tie ordering observable.
func benchFixtures(t testing.TB, parts int) []benchCase {
	t.Helper()
	n := parts*benchRows - 3
	header := []string{"id", "name", "amount"}
	rows := make([][]string, 0, n)
	var keep [][]string
	var sum int64
	var jsonIn, jsonOut, text bytes.Buffer
	counts := map[string]int{}
	for i := 0; i < n; i++ {
		value := (i*97+13)%211 - 105
		sum += int64(value)
		name := "café, 東京"
		if i%23 == 0 {
			name = "a \"quoted\"\nvalue"
		}
		row := []string{strconv.Itoa(i), name, strconv.Itoa(value)}
		rows = append(rows, row)
		if value > 20 {
			keep = append(keep, row)
		}
		fmt.Fprintf(&jsonIn, "{\"remove\":true,\"id\":%d,\"city\":\"東京\"}\n", i)
		fmt.Fprintf(&jsonOut, "{\"city\":\"東京\",\"id\":%d,\"ready\":true}\n", i)
		word := fmt.Sprintf("item%d", i%41)
		fmt.Fprintf(&text, "GRID, grid! Café 東京 %s", word)
		if i != n-1 {
			text.WriteByte('\n')
		}
		counts["grid"] += 2
		counts["café"]++
		counts["東京"]++
		counts[word]++
	}
	table := func(data [][]string) []byte {
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		if err := w.Write(header); err != nil {
			t.Fatal(err)
		}
		if err := w.WriteAll(data); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	source := []benchFile{{"data.csv", table(rows)}}
	sort.SliceStable(rows, func(i, j int) bool {
		a, _ := strconv.Atoi(rows[i][2])
		b, _ := strconv.Atoi(rows[j][2])
		return a < b
	})
	summary := fmt.Sprintf("{\"count\":%d,\"sum\":\"%d\",\"min\":\"-105\",\"max\":\"105\",\"mean\":\"%s\"}\n", n, sum, big.NewRat(sum, int64(n)).RatString())
	words, err := json.Marshal(counts)
	if err != nil {
		t.Fatal(err)
	}
	var files []benchFile
	var resized, compressed bytes.Buffer
	small, lossy := zip.NewWriter(&resized), zip.NewWriter(&compressed)
	for i := 1; i <= parts; i++ {
		// The reference evaluates the source pattern at the requested coordinates.
		pixel := func(x, y int) color.NRGBA {
			return color.NRGBA{uint8(x*11 + i), uint8(y*7 + i*3), uint8(x*y + i*17), 255}
		}
		original := image.NewNRGBA(image.Rect(0, 0, 128, 96))
		thumb := image.NewNRGBA(image.Rect(0, 0, 64, 48))
		for y := range 96 {
			for x := range 128 {
				original.SetNRGBA(x, y, pixel(x, y))
			}
		}
		for y := range 48 {
			for x := range 64 {
				thumb.SetNRGBA(x, y, pixel(2*x, 2*y))
			}
		}
		var data bytes.Buffer
		if err := png.Encode(&data, original); err != nil {
			t.Fatal(err)
		}
		files = append(files, benchFile{fmt.Sprintf("img%03d.png", i), data.Bytes()})
		a, err := small.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%06d.png", i)})
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(a, thumb); err != nil {
			t.Fatal(err)
		}
		b, err := lossy.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%06d.jpeg", i)})
		if err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(b, original, &jpeg.Options{Quality: 68}); err != nil {
			t.Fatal(err)
		}
	}
	if err := small.Close(); err != nil {
		t.Fatal(err)
	}
	if err := lossy.Close(); err != nil {
		t.Fatal(err)
	}
	return []benchCase{
		{"csv.filter", "csv", `{"kind":"csv.filter","filter":{"field":"amount","compare":"gt","value":"20"}}`, source, table(keep), n},
		{"csv.aggregate", "csv", `{"kind":"csv.aggregate","column":"amount"}`, source, []byte(summary), n},
		{"csv.sort", "csv", `{"kind":"csv.sort","sort":{"column":"amount","numeric":true}}`, source, table(rows), n},
		{"jsonl.transform", "jsonl", `{"kind":"jsonl.transform","json_edits":[{"field":"remove","action":"delete"},{"field":"ready","action":"set","value":true}]}`, []benchFile{{"events.jsonl", jsonIn.Bytes()}}, jsonOut.Bytes(), n},
		{"text.words", "text", `{"kind":"text.words"}`, []benchFile{{"words.txt", text.Bytes()}}, words, n},
		{"image.resize", "images", `{"kind":"image.resize","image":{"width":64,"height":48}}`, files, resized.Bytes(), parts},
		{"image.compress", "images", `{"kind":"image.compress","image":{"quality":68}}`, files, compressed.Bytes(), parts},
	}
}

func TestBenchmarkReferences(t *testing.T) {
	first, again := benchFixtures(t, 4), benchFixtures(t, 4)
	for i, c := range first {
		t.Run(c.Kind, func(t *testing.T) {
			a, _ := c.input()
			b, _ := again[i].input()
			if a != b || !bytes.Equal(c.Reference, again[i].Reference) {
				t.Fatal("non-deterministic fixture")
			}
			output := c.single(t)
			if err := c.verify(output, digest(output)); err != nil {
				t.Fatal(err)
			}
			if c.verify(output, "invalid") == nil || c.verify(nil, digest(nil)) == nil {
				t.Fatal("accepted corrupt output")
			}
		})
	}
}

// Run reviewed, generated inputs directly to isolate local adapter and reducer
// costs from the one-agent comparison that includes TLS, Docker and storage.
func (c benchCase) single(t testing.TB) []byte {
	t.Helper()
	cfg, err := predefined.Decode([]byte(c.Operation))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = predefined.WriteArtifact(t.Context(), cfg, func(accept func(predefined.Result) error) error {
		for _, file := range c.Files {
			raw, err := predefined.Run(t.Context(), cfg, bytes.NewReader(file.Data))
			if err != nil {
				return err
			}
			r, err := predefined.ParseResult(raw)
			if err != nil {
				return err
			}
			if err = accept(r); err != nil {
				return err
			}
		}
		return nil
	}, &out)
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func BenchmarkSingleMachine(b *testing.B) {
	benchmarkSingleMachine(b, 8)
}

// Matches the four-partition live performance run byte for byte.
func BenchmarkSingleMachineMatched(b *testing.B) {
	benchmarkSingleMachine(b, 4)
}

func benchmarkSingleMachine(b *testing.B, parts int) {
	for _, c := range benchFixtures(b, parts) {
		b.Run(c.Kind, func(b *testing.B) {
			_, n := c.input()
			b.SetBytes(int64(n))
			b.ReportAllocs()
			var got []byte
			for b.Loop() {
				got = c.single(b)
			}
			if err := c.verify(got, digest(got)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// Measure reducer work separately from Docker, claims and HTTP. Only immutable
// synthetic partition outputs are precomputed. Parse full CSV records so that
// quoted line breaks and stable ties are present across runs.
func BenchmarkGlobalSortMerge(b *testing.B) {
	for _, parts := range []int{4, 16} {
		b.Run(strconv.Itoa(parts), func(b *testing.B) {
			var fixture benchCase
			for _, c := range benchFixtures(b, parts) {
				if c.Kind == "csv.sort" {
					fixture = c
				}
			}
			cfg, err := predefined.Decode([]byte(fixture.Operation))
			if err != nil {
				b.Fatal(err)
			}
			rows, err := csv.NewReader(bytes.NewReader(fixture.Files[0].Data)).ReadAll()
			if err != nil {
				b.Fatal(err)
			}
			results := make([]predefined.Result, 0, parts)
			for i := 1; i < len(rows); i += benchRows {
				var input bytes.Buffer
				w := csv.NewWriter(&input)
				if err = w.Write(rows[0]); err != nil {
					b.Fatal(err)
				}
				if err = w.WriteAll(rows[i:min(i+benchRows, len(rows))]); err != nil {
					b.Fatal(err)
				}
				raw, err := predefined.Run(b.Context(), cfg, &input)
				if err != nil {
					b.Fatal(err)
				}
				r, err := predefined.ParseResult(raw)
				if err != nil {
					b.Fatal(err)
				}
				results = append(results, r)
			}
			if len(results) != parts {
				b.Fatal("wrong run count")
			}
			feed := func(accept func(predefined.Result) error) error {
				for _, r := range results {
					if err := accept(r); err != nil {
						return err
					}
				}
				return nil
			}
			var out bytes.Buffer
			b.ReportAllocs()
			b.SetBytes(int64(len(fixture.Reference)))
			for b.Loop() {
				out.Reset()
				if err := predefined.WriteArtifact(b.Context(), cfg, feed, &out); err != nil {
					b.Fatal(err)
				}
			}
			if err := fixture.verify(out.Bytes(), digest(out.Bytes())); err != nil {
				b.Fatal(err)
			}
		})
	}
}
