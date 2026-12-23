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
	MeasurerPlaying = "playing"

	// measurerLost is how long a measurer stays connected without a word: a computer that lost its power closes no
	// connection.
	measurerLost = 30 * time.Second
)

// measurerConn is a measurer (Measurer) as the master knows it.
type measurerConn struct {
	name  string
	host  string
	slots int
	conn  *websocket.Conn
	out   chan Message
	seen  time.Time
	lost  bool
	// played is the measurement the rest is of: how often its bot crashed, whether it cannot play it, and why, by the last
	// of these.
	played  string
	crashes int
	failed  bool
	fault   string
}

// fails reports whether the measurer cannot play the measurement.
func (a *measurerConn) fails(run string) bool {
	return a.failed && a.played == run
}

type measurerRow struct {
	Name    string  `json:"name"`
	Host    string  `json:"host"`
	Slots   int     `json:"slots"`
	State   string  `json:"state"`
	Crashes int     `json:"crashes,omitempty"`
	Fault   string  `json:"fault,omitempty"`
	Seen    float64 `json:"seen"`
}

// playing is the measurement the measurers are to play, empty for none.
func (s *measuring) playing() string {
	if s.current != nil && s.current.State == MeasureRunning {
		return s.current.ID
	}
	return ""
}

func (s *measuring) rows() []measurerRow {
	rows := make([]measurerRow, 0, len(s.measurers))
	for _, a := range s.measurers {
		row := measurerRow{Name: a.name, Host: a.host, Slots: a.slots, State: AgentIdle, Seen: time.Since(a.seen).Seconds()}
		if s.current != nil && a.played == s.current.ID {
			row.Crashes, row.Fault = a.crashes, a.fault
		}
		switch {
		case a.lost:
			row.State = AgentLost
		case s.current != nil && a.fails(s.current.ID):
			row.State = MeasureFailed
		case s.playing() != "":
			row.State = MeasurerPlaying
		}
		rows = append(rows, row)
	}
	return rows
}

// tellMeasurers must be called with mu held. It tells every measurer what to play, whatever it plays now.
func (m *Master) tellMeasurers() {
	for _, a := range m.measure.measurers {
		if !a.lost {
			m.tell(a)
		}
	}
}

// tell must be called with mu held.
func (m *Master) tell(a *measurerConn) {
	select {
	case a.out <- Message{Type: MessageMeasure, Run: m.measure.playing()}:
	default:
		log.Printf("master: measurer %s is not reading; closing it", a.name)
		_ = a.conn.CloseNow()
	}
}

// fault must be called with mu held. A measurement none of the connected measurers can play ends.
func (m *Master) fault(a *measurerConn, msg Message) {
	if a.played != msg.Run {
		a.played, a.crashes = msg.Run, 0
	}
	a.failed, a.fault = msg.Type == MessageMeasureFailed, msg.Error
	if !a.failed {
		a.crashes++
		return
	}
	if m.measure.playing() == msg.Run && !slices.ContainsFunc(m.measure.measurers, func(a *measurerConn) bool { return !a.lost && !a.fails(msg.Run) }) {
		m.measure.stop(errors.New("측정할 수 있는 Agent가 없습니다: " + msg.Error))
	}
}

func (m *Master) acceptMeasurer(w http.ResponseWriter, r *http.Request) {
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

	a := &measurerConn{name: hello.Name, host: hello.Host, slots: hello.Seats, conn: conn, out: make(chan Message, 16), seen: time.Now()}
	m.mu.Lock()
	// One that connects again takes the row it had.
	m.measure.measurers = slices.DeleteFunc(m.measure.measurers, func(old *measurerConn) bool {
		if old.name != a.name || old.host != a.host {
			return false
		}
		a.played, a.crashes, a.failed, a.fault = old.played, old.crashes, old.failed, old.fault
		_ = old.conn.CloseNow()
		return true
	})
	m.measure.measurers = append(m.measure.measurers, a)
	m.tell(a)
	m.broadcast()
	m.mu.Unlock()
	log.Printf("master: measurer %s (%s) joined with %d slots", a.name, a.host, a.slots)
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		a.lost = true
		m.broadcast()
		log.Printf("master: measurer %s left", a.name)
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
		readCtx, cancel := context.WithTimeout(ctx, measurerLost)
		err := wsjson.Read(readCtx, conn, &msg)
		cancel()
		if err != nil {
			return
		}
		m.mu.Lock()
		a.seen = time.Now()
		if msg.Type == MessageMeasureCrashed || msg.Type == MessageMeasureFailed {
			log.Printf("master: measurer %s: %s %s: %s", a.name, msg.Type, msg.Run, msg.Error)
			m.fault(a, msg)
			m.broadcast()
		}
		m.mu.Unlock()
	}
}
