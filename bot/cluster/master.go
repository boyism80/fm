package cluster

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

//go:embed web
var web embed.FS

// Master serves the dashboard, takes agent connections and hands the suites of one run at a time to them, and lists
// the bots that load runs keep online. Agents and load runs run the bots; the master runs none, and holds the code they
// are run from (Push).
type Master struct {
	wz    string
	dir   string
	codes string
	token string
	// pushing is held while a pushed code is laid out.
	pushing   sync.Mutex
	mu        sync.Mutex
	run       *Run
	code      *code
	agents    []*agentConn
	workers   []*workerConn
	nextBase  int
	nextTag   int
	listeners map[chan []byte]bool
	online    map[string]*onlineRun
	measure   measuring
}

// NewMaster makes a master that keeps its runs, its codes and its measurements in dir. The codes must have been pushed with
// the game data at wz.
func NewMaster(wz, dir, token string) (*Master, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if wz, err = filepath.Abs(wz); err != nil {
		return nil, err
	}
	m := &Master{
		wz:        wz,
		dir:       filepath.Join(dir, "runs"),
		codes:     filepath.Join(dir, "codes"),
		token:     token,
		listeners: make(map[chan []byte]bool),
		online:    make(map[string]*onlineRun),
		measure:   newMeasuring(filepath.Join(dir, "measure")),
	}
	m.code = lastCode(m.codes)
	return m, os.MkdirAll(m.codes, 0o755)
}

// ListenAndServe serves the dashboard, which asks for no token, and the agents, workers, load runs and pushes, which need
// it from another machine.
func (m *Master) ListenAndServe(addr string) error {
	files, err := fs.Sub(web, "web")
	if err != nil {
		return err
	}
	static := http.FileServerFS(files)
	mux := http.NewServeMux()
	// Embedded files carry no modification time, so the page would keep a stale copy after a rebuild.
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/suites", m.suites)
	mux.HandleFunc("GET /api/events", m.events)
	mux.HandleFunc("GET /api/runs", m.runs)
	mux.HandleFunc("POST /api/runs", m.start)
	mux.HandleFunc("POST /api/runs/current/stop", m.stop)
	mux.HandleFunc("GET /api/runs/{id}", m.history)
	mux.HandleFunc("POST /api/agents/{id}/quit", m.quit)
	mux.HandleFunc("GET /api/measure", m.measurable)
	mux.HandleFunc("POST /api/measure", m.startMeasure)
	mux.HandleFunc("POST /api/measure/stop", m.stopMeasure)
	mux.HandleFunc("GET /api/measure/table", m.measureTable)
	mux.HandleFunc("GET /ws/agent", m.accept)
	mux.HandleFunc("POST /api/load", m.report)
	mux.HandleFunc("GET /ws/worker", m.acceptWorker)
	mux.HandleFunc("PUT /code", m.takeCode)
	mux.HandleFunc("GET /ws/play", m.play)
	mux.HandleFunc("GET /bundle/{id}", m.bundle)

	go func() {
		for range time.Tick(heartbeatInterval) {
			m.mu.Lock()
			m.broadcast()
			m.mu.Unlock()
		}
	}()
	return http.ListenAndServe(addr, mux)
}

func (m *Master) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	updates := make(chan []byte, 1)
	m.mu.Lock()
	m.listeners[updates] = true
	first := m.state()
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.listeners, updates)
		m.mu.Unlock()
	}()

	fmt.Fprintf(w, "data: %s\n\n", first)
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-updates:
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}

// state must be called with mu held.
func (m *Master) state() []byte {
	agents := make([]agentRow, 0, len(m.agents))
	for _, a := range m.agents {
		agents = append(agents, a.row())
	}
	data, _ := json.Marshal(map[string]any{"now": time.Now(), "run": m.run, "agents": agents, "online": m.onlineRuns(), "measure": m.measure.current, "code": m.code.row(), "workers": m.workerRows()})
	return data
}

// broadcast must be called with mu held. A slow page only misses the states between its reads.
func (m *Master) broadcast() {
	data := m.state()
	for updates := range m.listeners {
		select {
		case <-updates:
		default:
		}
		updates <- data
	}
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
