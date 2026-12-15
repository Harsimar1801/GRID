// Package predefined implements the fixed dataset instruction set.
package predefined

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"grid.local/grid/internal/workload"
)

const Name = "dataset.predefined.v1"
const MaxResult = 448 << 10
const MaxConfig = 8192
const MaxPartitions = 256
const MaxGlobal = 16 << 20

type Predicate struct {
	Field   string `json:"field"`
	Compare string `json:"compare"`
	Value   string `json:"value"`
}
type TextEdit struct {
	Column string `json:"column"`
	Action string `json:"action"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}
type JSONEdit struct {
	Field  string          `json:"field"`
	Action string          `json:"action"`
	Value  json.RawMessage `json:"value,omitempty"`
}
type FieldRule struct {
	Field string `json:"field"`
	Type  string `json:"type"`
}
type ImageOptions struct {
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Format  string `json:"format,omitempty"`
	Quality int    `json:"quality,omitempty"`
}
type SortOptions struct {
	Column     string `json:"column"`
	Numeric    bool   `json:"numeric,omitempty"`
	Descending bool   `json:"descending,omitempty"`
}
type Config struct {
	Kind      string        `json:"kind"`
	Filter    *Predicate    `json:"filter,omitempty"`
	Fields    []string      `json:"fields,omitempty"`
	CSVEdits  []TextEdit    `json:"csv_edits,omitempty"`
	JSONEdits []JSONEdit    `json:"json_edits,omitempty"`
	Rules     []FieldRule   `json:"rules,omitempty"`
	Column    string        `json:"column,omitempty"`
	GroupBy   []string      `json:"group_by,omitempty"`
	Sort      *SortOptions  `json:"sort,omitempty"`
	Image     *ImageOptions `json:"image,omitempty"`
}

func Decode(data []byte) (Config, error) {
	var c Config
	if len(data) > MaxConfig || strict(data, &c) != nil {
		return c, workload.ErrInvalid
	}
	return c, c.Validate()
}

func strict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return workload.ErrInvalid
	}
	return nil
}

func (c Config) Format() string {
	prefix, _, _ := strings.Cut(c.Kind, ".")
	if prefix == "image" {
		return "images"
	}
	return prefix
}

func (c Config) Aggregation() workload.Aggregation {
	switch c.Kind {
	case "csv.aggregate", "csv.group", "csv.sort", "text.words", "text.lines", "text.stats", "jsonl.validate":
		return workload.Global
	default:
		return workload.Independent
	}
}

func (c Config) Validate() error {
	valid := false
	switch c.Kind {
	case "csv.filter", "jsonl.filter":
		if c.Filter != nil && field(c.Filter.Field) {
			switch c.Filter.Compare {
			case "eq", "ne", "contains":
				valid = len(c.Filter.Value) <= 1024
			case "gt", "lt":
				_, valid = number(c.Filter.Value)
			}
		}
		c.Filter = nil
	case "csv.select", "jsonl.extract":
		valid = fields(c.Fields)
		c.Fields = nil
	case "csv.transform":
		valid = len(c.CSVEdits) > 0 && len(c.CSVEdits) <= 32
		for _, e := range c.CSVEdits {
			valid = valid && field(e.Column) && len(e.From) <= 1024 && len(e.To) <= 1024
			switch e.Action {
			case "trim", "upper", "lower":
				valid = valid && e.From == "" && e.To == ""
			case "replace":
				valid = valid && e.From != ""
			default:
				valid = false
			}
		}
		c.CSVEdits = nil
	case "csv.aggregate", "csv.group":
		valid = field(c.Column) && (c.Kind == "csv.aggregate" && len(c.GroupBy) == 0 || c.Kind == "csv.group" && fields(c.GroupBy))
		c.Column, c.GroupBy = "", nil
	case "csv.sort":
		valid = c.Sort != nil && field(c.Sort.Column)
		c.Sort = nil
	case "jsonl.transform":
		valid = len(c.JSONEdits) > 0 && len(c.JSONEdits) <= 32
		for _, e := range c.JSONEdits {
			valid = valid && field(e.Field) && (e.Action == "set" && json.Valid(e.Value) || e.Action == "delete" && len(e.Value) == 0)
		}
		c.JSONEdits = nil
	case "jsonl.validate":
		valid = len(c.Rules) > 0 && len(c.Rules) <= 32
		for _, r := range c.Rules {
			valid = valid && field(r.Field)
			switch r.Type {
			case "string", "number", "boolean", "object", "array", "null":
			default:
				valid = false
			}
		}
		c.Rules = nil
	case "text.words", "text.lines", "text.stats":
		valid = true
	case "image.resize", "image.compress", "image.convert", "image.grayscale":
		if o := c.Image; o != nil {
			formatOK := o.Format == "" || o.Format == "png" || o.Format == "jpeg"
			qualityOK := o.Quality >= 0 && o.Quality <= 100 && (o.Quality == 0 || o.Format != "png")
			dims := o.Width > 0 && o.Height > 0 && o.Width <= 2048 && o.Height <= 2048
			valid = formatOK && qualityOK && (c.Kind == "image.resize" && dims ||
				c.Kind != "image.resize" && o.Width == 0 && o.Height == 0)
			if c.Kind == "image.convert" {
				valid = valid && o.Format != ""
			}
			if c.Kind == "image.compress" {
				valid = valid && o.Format != "png" && o.Quality >= 1
			}
		} else {
			valid = c.Kind == "image.grayscale"
		}
		c.Image = nil
	}
	if !valid || c.Filter != nil || len(c.Fields) > 0 || len(c.CSVEdits) > 0 || len(c.JSONEdits) > 0 ||
		len(c.Rules) > 0 || c.Column != "" || len(c.GroupBy) > 0 || c.Sort != nil || c.Image != nil {
		return workload.ErrInvalid
	}
	return nil
}

func field(s string) bool { return s != "" && len(s) <= 128 }

func fields(list []string) bool {
	if len(list) == 0 || len(list) > 32 {
		return false
	}
	seen := make(map[string]bool, len(list))
	for _, name := range list {
		if !field(name) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}
