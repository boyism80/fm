package cluster

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	WorkerWorking = "working"
	WorkerFailed  = "failed"

	// workerLost is how long a worker stays connected without a word: a computer that lost its power closes no connection.
	workerLost = 30 * time.Second
)

// workerConn is a worker (Worker) as the master knows it.
type workerConn struct {
	job   string
	name  string
	host  string
	slots int
	conn  *websocket.Conn
	out   chan Message
	seen  time.Time
	lost  bool
	// worked is the work the rest is of: how often its bot crashed, whether it cannot do it, and why, by the last of these.
	worked  Work
	crashes int
	unfit   bool
	fault   string
}

// fails reports whether the worker cannot do the work.
func (a *workerConn) fails(work Work) bool {
	return a.unfit && a.worked == work
}

type workerRow struct {
	Job     string  `json:"job"`
	Name    string  `json:"name"`
	Host    string  `json:"host"`
	Slots   int     `json:"slots"`
	State   string  `json:"state"`
	Crashes int     `json:"crashes,omitempty"`
	Fault   string  `json:"fault,omitempty"`
	Seen    float64 `json:"seen"`
}

// work must be called with mu held. It is what the workers of a job are to do.
func (m *Master) work(job string) Work {
	c, run := m.suiteCode(), ""
	if job == JobMeasure {
		c, run = nil, m.measure.running()
		if run != "" {
			c = m.measure.code
		}
	}
	if c == nil {
		return Work{}
	}
	return Work{Code: c.id, Run: run}
}

// workerRows must be called with mu held. The faults of a measurement stay shown after it ended.
func (m *Master) workerRows() []workerRow {
	rows := make([]workerRow, 0, len(m.workers))
	for _, a := range m.workers {
		work := m.work(a.job)
		row := workerRow{Job: a.job, Name: a.name, Host: a.host, Slots: a.slots, State: AgentIdle, Seen: time.Since(a.seen).Seconds()}
		shown := a.worked == work
		if a.job == JobMeasure {
			shown = m.measure.current != nil && a.worked.Run == m.measure.current.ID
		}
		if shown {
			row.Crashes, row.Fault = a.crashes, a.fault
		}
		switch {
		case a.lost:
			row.State = AgentLost
		case shown && a.unfit:
			row.State = WorkerFailed
		case work != (Work{}):
			row.State = WorkerWorking
		}
		rows = append(rows, row)
	}
	return rows
}

// tellWorkers must be called with mu held. It tells every worker what to run, whatever it runs now.
func (m *Master) tellWorkers() {
	for _, a := range m.workers {
		if !a.lost {
			m.tell(a)
		}
	}
}

// tell must be called with mu held.
func (m *Master) tell(a *workerConn) {
	select {
	case a.out <- Message{Type: MessageWork, Work: m.work(a.job)}:
	default:
		log.Printf("master: worker %s is not reading; closing it", a.name)
		_ = a.conn.CloseNow()
	}
}

// fault must be called with mu held. A measurement none of the connected workers can play ends.
func (m *Master) fault(a *workerConn, msg Message) {
	if a.worked != msg.Work {
		a.worked, a.crashes = msg.Work, 0
	}
	a.unfit, a.fault = msg.Type == MessageUnfit, msg.Error
	if !a.unfit {
		a.crashes++
		return
	}
	if a.job == JobMeasure && msg.Work == m.work(JobMeasure) && !m.canMeasure(msg.Work) {
		m.measure.stop(errors.New("측정할 수 있는 Agent가 없습니다: " + msg.Error))
	}
}

// canMeasure must be called with mu held. It reports whether a worker is there that can do the work.
func (m *Master) canMeasure(work Work) bool {
	return slices.ContainsFunc(m.workers, func(a *workerConn) bool { return a.job == JobMeasure && !a.lost && !a.fails(work) })
}

func (m *Master) acceptWorker(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	ctx := r.Context()

	var hello Message
	helloCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = wsjson.Read(helloCtx, conn, &hello)
	cancel()
	if err != nil || hello.Type != MessageHello || hello.Name == "" {
		return
	}
	if !m.admits(r, hello.Token) {
		_ = wsjson.Write(ctx, conn, Message{Type: MessageRefused, Error: "토큰이 맞지 않거나 토큰 없이 외부에서 연결했습니다"})
		return
	}

	a := &workerConn{job: hello.Job, name: hello.Name, host: hello.Host, slots: hello.Seats, conn: conn, out: make(chan Message, 16), seen: time.Now()}
	m.mu.Lock()
	// One that connects again takes the row it had. The host of a pod is new each time, so it does not tell them apart.
	m.workers = slices.DeleteFunc(m.workers, func(old *workerConn) bool {
		if old.name != a.name || old.job != a.job {
			return false
		}
		a.worked, a.crashes, a.unfit, a.fault = old.worked, old.crashes, old.unfit, old.fault
		_ = old.conn.CloseNow()
		return true
	})
	m.workers = append(m.workers, a)
	m.tell(a)
	m.broadcast()
	m.mu.Unlock()
	log.Printf("master: %s worker %s (%s) joined with %d slots", a.job, a.name, a.host, a.slots)
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		a.lost = true
		m.broadcast()
		log.Printf("master: worker %s left", a.name)
	}()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-a.out:
				if err := wsjson.Write(ctx, conn, msg); err != nil {
					_ = conn.CloseNow()
					return
				}
			}
		}
	}()
	for {
		var msg Message
		readCtx, cancel := context.WithTimeout(ctx, workerLost)
		err := wsjson.Read(readCtx, conn, &msg)
		cancel()
		if err != nil {
			return
		}
		m.mu.Lock()
		a.seen = time.Now()
		if msg.Type == MessageCrashed || msg.Type == MessageUnfit {
			log.Printf("master: worker %s: %s %+v: %s", a.name, msg.Type, msg.Work, msg.Error)
			m.fault(a, msg)
			m.broadcast()
		}
		m.mu.Unlock()
	}
}
