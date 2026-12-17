package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"grid.local/grid/internal/monitor"
)

// A subscriber holds no SQL connection between pages. Durable cursors
// survive controller restarts and do not require a shared in-memory hub.
func (s *Server) executionEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, "GET")
		return
	}
	job, task := r.PathValue("job"), r.PathValue("id")
	if !validID(job) || !validID(task) {
		problem(w, 400, "InvalidArgument", "invalid job or task")
		return
	}
	var cursor int64
	if ids := r.Header.Values("Last-Event-ID"); len(ids) > 0 {
		n, err := strconv.ParseInt(ids[0], 10, 64)
		if len(ids) != 1 || err != nil || n < 0 {
			problem(w, 400, "InvalidArgument", "invalid event cursor")
			return
		}
		cursor = n
	}
	rc := http.NewResponseController(w)
	sendFrame := func(name string, id int64, data []byte) bool {
		if rc.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil {
			return false
		}
		_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, name, data)
		return err == nil && rc.Flush() == nil
	}
	first := true
	nextPing := time.Now()
	for r.Context().Err() == nil {
		check, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		page, err := s.Jobs.ExecutionPage(check, job, task, cursor)
		cancel()
		if err != nil {
			if first {
				rpcError(w, failure(err))
			}
			return
		}
		if first {
			if cursor > page.Head {
				problem(w, 409, "InvalidArgument", "event cursor ahead of task")
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Accel-Buffering", "no")
			first = false
		}
		gap := func(to int64) bool {
			if to <= cursor {
				return true
			}
			data, _ := json.Marshal(map[string]int64{"from": cursor + 1, "to": to})
			cursor = to
			return sendFrame("gap", cursor, data)
		}
		for _, raw := range page.Rows {
			var item struct {
				Seq int64 `json:"seq"`
			}
			if json.Unmarshal(raw, &item) != nil || item.Seq <= cursor || !gap(item.Seq-1) || !sendFrame("execution", item.Seq, raw) {
				return
			}
			cursor = item.Seq
		}
		if len(page.Rows) == monitor.PageSize {
			continue
		}
		if !gap(page.Head) {
			return
		}
		terminal := page.State == "completed" || page.State == "failed" || page.State == "cancelled"
		if terminal || len(page.Rows) > 0 || time.Now().After(nextPing) {
			data, _ := json.Marshal(map[string]string{"state": page.State})
			kind := "snapshot"
			if terminal {
				kind = "end"
			}
			if !sendFrame(kind, cursor, data) || terminal {
				return
			}
			nextPing = time.Now().Add(5 * time.Second)
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.Draining:
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
