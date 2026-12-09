package cluster

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

// onlineStale is how long a load run's bots stay listed without a report: a run that is killed sends no last one.
const onlineStale = 10 * time.Second

// onlineRun is the bots a load run last reported.
type onlineRun struct {
	Run  string      `json:"run"`
	At   time.Time   `json:"at"`
	Bots []OnlineBot `json:"bots"`
}

func (m *Master) report(w http.ResponseWriter, r *http.Request) {
	if !m.admits(r, r.Header.Get(TokenHeader)) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var report LoadReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil || report.Run == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if len(report.Bots) == 0 {
		delete(m.online, report.Run)
	} else {
		m.online[report.Run] = &onlineRun{Run: report.Run, At: time.Now(), Bots: report.Bots}
	}
	m.broadcast()
	w.WriteHeader(http.StatusNoContent)
}

// onlineRuns must be called with mu held. It drops the runs that stopped reporting.
func (m *Master) onlineRuns() []*onlineRun {
	runs := make([]*onlineRun, 0, len(m.online))
	for id, run := range m.online {
		if time.Since(run.At) > onlineStale {
			delete(m.online, id)
			continue
		}
		runs = append(runs, run)
	}
	slices.SortFunc(runs, func(a, b *onlineRun) int { return strings.Compare(a.Run, b.Run) })
	return runs
}
