package predefined

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"io"
	"math/big"
	"slices"
	"sort"
	"strings"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/workload"
)

type Table struct {
	Header []string   `json:"header"`
	Rows   [][]string `json:"rows"`
}
type Summary struct {
	Count int64  `json:"count"`
	Sum   string `json:"sum"`
	Min   string `json:"min,omitempty"`
	Max   string `json:"max,omitempty"`
	Mean  string `json:"mean,omitempty"`
}
type Group struct {
	Key     []string `json:"key"`
	Summary Summary  `json:"summary"`
}

func addSummary(s *Summary, count int64, sum, lo, hi *big.Rat) {
	if count == 0 {
		return
	}
	if s.Count > 0 {
		prior, _ := new(big.Rat).SetString(s.Sum)
		sum = new(big.Rat).Add(sum, prior)
		priorMin, _ := new(big.Rat).SetString(s.Min)
		priorMax, _ := new(big.Rat).SetString(s.Max)
		if priorMin.Cmp(lo) < 0 {
			lo = priorMin
		}
		if priorMax.Cmp(hi) > 0 {
			hi = priorMax
		}
	}
	s.Count += count
	s.Sum, s.Min, s.Max = sum.RatString(), lo.RatString(), hi.RatString()
}

func finishSummary(s *Summary) {
	if s.Count == 0 {
		s.Sum = "0"
		return
	}
	sum, _ := new(big.Rat).SetString(s.Sum)
	s.Mean = sum.Quo(sum, big.NewRat(s.Count, 1)).RatString()
}

func column(header []string, name string) int {
	for i, existing := range header {
		if existing == name {
			return i
		}
	}
	return -1
}
func sortTable(t Table, options SortOptions) error {
	index := column(t.Header, options.Column)
	if index < 0 {
		return workload.ErrInvalid
	}
	if options.Numeric {
		type entry struct {
			row []string
			n   *big.Rat
		}
		values := make([]entry, len(t.Rows))
		for i, row := range t.Rows {
			if index >= len(row) {
				return workload.ErrInvalid
			}
			n, ok := number(row[index])
			if !ok {
				return workload.ErrInvalid
			}
			values[i] = entry{row, n}
		}
		sort.SliceStable(values, func(i, j int) bool {
			cmp := values[i].n.Cmp(values[j].n)
			if options.Descending {
				return cmp > 0
			}
			return cmp < 0
		})
		for i, e := range values {
			t.Rows[i] = e.row
		}
	} else {
		for _, row := range t.Rows {
			if index >= len(row) {
				return workload.ErrInvalid
			}
		}
		sort.SliceStable(t.Rows, func(i, j int) bool {
			cmp := strings.Compare(t.Rows[i][index], t.Rows[j][index])
			if options.Descending {
				return cmp > 0
			}
			return cmp < 0
		})
	}
	return nil
}

type budget int

// Bound allocations before retaining output records.
func (b *budget) consume(v any, limit int) error {
	data, err := json.Marshal(v)
	if err != nil || len(data)+1 > limit-int(*b) {
		return workload.ErrInvalid
	}
	*b += budget(len(data) + 1)
	return nil
}

func runCSV(c Config, src io.Reader) (any, int64, int64, error) {
	limited := &io.LimitedReader{R: src, N: ingest.RecordLimit}
	r := csv.NewReader(bufio.NewReaderSize(limited, 4096))
	header, err := r.Read()
	if err != nil || limited.N == 0 {
		return nil, 0, 0, workload.ErrInvalid
	}
	seen := map[string]bool{}
	for _, name := range header {
		if !field(name) || seen[name] {
			return nil, 0, 0, workload.ErrInvalid
		}
		seen[name] = true
	}
	index := func(name string) int { return column(header, name) }
	required := append([]string{}, c.Fields...)
	required = append(required, c.GroupBy...)
	if c.Column != "" {
		required = append(required, c.Column)
	}
	if c.Sort != nil {
		required = append(required, c.Sort.Column)
	}
	if c.Filter != nil {
		required = append(required, c.Filter.Field)
	}
	for _, e := range c.CSVEdits {
		required = append(required, e.Column)
	}
	for _, name := range required {
		if index(name) < 0 {
			return nil, 0, 0, workload.ErrInvalid
		}
	}
	table := Table{header, [][]string{}}
	if c.Kind == "csv.select" {
		table.Header = c.Fields
	}
	var records, kept int64
	var size budget
	groups := map[string]*Group{}
	for {
		limited.N = ingest.RecordLimit
		row, err := r.Read()
		if err == io.EOF && limited.N > 0 {
			break
		}
		if err != nil || limited.N == 0 {
			return nil, 0, 0, workload.ErrInvalid
		}
		records++
		switch c.Kind {
		case "csv.filter":
			if !match(*c.Filter, row[index(c.Filter.Field)]) {
				continue
			}
		case "csv.select":
			selected := make([]string, 0, len(c.Fields))
			for _, name := range c.Fields {
				selected = append(selected, row[index(name)])
			}
			row = selected
		case "csv.transform":
			for _, e := range c.CSVEdits {
				i := index(e.Column)
				switch e.Action {
				case "trim":
					row[i] = strings.TrimSpace(row[i])
				case "upper":
					row[i] = strings.ToUpper(row[i])
				case "lower":
					row[i] = strings.ToLower(row[i])
				case "replace":
					matches := strings.Count(row[i], e.From)
					if len(row[i])+matches*(len(e.To)-len(e.From)) > MaxResult {
						return nil, 0, 0, workload.ErrInvalid
					}
					row[i] = strings.ReplaceAll(row[i], e.From, e.To)
				}
			}
		case "csv.aggregate", "csv.group":
			key := make([]string, 0, len(c.GroupBy))
			for _, name := range c.GroupBy {
				key = append(key, row[index(name)])
			}
			raw, _ := json.Marshal(key)
			group := groups[string(raw)]
			if group == nil {
				if size.consume(key, MaxResult/2) != nil || len(groups) >= 2048 {
					return nil, 0, 0, workload.ErrInvalid
				}
				group = &Group{Key: key}
				groups[string(raw)] = group
			}
			n, valid := number(strings.TrimSpace(row[index(c.Column)]))
			if !valid {
				return nil, 0, 0, workload.ErrInvalid
			}
			addSummary(&group.Summary, 1, n, n, n)
			continue
		}
		if err := size.consume(row, MaxResult); err != nil {
			return nil, 0, 0, err
		}
		table.Rows = append(table.Rows, row)
		kept++
	}
	switch c.Kind {
	case "csv.sort":
		if err := sortTable(table, *c.Sort); err != nil {
			return nil, 0, 0, err
		}
	case "csv.aggregate":
		summary := Summary{}
		if group := groups["[]"]; group != nil {
			summary = group.Summary
		}
		finishSummary(&summary)
		return summary, records, 1, nil
	case "csv.group":
		return orderedGroups(groups), records, int64(len(groups)), nil
	}
	return table, records, kept, nil
}

func orderedGroups(groups map[string]*Group) []Group {
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]Group, 0, len(keys))
	for _, key := range keys {
		group := groups[key]
		finishSummary(&group.Summary)
		out = append(out, *group)
	}
	return out
}

func equalHeader(a, b []string) bool {
	return slices.Equal(a, b)
}
