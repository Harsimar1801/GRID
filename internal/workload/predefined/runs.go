package predefined

import (
	"bufio"
	"container/heap"
	"context"
	"encoding/json"
	"io"
	"math/big"
	"os"
	"sort"
	"strings"

	"grid.local/grid/internal/workload"
)

// Each section of the scratch file is one ordered run. ReadAt keeps
// independent cursors without requiring one file descriptor per partition.
type entry struct {
	Row    []string `json:",omitempty"`
	Word   string   `json:",omitempty"`
	Count  int64    `json:",omitempty"`
	Group  *Group   `json:",omitempty"`
	key    string
	number *big.Rat
}

func (e *entry) prepare(c Config, col int) error {
	switch c.Kind {
	case "csv.sort":
		if col < 0 || col >= len(e.Row) {
			return workload.ErrInvalid
		}
		e.key = e.Row[col]
		if c.Sort.Numeric {
			n, ok := number(e.key)
			if !ok {
				return workload.ErrInvalid
			}
			e.number = n
		}
	case "csv.group":
		if e.Group == nil {
			return workload.ErrInvalid
		}
		key, _ := json.Marshal(e.Group.Key)
		e.key = string(key)
	default:
		e.key = e.Word
	}
	return nil
}

func compare(a, b entry, c Config) int {
	v := strings.Compare(a.key, b.key)
	if a.number != nil {
		v = a.number.Cmp(b.number)
	}
	if c.Sort != nil && c.Sort.Descending {
		return -v
	}
	return v
}

type cursor struct {
	ordinal int
	reader  *bufio.Reader
	head    entry
}

type runs struct {
	header []string
	file   *os.File
	cfg    Config
	col    int
	active []*cursor
}

func (r *runs) Len() int { return len(r.active) }
func (r *runs) Less(i, j int) bool {
	a, b := r.active[i], r.active[j]
	cmp := compare(a.head, b.head, r.cfg)
	return cmp < 0 || cmp == 0 && a.ordinal < b.ordinal
}
func (r *runs) Swap(i, j int) { r.active[i], r.active[j] = r.active[j], r.active[i] }
func (r *runs) Push(x any)    { r.active = append(r.active, x.(*cursor)) }
func (r *runs) Pop() any {
	i := r.Len() - 1
	x := r.active[i]
	r.active[i] = nil
	r.active = r.active[:i]
	return x
}

func (r *runs) add(part Result, rows [][]string) error {
	var entries []entry
	switch r.cfg.Kind {
	case "csv.sort":
		for _, row := range rows {
			entries = append(entries, entry{Row: row})
		}
	case "csv.group":
		var groups []Group
		if strict(part.Data, &groups) != nil || groups == nil {
			return workload.ErrInvalid
		}
		var total int64
		for i, g := range groups {
			if len(g.Key) != len(r.cfg.GroupBy) || g.Summary.Count <= 0 || merge(&Summary{}, g.Summary) != nil {
				return workload.ErrInvalid
			}
			total += g.Summary.Count
			entries = append(entries, entry{Group: &groups[i]})
		}
		if total != part.Metrics.RecordsIn {
			return workload.ErrInvalid
		}
	case "text.words":
		var words map[string]int64
		if strict(part.Data, &words) != nil || words == nil {
			return workload.ErrInvalid
		}
		var total int64
		for word, n := range words {
			if word == "" || n <= 0 || n > part.Metrics.InputBytes-total {
				return workload.ErrInvalid
			}
			total += n
			entries = append(entries, entry{Word: word, Count: n})
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Word < entries[j].Word })
	}
	if int64(len(entries)) != part.Metrics.RecordsOut {
		return workload.ErrInvalid
	}
	if len(entries) == 0 {
		return nil
	}
	start, err := r.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(r.file)
	enc := json.NewEncoder(w)
	for i := range entries {
		if err := entries[i].prepare(r.cfg, r.col); err != nil {
			return err
		}
		if i > 0 {
			cmp := compare(entries[i-1], entries[i], r.cfg)
			if cmp > 0 || cmp == 0 && r.cfg.Kind != "csv.sort" {
				return workload.ErrInvalid
			}
		}
		if err := enc.Encode(entries[i]); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	end, err := r.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	r.active = append(r.active, &cursor{ordinal: r.Len(), reader: bufio.NewReader(io.NewSectionReader(r.file, start, end-start))})
	return nil
}

func (r *runs) advance(x *cursor) error {
	raw, err := x.reader.ReadBytes('\n')
	if err == io.EOF && len(raw) == 0 {
		return io.EOF
	}
	if err != nil {
		return io.ErrUnexpectedEOF
	}
	x.head = entry{}
	if err = json.Unmarshal(raw, &x.head); err != nil {
		return err
	}
	return x.head.prepare(r.cfg, r.col)
}

func (r *runs) mergeAll(ctx context.Context, emit func(entry) error) error {
	for _, x := range r.active {
		if err := r.advance(x); err != nil {
			return err
		}
	}
	heap.Init(r)
	for r.Len() > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		next := r.active[0].head
		for {
			x := r.active[0]
			if err := r.advance(x); err == io.EOF {
				heap.Pop(r)
			} else if err != nil {
				return err
			} else {
				heap.Fix(r, 0)
			}
			if r.cfg.Kind == "csv.sort" || r.Len() == 0 || r.active[0].head.key != next.key {
				break
			}
			other := r.active[0].head
			if next.Group != nil {
				if err := merge(&next.Group.Summary, other.Group.Summary); err != nil {
					return err
				}
			} else {
				next.Count += other.Count
			}
		}
		if next.Group != nil {
			finishSummary(&next.Group.Summary)
		}
		if err := emit(next); err != nil {
			return err
		}
	}
	return nil
}
