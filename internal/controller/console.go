package controller

import (
	"io"
	"net/http"
	"sync"
	"time"
)

// Only the local console and the packaged desktop origins can read the API.
// A permitted origin still needs the operator token on every request.
func consoleOrigin(origin string) bool {
	switch origin {
	case "http://127.0.0.1:3000", "http://localhost:3000", "http://tauri.localhost", "https://tauri.localhost", "tauri://localhost":
		return true
	}
	return false
}

func operatorOrigin(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Vary", "Origin")
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if !consoleOrigin(origin) {
		problem(w, 403, "PermissionDenied", "origin denied")
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, X-Checksum-SHA256")
	if r.Method == "OPTIONS" {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, Last-Event-ID")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

type Changes struct {
	mu   sync.Mutex
	next chan struct{}
}

func (c *Changes) watch() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.next == nil {
		c.next = make(chan struct{})
	}
	return c.next
}
func (c *Changes) Publish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.next != nil {
		close(c.next)
		c.next = nil
	}
}

func (s *Server) console(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		method(w, "GET")
		return
	}
	section, id := r.PathValue("section"), r.URL.Query().Get("job")
	if section == "events" {
		s.events(w, r)
		return
	}
	if (id != "" || section == "activity") && !validID(id) {
		problem(w, 400, "InvalidArgument", "invalid job id")
		return
	}
	data, err := s.Jobs.Console(r.Context(), section, id)
	result(w, data, err)
}

// Stream invalidations only. A slow reader can miss hints, never execution
// state. Reconnect periodically for fresh authentication and snapshot reads.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	tick := time.NewTicker(8 * time.Second)
	defer tick.Stop()
	msg := "data: refresh\n\n"
	for {
		next := s.Changes.watch()
		if err := rc.SetWriteDeadline(time.Now().Add(12 * time.Second)); err != nil {
			return
		}
		if _, err := io.WriteString(w, msg); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-s.Draining:
			return
		case <-r.Context().Done():
			return
		case <-tick.C:
			msg = ": keepalive\n\n"
		case <-next:
			msg = "data: refresh\n\n"
		}
	}
}
