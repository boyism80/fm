package core

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/boyism80/fm/core/clock"
)

// Tape writes the packets of one client as a load bot's tape does, from the client's side: one line each, the time in
// Unix milliseconds, "in" for what the server sends and "out" for what the client sends, the opcode, and the body in
// hex. The bot reads a player's tape as it reads its own.
type Tape struct {
	mu   sync.Mutex
	f    *os.File
	path string
}

func OpenTape(path string) (*Tape, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &Tape{f: f, path: path}, nil
}

func (t *Tape) Path() string {
	return t.path
}

func (t *Tape) Write(in bool, opcode uint16, body []byte) {
	way := "out"
	if in {
		way = "in"
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.f == nil {
		return
	}
	_, _ = fmt.Fprintf(t.f, "%d %s %04x %s\n", clock.Now().UnixMilli(), way, opcode, hex.EncodeToString(body))
}

func (t *Tape) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.f == nil {
		return
	}
	_ = t.f.Close()
	t.f = nil
}
