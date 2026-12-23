package cluster

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	codeBundle = "bundle.tar.gz"
	codeFiles  = "files"
	// codeCurrent names the code the master runs, beside the directories of the codes.
	codeCurrent = "current.json"

	maxCode = 1 << 30
)

// code is a code a master holds (Push). Its ID is the sum of its bundle.
type code struct {
	id       string
	dir      string
	manifest *Manifest
	at       time.Time
}

func (c *code) files() string { return filepath.Join(c.dir, codeFiles) }

type codeRow struct {
	ID       string    `json:"id"`
	Revision string    `json:"revision"`
	From     string    `json:"from"`
	At       time.Time `json:"at"`
}

func (c *code) row() *codeRow {
	if c == nil {
		return nil
	}
	return &codeRow{ID: c.id, Revision: c.manifest.Revision, From: c.manifest.From, At: c.at}
}

var errNoCode = errors.New("Master에 봇 코드가 없습니다. 작업 폴더에서 tools\\push-bot.bat으로 보내세요")

// lastCode is the code a master before this one ran from dir, nil where there is none.
func lastCode(dir string) *code {
	data, err := os.ReadFile(filepath.Join(dir, codeCurrent))
	if err != nil {
		return nil
	}
	var row codeRow
	if err := json.Unmarshal(data, &row); err != nil {
		log.Printf("master: %s: %v", codeCurrent, err)
		return nil
	}
	c := &code{id: row.ID, dir: filepath.Join(dir, row.ID), at: row.At}
	if c.manifest, err = readManifest(c.files()); err != nil {
		log.Printf("master: code %s: %v", c.id, err)
		return nil
	}
	return c
}

// takeCode takes a pushed code. What runs goes on with the code it started with, and what starts from then on runs this.
func (m *Master) takeCode(w http.ResponseWriter, r *http.Request) {
	if !m.admits(r, r.Header.Get(TokenHeader)) {
		reply(w, http.StatusForbidden, map[string]string{"error": "토큰이 맞지 않습니다"})
		return
	}
	c, err := m.keepCode(http.MaxBytesReader(w, r.Body, maxCode))
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := json.Marshal(c.row())
	if err == nil {
		err = os.WriteFile(filepath.Join(m.codes, codeCurrent), data, 0o644)
	}
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	m.code = c
	log.Printf("master: runs code %s (%s of %s)", c.id, c.manifest.Revision, c.manifest.From)
	m.tellWorkers()
	m.broadcast()
	reply(w, http.StatusOK, map[string]string{"id": c.id})
}

// keepCode lays a bundle out among the codes.
func (m *Master) keepCode(bundle io.Reader) (*code, error) {
	m.pushing.Lock()
	defer m.pushing.Unlock()
	m.sweepCodes()
	dir, err := os.MkdirTemp(m.codes, "new-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	file, err := os.Create(filepath.Join(dir, codeBundle))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(file, sum), bundle); err != nil {
		return nil, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	c := &code{id: hex.EncodeToString(sum.Sum(nil))[:12], at: time.Now()}
	c.dir = filepath.Join(m.codes, c.id)
	files := filepath.Join(dir, codeFiles)
	if err := unpack(file, files); err != nil {
		return nil, err
	}
	if c.manifest, err = readManifest(files); err != nil {
		return nil, err
	}
	data, err := dataSum(m.wz)
	if err != nil {
		return nil, err
	}
	if data != c.manifest.Data {
		return nil, fmt.Errorf("게임 데이터(wz, drops)가 Master와 다릅니다. 이미지를 다시 배포하세요 (%.12s, Master %.12s)", c.manifest.Data, data)
	}
	if _, err := os.Stat(c.dir); err == nil {
		return c, nil
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	return c, os.Rename(dir, c.dir)
}

// sweepCodes removes the codes that neither run nor are to run.
func (m *Master) sweepCodes() {
	m.mu.Lock()
	used := map[string]bool{codeCurrent: true}
	for _, c := range []*code{m.code, m.suiteCode(), m.measure.code} {
		if c != nil {
			used[c.id] = true
		}
	}
	m.mu.Unlock()
	entries, err := os.ReadDir(m.codes)
	if err != nil {
		log.Printf("master: %v", err)
	}
	for _, entry := range entries {
		if !used[entry.Name()] {
			if err := os.RemoveAll(filepath.Join(m.codes, entry.Name())); err != nil {
				log.Printf("master: %v", err)
			}
		}
	}
}

// suiteCode must be called with mu held. It is the code the agents run suites with: that of the run under way, whatever
// was pushed since.
func (m *Master) suiteCode() *code {
	if m.run != nil && m.run.State != RunDone {
		return m.run.code
	}
	return m.code
}

func (m *Master) bundle(w http.ResponseWriter, r *http.Request) {
	if !m.admits(r, r.Header.Get(TokenHeader)) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	id := r.PathValue("id")
	m.mu.Lock()
	var held *code
	for _, c := range []*code{m.code, m.suiteCode(), m.measure.code} {
		if c != nil && c.id == id {
			held = c
		}
	}
	m.mu.Unlock()
	if held == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	http.ServeFile(w, r, filepath.Join(held.dir, codeBundle))
}

func (m *Master) suites(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	c := m.code
	m.mu.Unlock()
	if c == nil {
		reply(w, http.StatusServiceUnavailable, map[string]string{"error": errNoCode.Error()})
		return
	}
	reply(w, http.StatusOK, map[string]any{"loaded_at": c.at, "suites": c.manifest.Suites})
}
