package predefined

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/workload"
)

type Validation struct {
	Valid   int64 `json:"valid"`
	Invalid int64 `json:"invalid"`
}

func kind(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	switch raw[0] {
	case '"':
		return "string"
	case '{':
		return "object"
	case '[':
		return "array"
	case 'n':
		return "null"
	case 't', 'f':
		return "boolean"
	default:
		return "number"
	}
}

func runJSON(c Config, src io.Reader) (any, int64, int64, error) {
	reader := bufio.NewScanner(src)
	reader.Buffer(make([]byte, 32<<10), ingest.RecordLimit)
	var count int64
	out := []json.RawMessage{}
	validation := Validation{}
	var size budget
	for reader.Scan() {
		count++
		raw := reader.Bytes()
		if !json.Valid(raw) {
			return nil, 0, 0, workload.ErrInvalid
		}
		var obj map[string]json.RawMessage
		object := kind(raw) == "object"
		if object && json.Unmarshal(raw, &obj) != nil {
			return nil, 0, 0, workload.ErrInvalid
		}
		if c.Kind == "jsonl.validate" {
			valid := object
			for _, rule := range c.Rules {
				valid = valid && kind(obj[rule.Field]) == rule.Type
			}
			if valid {
				validation.Valid++
			} else {
				validation.Invalid++
			}
			continue
		}
		if !object {
			return nil, 0, 0, workload.ErrInvalid
		}
		switch c.Kind {
		case "jsonl.filter":
			value, ok := obj[c.Filter.Field]
			if !ok {
				continue
			}
			if c.Filter.Compare == "gt" || c.Filter.Compare == "lt" {
				if kind(value) != "number" || !match(*c.Filter, string(value)) {
					continue
				}
			} else {
				var text string
				if kind(value) != "string" || json.Unmarshal(value, &text) != nil || !match(*c.Filter, text) {
					continue
				}
			}
		case "jsonl.extract":
			selected := make(map[string]json.RawMessage, len(c.Fields))
			for _, name := range c.Fields {
				if value, ok := obj[name]; ok {
					selected[name] = value
				}
			}
			obj = selected
		case "jsonl.transform":
			for _, e := range c.JSONEdits {
				if e.Action == "delete" {
					delete(obj, e.Field)
				} else {
					obj[e.Field] = e.Value
				}
			}
		}
		data, err := json.Marshal(obj)
		if err != nil || size.consume(json.RawMessage(data), MaxResult) != nil {
			return nil, 0, 0, workload.ErrInvalid
		}
		out = append(out, data)
	}
	if err := reader.Err(); err != nil {
		return nil, 0, 0, err
	}
	if c.Kind == "jsonl.validate" {
		return validation, count, 1, nil
	}
	return out, count, int64(len(out)), nil
}

type Statistics struct {
	Lines int64 `json:"lines"`
	Words int64 `json:"words"`
	Runes int64 `json:"runes"`
	Bytes int64 `json:"bytes"`
}

func runText(c Config, src io.Reader) (any, int64, int64, error) {
	reader := bufio.NewReader(src)
	stats := Statistics{}
	frequencies := map[string]int64{}
	var token strings.Builder
	var totalKeys int
	var inWord, tail bool
	endWord := func() error {
		if !inWord {
			return nil
		}
		inWord = false
		stats.Words++
		if c.Kind == "text.words" {
			word := token.String()
			if _, ok := frequencies[word]; !ok {
				totalKeys += len(word) + 20
			}
			if totalKeys > MaxResult || len(frequencies) >= 16000 {
				return workload.ErrInvalid
			}
			frequencies[word]++
			token.Reset()
		}
		return nil
	}
	for {
		r, n, err := reader.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, 0, err
		}
		if r == '\uFFFD' && n == 1 {
			return nil, 0, 0, workload.ErrInvalid
		}
		stats.Runes++
		stats.Bytes += int64(n)
		tail = r != '\n'
		if !tail {
			stats.Lines++
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) && inWord {
			inWord = true
			if c.Kind == "text.words" {
				if token.Len() > 4096 {
					return nil, 0, 0, workload.ErrInvalid
				}
				token.WriteRune(unicode.ToLower(r))
			}
		} else if err := endWord(); err != nil {
			return nil, 0, 0, err
		}
	}
	if err := endWord(); err != nil {
		return nil, 0, 0, err
	}
	if tail {
		stats.Lines++
	}
	switch c.Kind {
	case "text.lines":
		return stats.Lines, stats.Lines, 1, nil
	case "text.words":
		return frequencies, stats.Lines, int64(len(frequencies)), nil
	default:
		return stats, stats.Lines, 1, nil
	}
}
