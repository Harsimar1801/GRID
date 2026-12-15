package predefined

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"

	"grid.local/grid/internal/workload"
)

func fixtureStream(t *testing.T, c Config, inputs ...string) Stream {
	t.Helper()
	var results []Result
	for _, input := range inputs {
		raw, err := Run(t.Context(), c, strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		r, err := ParseResult(raw)
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, r)
	}
	return func(visit func(Result) error) error {
		for _, r := range results {
			if err := visit(r); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestDownloadReference(t *testing.T) {
	for _, tc := range []struct {
		cfg    string
		inputs []string
		want   string
	}{
		{`{"kind":"csv.select","fields":["v"]}`, []string{"v,n\n\"hi\nyou\",1\n", "v,n\n,2\n"}, "v\n\"hi\nyou\"\n\"\"\n"},
		{`{"kind":"csv.sort","sort":{"column":"n","numeric":true}}`, []string{"n,id\n10,a\n1,b\n", "n,id\n1.0,c\n-1,d\n", "n,id\n1,e\n1,f\n"}, "n,id\n-1,d\n1,b\n1.0,c\n1,e\n1,f\n10,a\n"},
		{`{"kind":"csv.filter","filter":{"field":"n","compare":"eq","value":"X"}}`, []string{"n\na\n", "n\nb\n"}, "n\n"},
		{`{"kind":"jsonl.extract","fields":["n"]}`, []string{"{\"n\":9007199254740993}\n", "{\"n\":\"a\\nb\"}"}, "{\"n\":9007199254740993}\n{\"n\":\"a\\nb\"}\n"},
		{`{"kind":"text.words"}`, []string{"Blue red\n", "RED!\n", "blue green"}, `{"blue":2,"green":1,"red":2}`},
		{`{"kind":"csv.aggregate","column":"v"}`, []string{"v\n1\n2\n3\n", "v\n10\n"}, `{"count":4,"sum":"16","min":"1","max":"10","mean":"4"}` + "\n"},
	} {
		c, err := Decode([]byte(tc.cfg))
		if err != nil {
			t.Fatal(err)
		}
		t.Run(c.Kind, func(t *testing.T) {
			parts := fixtureStream(t, c, tc.inputs...)
			for range 2 {
				var buf bytes.Buffer
				if err := WriteArtifact(t.Context(), c, parts, &buf); err != nil || buf.String() != tc.want {
					t.Fatal(err, buf.String())
				}
			}
		})
	}
}

func TestImageArchive(t *testing.T) {
	c := Config{Kind: "image.grayscale"}
	var inputs []string
	for i := 1; i <= 2; i++ {
		var img bytes.Buffer
		if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, i, 1))); err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, img.String())
	}
	var prior []byte
	for range 2 {
		var buf bytes.Buffer
		if err := WriteArtifact(t.Context(), c, fixtureStream(t, c, inputs...), &buf); err != nil {
			t.Fatal(err)
		}
		if prior != nil && !bytes.Equal(prior, buf.Bytes()) {
			t.Fatal("unstable ZIP")
		}
		prior = buf.Bytes()
		z, err := zip.NewReader(bytes.NewReader(prior), int64(len(prior)))
		if err != nil || len(z.File) != 2 {
			t.Fatal(err)
		}
		for i, f := range z.File {
			body, err := z.Open(fmt.Sprintf("%06d.png", i+1))
			if err != nil {
				t.Fatal(f.Name, err)
			}
			img, err := png.Decode(body)
			body.Close()
			if err != nil || img.Bounds().Dx() != i+1 {
				t.Fatal("wrong image order", err)
			}
		}
	}
}

func TestInvalidRunAndCancellation(t *testing.T) {
	c := Config{Kind: "csv.sort", Sort: &SortOptions{Column: "a"}}
	parts := fixtureStream(t, c, "a\nx\ny\n")
	for _, data := range []string{
		`{"header":["a"],"rows":[["y"],["x"]]}`,
		`{"header":["a"],"rows":[["x"]]}`,
		`{"header":["a"],"rows":[[],[]]}`,
	} {
		bad := func(visit func(Result) error) error {
			return parts(func(r Result) error {
				r.Data = json.RawMessage(data)
				return visit(r)
			})
		}
		if err := WriteArtifact(t.Context(), c, bad, io.Discard); !errors.Is(err, workload.ErrInvalid) {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := WriteArtifact(ctx, c, parts, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type countBytes int64

func (n *countBytes) Write(p []byte) (int, error) { *n += countBytes(len(p)); return len(p), nil }

func TestArtifactBeyondEnvelopeLimit(t *testing.T) {
	c := Config{Kind: "csv.select", Fields: []string{"v"}}
	input := strings.Repeat("x", 128<<10) + "\n"
	part := fixtureStream(t, c, "v\n"+input)
	parts := func(visit func(Result) error) error {
		for range 130 {
			if err := part(visit); err != nil {
				return err
			}
		}
		return nil
	}
	var n countBytes
	if err := WriteArtifact(t.Context(), c, parts, &n); err != nil || int(n) != 2+130*len(input) || n <= MaxGlobal {
		t.Fatal(n, err)
	}
}
