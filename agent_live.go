package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// The agent's line into an open window. `spline mcp` (the agent's side)
// finds this window by a note in the user's settings folder (port and a
// key) and sends commands to /agent/call; the page takes them from
// /api/agent/next, applies them to the open font as ordinary undo steps,
// and answers through /api/agent/done.

type agentCmd struct {
	ID   int             `json:"id"`
	Op   string          `json:"op"`
	Data json.RawMessage `json:"data,omitempty"`
}

type agentReply struct {
	ID     int             `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type agentHub struct {
	key     string
	queue   chan agentCmd
	mu      sync.Mutex
	next    int
	waiting map[int]chan agentReply
	polled  time.Time // the page last asked for work
}

func newAgentHub() *agentHub {
	return &agentHub{key: newToken(), queue: make(chan agentCmd, 16), waiting: map[int]chan agentReply{}}
}

// liveDir holds one note per open window: the agent reads it to connect.
func liveDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Spline", "live")
}

// announce writes this window's note; the returned function removes it.
func (h *agentHub) announce(port int) func() {
	dir := liveDir()
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return func() {}
	}
	path := filepath.Join(dir, strconv.Itoa(port)+".json")
	b, _ := json.Marshal(map[string]any{"port": port, "key": h.key, "pid": os.Getpid()})
	if os.WriteFile(path, b, 0o600) != nil {
		return func() {}
	}
	return func() { os.Remove(path) }
}

// routes: /agent/* for the agent (its key in X-Spline-Agent) and
// /api/agent/* for the page (behind the window's own key).
func (h *agentHub) routes(mux *http.ServeMux, s *server) {
	agentOnly := func(fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !sameKey(r.Header.Get("X-Spline-Agent"), h.key) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			fn(w, r)
		}
	}
	mux.HandleFunc("/agent/ping", agentOnly(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		file := s.filePath
		s.mu.Unlock()
		h.mu.Lock()
		alive := time.Since(h.polled) < 40*time.Second
		h.mu.Unlock()
		writeJSON(w, map[string]any{"file": file, "pid": os.Getpid(), "page": alive})
	}))
	mux.HandleFunc("/agent/call", agentOnly(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var c agentCmd
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&c); err != nil || c.Op == "" {
			http.Error(w, "bad command", http.StatusBadRequest)
			return
		}
		writeJSON(w, h.call(c))
	}))
	mux.HandleFunc("/api/agent/next", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.polled = time.Now()
		h.mu.Unlock()
		select {
		case c := <-h.queue:
			writeJSON(w, c)
		case <-time.After(25 * time.Second):
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("/api/agent/done", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var rep agentReply
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&rep); err != nil {
			http.Error(w, "bad reply", http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		ch := h.waiting[rep.ID]
		delete(h.waiting, rep.ID)
		h.mu.Unlock()
		if ch != nil {
			ch <- rep
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// call hands a command to the page and waits for its answer.
func (h *agentHub) call(c agentCmd) agentReply {
	h.mu.Lock()
	h.next++
	c.ID = h.next
	ch := make(chan agentReply, 1)
	h.waiting[c.ID] = ch
	h.mu.Unlock()
	drop := func() { h.mu.Lock(); delete(h.waiting, c.ID); h.mu.Unlock() }
	select {
	case h.queue <- c:
	case <-time.After(10 * time.Second):
		drop()
		return agentReply{Error: "the Spline window does not answer (closed, or busy with a dialog)"}
	}
	// A save may wait for the person to answer a question in the window.
	select {
	case rep := <-ch:
		return rep
	case <-time.After(120 * time.Second):
		drop()
		return agentReply{Error: "the Spline window did not finish in time"}
	}
}
