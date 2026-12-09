package load

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// runLog is one of the run's records in its report directory, one line each, which all bots write to.
type runLog struct {
	mu   sync.Mutex
	file *os.File
}

func newRunLog(dir, runID, name string) (*runLog, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file, err := os.Create(filepath.Join(dir, runID+"-"+name+".log"))
	if err != nil {
		return nil, err
	}
	return &runLog{file: file}, nil
}

func (l *runLog) write(line string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintln(l.file, line)
}

func (l *runLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.file.Close()
}
