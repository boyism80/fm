package cluster

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boyism80/fm/common/config"
)

const (
	MeasureBuilding = "building"
	MeasureRunning  = "running"
	MeasureStopping = "stopping"
	MeasureDone     = "done"
	MeasureFailed   = "failed"

	// logTail is how many of the last lines a process logged are told when it fails.
	logTail = 20
)

// Measurement is a run of the measure mode started from the dashboard.
type Measurement struct {
	ID         string    `json:"id"`
	State      string    `json:"state"`
	Version    string    `json:"version"`
	Characters int       `json:"characters"`
	BudgetSec  int       `json:"budget_sec"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	Error      string    `json:"error,omitempty"`
}

func (r *Measurement) live() bool {
	return r != nil && r.State != MeasureDone && r.State != MeasureFailed
}

// measuring is the measurement of a master and the measurers that play it.
//
// The code of the bot changes from one measurement to the next while the master and the measurers stay up, so each
// measurement takes the working tree as it starts (stage): the process that picks the runs and keeps what came of them
// runs from it on this machine, and the measurers fetch it and play the runs with it.
type measuring struct {
	config    string
	dir       string
	current   *Measurement
	stop      context.CancelCauseFunc
	proxy     *httputil.ReverseProxy
	measurers []*measurerConn
}

func newMeasuring(config, dir string) measuring {
	s := measuring{config: config, dir: dir}
	s.current = s.last()
	return s
}

func (s *measuring) path(name ...string) string {
	return filepath.Join(append([]string{s.dir}, name...)...)
}

// last is the measurement that ended last, nil where none did.
func (s *measuring) last() *Measurement {
	var last *Measurement
	files, _ := filepath.Glob(filepath.Join(s.dir, "*", "measure.json"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var r Measurement
		if err := json.Unmarshal(data, &r); err == nil && (last == nil || r.StartedAt.After(last.StartedAt)) {
			last = &r
		}
	}
	return last
}

func (m *Master) measurable(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadBot(m.measure.config)
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	type character struct {
		Class uint16 `json:"class"`
		Level uint8  `json:"level"`
	}
	characters := make([]character, len(cfg.Measure.Characters))
	for i, c := range cfg.Measure.Characters {
		characters[i] = character{Class: c.Class, Level: c.Level}
	}
	reply(w, http.StatusOK, map[string]any{"version": cfg.Measure.Version, "characters": characters, "table": m.measure.standings()})
}

// standings is how each character stood as the last measurement of it ended.
func (s *measuring) standings() []json.RawMessage {
	standings := []json.RawMessage{}
	if data, err := os.ReadFile(s.path("table.json")); err == nil {
		if err := json.Unmarshal(data, &standings); err != nil {
			log.Printf("master: %s: %v", s.path("table.json"), err)
		}
	}
	return standings
}

// keep puts the characters of a measurement's report in place of how they stood before.
func (s *measuring) keep(report []byte) error {
	var ended struct {
		Characters []json.RawMessage `json:"characters"`
	}
	if err := json.Unmarshal(report, &ended); err != nil {
		return err
	}
	type character struct {
		Class uint16 `json:"class"`
		Level uint8  `json:"level"`
	}
	measured := make(map[character]bool)
	for _, data := range ended.Characters {
		var c character
		if err := json.Unmarshal(data, &c); err != nil {
			return err
		}
		measured[c] = true
	}
	kept := slices.DeleteFunc(s.standings(), func(data json.RawMessage) bool {
		var c character
		return json.Unmarshal(data, &c) != nil || measured[c]
	})
	data, err := json.Marshal(append(kept, ended.Characters...))
	if err != nil {
		return err
	}
	return os.WriteFile(s.path("table.json"), data, 0o644)
}

type measureRequest struct {
	// Characters are the ones to measure as class:level.
	Characters []string `json:"characters"`
	Version    string   `json:"version"`
	Minutes    int      `json:"minutes"`
}

func (m *Master) startMeasure(w http.ResponseWriter, r *http.Request) {
	var req measureRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.Minutes < 1 || req.Version == "" {
		reply(w, http.StatusBadRequest, map[string]string{"error": "측정 시간과 버전을 넣으세요"})
		return
	}
	cfg, err := config.LoadBot(m.measure.config)
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg.Measure.Version = req.Version
	cfg.Measure.Characters = slices.DeleteFunc(cfg.Measure.Characters, func(c config.MeasureCharacter) bool {
		return !slices.Contains(req.Characters, fmt.Sprintf("%d:%d", c.Class, c.Level))
	})
	if len(cfg.Measure.Characters) == 0 {
		reply(w, http.StatusBadRequest, map[string]string{"error": "측정할 캐릭터를 고르세요"})
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.measure.current.live() {
		reply(w, http.StatusConflict, map[string]string{"error": "이미 진행 중인 측정이 있습니다"})
		return
	}
	if !slices.ContainsFunc(m.measure.measurers, func(a *measurerConn) bool { return !a.lost }) {
		reply(w, http.StatusConflict, map[string]string{"error": "연결된 측정 Agent가 없습니다"})
		return
	}
	id := time.Now().Unix()
	if m.measure.current != nil {
		if last, err := strconv.ParseInt(m.measure.current.ID, 36, 64); err == nil && id <= last {
			id = last + 1
		}
	}
	run := &Measurement{
		ID: strconv.FormatInt(id, 36), State: MeasureBuilding, Version: req.Version, Characters: len(cfg.Measure.Characters),
		BudgetSec: req.Minutes * 60, StartedAt: time.Now(),
	}
	ctx, stop := context.WithCancelCause(context.Background())
	m.measure.current, m.measure.stop, m.measure.proxy = run, stop, nil
	log.Printf("master: measurement %s of %d characters starts", run.ID, run.Characters)
	go func() {
		defer stop(nil)
		err := m.runMeasure(ctx, run, cfg)
		if cause := context.Cause(ctx); err == nil && !errors.Is(cause, context.Canceled) {
			err = cause
		}
		m.endMeasure(run, err)
	}()
	m.broadcast()
	reply(w, http.StatusAccepted, map[string]string{"id": run.ID})
}

func (m *Master) stopMeasure(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.measure.current.live() || m.measure.current.State == MeasureStopping {
		reply(w, http.StatusConflict, map[string]string{"error": "진행 중인 측정이 없습니다"})
		return
	}
	m.measure.current.State = MeasureStopping
	m.measure.stop(nil)
	m.tellMeasurers()
	m.broadcast()
	reply(w, http.StatusAccepted, map[string]string{"state": MeasureStopping})
}

// runMeasure stages the working tree and runs the measurement from it until it ends or ctx does.
func (m *Master) runMeasure(ctx context.Context, run *Measurement, cfg *config.Bot) error {
	stage, err := newStage(m.measure.path(run.ID))
	if err != nil {
		return err
	}
	defer stage.remove()
	if err := stage.fill(ctx, cfg); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	// The process outlives ctx by the report it ends with: it stops when its input closes, as it does too when the
	// master dies.
	planner := exec.Command(stage.program(), "-mode", "measure", "-config", stageConfig, "-wz", stage.wz,
		"-budget", (time.Duration(run.BudgetSec) * time.Second).String(), "-serve", "127.0.0.1:0")
	planner.Dir = stage.bot()
	stdin, err := planner.StdinPipe()
	if err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { stdin.Close() })()
	stdout, err := planner.StdoutPipe()
	if err != nil {
		return err
	}
	file, err := os.Create(m.measure.path(run.ID, "measure.log"))
	if err != nil {
		return err
	}
	defer file.Close()
	tail := &tail{}
	planner.Stderr = io.MultiWriter(file, tail)
	if err := planner.Start(); err != nil {
		return err
	}

	// It writes the address it serves, and as it ends the report.
	out := bufio.NewReader(stdout)
	if addr, err := out.ReadString('\n'); err == nil {
		m.mu.Lock()
		m.measure.proxy = httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: strings.TrimSpace(addr)})
		if run.State == MeasureBuilding {
			run.State = MeasureRunning
		}
		m.tellMeasurers()
		m.broadcast()
		m.mu.Unlock()
	}
	report, _ := io.ReadAll(out)
	if err := planner.Wait(); err != nil {
		return fmt.Errorf("%w\n%s", err, tail)
	}
	return m.measure.keep(report)
}

func (m *Master) endMeasure(run *Measurement, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run.State, run.FinishedAt = MeasureDone, time.Now()
	if err != nil {
		run.State, run.Error = MeasureFailed, err.Error()
	}
	m.measure.proxy = nil
	log.Printf("master: measurement %s ended: %s %s", run.ID, run.State, run.Error)
	data, err := json.MarshalIndent(run, "", "  ")
	if err == nil {
		err = os.WriteFile(m.measure.path(run.ID, "measure.json"), data, 0o644)
	}
	if err != nil {
		log.Printf("master: save measurement %s: %v", run.ID, err)
	}
	m.tellMeasurers()
	m.broadcast()
}

// measureTable is how the characters of the measurement under way stand.
func (m *Master) measureTable(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	proxy := m.measure.proxy
	m.mu.Unlock()
	if proxy == nil {
		reply(w, http.StatusServiceUnavailable, map[string]string{"error": "측정이 아직 준비되지 않았습니다"})
		return
	}
	r.URL.Path = "/table"
	proxy.ServeHTTP(w, r)
}

// play connects a process that plays runs to the one that picks them.
func (m *Master) play(w http.ResponseWriter, r *http.Request) {
	if !m.admits(r, r.Header.Get(TokenHeader)) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	m.mu.Lock()
	proxy := m.measure.proxy
	m.mu.Unlock()
	if proxy == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	r.URL.Path = "/play"
	proxy.ServeHTTP(w, r)
}

func (m *Master) bundle(w http.ResponseWriter, r *http.Request) {
	if !m.admits(r, r.Header.Get(TokenHeader)) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	m.mu.Lock()
	run := m.measure.current
	m.mu.Unlock()
	if !run.live() || run.ID != r.PathValue("id") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	http.ServeFile(w, r, m.measure.path(run.ID, stageBundle))
}

// tail keeps the last lines written to it, or once the process crashes the first of its crash, whose trace runs long.
type tail struct {
	mu      sync.Mutex
	lines   []string
	part    string
	crashed bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(t.part+string(p), "\n")
	t.part = lines[len(lines)-1]
	for _, line := range lines[:len(lines)-1] {
		if !t.crashed && (strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ")) {
			t.crashed, t.lines = true, nil
		}
		t.lines = append(t.lines, line)
	}
	if t.crashed {
		t.lines = slices.Clone(t.lines[:min(len(t.lines), logTail)])
	} else {
		t.lines = slices.Clone(t.lines[max(0, len(t.lines)-logTail):])
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(strings.Join(append(slices.Clone(t.lines), t.part), "\n"))
}
