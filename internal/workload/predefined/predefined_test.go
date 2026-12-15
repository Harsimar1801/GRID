package predefined

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"testing"
)

func resultData(t *testing.T, raw []byte) json.RawMessage {
	t.Helper()
	var result Result
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result.Data
}

func compareJSON(t *testing.T, actual []byte, expected string) {
	t.Helper()
	var a, b any
	if json.Unmarshal(actual, &a) != nil || json.Unmarshal([]byte(expected), &b) != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("got %s, want %s", actual, expected)
	}
}

func TestTabularAdapters(t *testing.T) {
	csvInput := "group,name,n\nb,\" Alice\nSmith \",2.50\na,Bob,1e1\nb,Ava,0.5\n"
	jsInput := "{\"name\":\"Ada\",\"n\":2}\n{\"name\":\"Bob\",\"n\":5}\n"
	for _, tc := range []struct{ config, input, want string }{
		{`{"kind":"csv.filter","filter":{"field":"n","compare":"gt","value":"2"}}`, csvInput, `{"header":["group","name","n"],"rows":[["b"," Alice\nSmith ","2.50"],["a","Bob","1e1"]]}`},
		{`{"kind":"csv.select","fields":["n","name"]}`, csvInput, `{"header":["n","name"],"rows":[["2.50"," Alice\nSmith "],["1e1","Bob"],["0.5","Ava"]]}`},
		{`{"kind":"csv.transform","csv_edits":[{"column":"name","action":"trim"},{"column":"name","action":"upper"},{"column":"name","action":"replace","from":"BOB","to":"B"}]}`, csvInput, `{"header":["group","name","n"],"rows":[["b","ALICE\nSMITH","2.50"],["a","B","1e1"],["b","AVA","0.5"]]}`},
		{`{"kind":"jsonl.filter","filter":{"field":"n","compare":"lt","value":"5"}}`, jsInput, `[{"name":"Ada","n":2}]`},
		{`{"kind":"jsonl.extract","fields":["name","missing"]}`, jsInput, `[{"name":"Ada"},{"name":"Bob"}]`},
		{`{"kind":"jsonl.transform","json_edits":[{"field":"n","action":"delete"},{"field":"safe","action":"set","value":{"label":"literal"}}]}`, jsInput, `[{"name":"Ada","safe":{"label":"literal"}},{"name":"Bob","safe":{"label":"literal"}}]`},
	} {
		c, err := Decode([]byte(tc.config))
		if err != nil {
			t.Fatal(tc.config, err)
		}
		t.Run(c.Kind, func(t *testing.T) {
			raw, err := Run(t.Context(), c, strings.NewReader(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			result, err := ParseResult(raw)
			if err != nil || result.Metrics.InputBytes != int64(len(tc.input)) || result.Metrics.RecordsOut < 1 || c.Aggregation() != "independent" {
				t.Fatal(result, err)
			}
			compareJSON(t, result.Data, tc.want)
			header := ""
			split := strings.IndexByte(tc.input, '\n') + 1
			if c.Format() == "csv" {
				header = tc.input[:split]
				split = strings.Index(tc.input, "a,Bob")
			}
			var prefix []byte
			for _, input := range []string{tc.input[:split], header + tc.input[split:]} {
				local, err := Run(t.Context(), c, strings.NewReader(input))
				if err != nil {
					t.Fatal(err)
				}
				prefix, err = MergeBatch(t.Context(), c, prefix, local, int64(len(header)))
				if err != nil {
					t.Fatal(err)
				}
			}
			combined, err := ParseResult(prefix)
			if err != nil || combined.Metrics.InputBytes != result.Metrics.InputBytes || combined.Metrics.RecordsIn != result.Metrics.RecordsIn {
				t.Fatal(combined.Metrics, err)
			}
			compareJSON(t, combined.Data, tc.want)
		})
	}
}

func TestGlobalAgainstSingleMachine(t *testing.T) {
	header := "team,value\n"
	left, right := "b,2.5\na,1e1\n", "b,0.5\na,2.5\n"
	for _, tc := range []struct{ config, left, right, whole, want string }{
		{`{"kind":"csv.aggregate","column":"value"}`, header + left, header + right, header + left + right, `{"count":4,"sum":"31/2","min":"1/2","max":"10","mean":"31/8"}`},
		{`{"kind":"csv.group","column":"value","group_by":["team"]}`, header + left, header + right, header + left + right, `[{"key":["a"],"summary":{"count":2,"sum":"25/2","min":"5/2","max":"10","mean":"25/4"}},{"key":["b"],"summary":{"count":2,"sum":"3","min":"1/2","max":"5/2","mean":"3/2"}}]`},
		{`{"kind":"csv.sort","sort":{"column":"value","numeric":true,"descending":true}}`, header + left, header + right, header + left + right, `{"header":["team","value"],"rows":[["a","1e1"],["b","2.5"],["a","2.5"],["b","0.5"]]}`},
		{`{"kind":"text.words"}`, "Go é GO\n", "É fox", "Go é GO\nÉ fox", `{"go":2,"é":2,"fox":1}`},
		{`{"kind":"text.lines"}`, "x\n\n", "y", "x\n\ny", `3`},
		{`{"kind":"text.stats"}`, "Go\n", "é", "Go\né", `{"lines":2,"words":2,"runes":4,"bytes":5}`},
		{`{"kind":"jsonl.validate","rules":[{"field":"name","type":"string"}]}`, "{\"name\":\"Ada\"}\n{\"name\":null}\n", "19\n{\"name\":\"Bob\"}", "{\"name\":\"Ada\"}\n{\"name\":null}\n19\n{\"name\":\"Bob\"}", `{"valid":2,"invalid":2}`},
	} {
		c, err := Decode([]byte(tc.config))
		if err != nil {
			t.Fatal(tc.config, err)
		}
		t.Run(c.Kind, func(t *testing.T) {
			var parts [][]byte
			for _, text := range []string{tc.left, tc.right} {
				raw, err := Run(t.Context(), c, strings.NewReader(text))
				if err != nil {
					t.Fatal(err)
				}
				parts = append(parts, raw)
			}
			raw, err := Reduce(c, parts)
			if err != nil {
				t.Fatal(err)
			}
			var global Result
			if err := json.Unmarshal(raw, &global); err != nil || global.Scope != "global" {
				t.Fatal(global, err)
			}
			single, err := Run(t.Context(), c, strings.NewReader(tc.whole))
			if err != nil {
				t.Fatal(err)
			}
			compareJSON(t, global.Data, string(resultData(t, single)))
			compareJSON(t, global.Data, tc.want)
			var prefix []byte
			var repeated int64
			if c.Format() == "csv" {
				repeated = int64(len(header))
			}
			for _, part := range parts {
				prefix, err = MergeBatch(t.Context(), c, prefix, part, repeated)
				if err != nil {
					t.Fatal(err)
				}
			}
			combined, err := ParseResult(prefix)
			if err != nil || combined.Metrics.InputBytes != int64(len(tc.whole)) {
				t.Fatal(combined.Metrics, err)
			}
			compareJSON(t, combined.Data, tc.want)
		})
	}
}

func TestImageAdapters(t *testing.T) {
	in := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			in.SetNRGBA(x, y, color.NRGBA{R: 240, G: 30, B: 10, A: 255})
		}
	}
	var source bytes.Buffer
	if err := png.Encode(&source, in); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		config, format string
		dim            int
		gray           bool
	}{
		{`{"kind":"image.resize","image":{"width":2,"height":2}}`, "png", 2, false},
		{`{"kind":"image.compress","image":{"quality":25}}`, "jpeg", 4, false},
		{`{"kind":"image.convert","image":{"format":"jpeg"}}`, "jpeg", 4, false},
		{`{"kind":"image.grayscale"}`, "png", 4, true},
	} {
		c, err := Decode([]byte(tc.config))
		if err != nil {
			t.Fatal(err)
		}
		t.Run(c.Kind, func(t *testing.T) {
			raw, err := Run(t.Context(), c, bytes.NewReader(source.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			var result ImageResult
			if err := json.Unmarshal(resultData(t, raw), &result); err != nil {
				t.Fatal(err)
			}
			img, format, err := image.Decode(bytes.NewReader(result.Content))
			if err != nil || format != tc.format || result.Format != tc.format || img.Bounds().Dx() != tc.dim || img.Bounds().Dy() != tc.dim {
				t.Fatal(format, result.Width, result.Height, err)
			}
			r, g, b, _ := img.At(0, 0).RGBA()
			if tc.gray && (r != g || g != b) {
				t.Fatal("not grayscale")
			}
			if !tc.gray && format == "png" && color.NRGBAModel.Convert(img.At(0, 0)) != in.NRGBAAt(0, 0) {
				t.Fatal("resized pixel differs")
			}
			if !tc.gray && format == "jpeg" && (r < 200*257 || g > 75*257 || b > 75*257) {
				t.Fatal("JPEG color drift exceeds fixture tolerance")
			}
		})
	}
}

func TestInvalidOperations(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"shell"}`, `{"kind":"text.lines","expression":"exec()" }`,
		`{"kind":"csv.select","fields":["a","a"]}`, `{"kind":"image.resize","image":{"width":99999,"height":1}}`,
		`{"kind":"jsonl.transform","json_edits":[{"field":"a","action":"eval","value":"x"}]}`,
	} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	if _, err := Run(t.Context(), Config{Kind: "csv.aggregate", Column: "n"}, strings.NewReader("n\nNaN\n")); err == nil {
		t.Fatal("accepted invalid numeric cell")
	}
	if _, err := Run(t.Context(), Config{Kind: "jsonl.extract", Fields: []string{"a"}}, strings.NewReader("{oops\n")); err == nil {
		t.Fatal("accepted invalid JSON")
	}
	if _, err := Run(t.Context(), Config{Kind: "csv.select", Fields: []string{"a"}}, strings.NewReader("a\n"+strings.Repeat("x", MaxResult))); err == nil {
		t.Fatal("accepted oversized result")
	}
}
