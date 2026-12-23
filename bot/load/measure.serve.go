package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/boyism80/fm/bot/cluster"
)

const (
	// handPing is how often a measurement looks whether a hand is still there, and handLost how long it waits for the
	// answer: a computer that lost its power closes no connection.
	handPing = 10 * time.Second
	handLost = 30 * time.Second
)

// playMessage is every message between a measurement and a hand, a process that plays its runs: the hand's first tells
// how many runs it plays at a time (Slots), and each one after is a run to play, or that run played or failed (Error).
type playMessage struct {
	Slots int       `json:"slots,omitempty"`
	ID    int       `json:"id,omitempty"`
	Run   *measured `json:"run,omitempty"`
	Error string    `json:"error,omitempty"`
}

// served is a measurement whose runs are played by the hands that connect to it.
type served struct {
	*measurement
	ctx context.Context
	end context.CancelCauseFunc
}

// ServeMeasure is RunMeasure with the runs played by the hands (JoinMeasure) that connect to listener, until budget is
// up, stop closes or every character is settled. The runs under way as it ends are dropped.
func ServeMeasure(p *Player, budget time.Duration, listener net.Listener, stop <-chan struct{}) (*MeasureReport, error) {
	m, err := newMeasurement(p)
	if err != nil {
		return nil, err
	}
	defer m.store.Close()
	log.Printf("measure: %d characters ready, waiting for hands on %s", len(m.subjects), listener.Addr())

	s := &served{measurement: m}
	s.ctx, s.end = context.WithCancelCause(context.Background())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /play", s.hand)
	mux.HandleFunc("GET /table", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(m.standings())
	})
	server := &http.Server{Handler: mux}
	defer server.Close()
	go func() { s.end(server.Serve(listener)) }()

	select {
	case <-stop:
		s.end(context.Canceled)
	case <-time.After(budget):
		s.end(context.DeadlineExceeded)
	case <-s.ctx.Done():
	}
	report := m.report()
	switch err := context.Cause(s.ctx); {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, errSettled):
		return report, nil
	default:
		return report, err
	}
}

// hand has a hand play runs for as long as it stays connected.
func (s *served) hand(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	ctx, leave := context.WithCancelCause(s.ctx)
	defer leave(nil)

	var hello playMessage
	if err := wsjson.Read(ctx, conn, &hello); err != nil || hello.Slots < 1 {
		return
	}
	log.Printf("measure: a hand joined with %d slots", hello.Slots)

	waiting := make(map[int]chan playMessage)
	var wg sync.WaitGroup
	for id := 1; id <= hello.Slots; id++ {
		played := make(chan playMessage, 1)
		waiting[id] = played
		wg.Go(func() {
			err := s.work(ctx, func(row *measured) error {
				if err := wsjson.Write(ctx, conn, playMessage{ID: id, Run: row}); err != nil {
					leave(err)
					return err
				}
				select {
				case <-ctx.Done():
					return context.Cause(ctx)
				case msg := <-played:
					if msg.Error != "" {
						err := fmt.Errorf("class %d level %d on %d with seed %d: %s", row.Class, row.Level, row.Ground, row.Seed, msg.Error)
						s.end(err)
						return err
					}
					*row = *msg.Run
					return nil
				}
			})
			// A slot stops with its hand, but a settled measurement and a store that cannot be written end it all.
			if ctx.Err() == nil {
				s.end(err)
			}
		})
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(handPing):
			}
			ping, cancel := context.WithTimeout(ctx, handLost)
			err := conn.Ping(ping)
			cancel()
			if err != nil {
				leave(err)
				return
			}
		}
	}()
	for {
		var msg playMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			leave(err)
			break
		}
		played := waiting[msg.ID]
		if played == nil || msg.Run == nil && msg.Error == "" {
			leave(errors.New("a hand sent what is no run"))
			break
		}
		select {
		case played <- msg:
		case <-ctx.Done():
		}
	}
	wg.Wait()
	log.Printf("measure: a hand left: %v", context.Cause(ctx))
}

// JoinMeasure plays runs for the measurement at url (ServeMeasure), as many at a time as the process may use CPUs, and
// connects again when the connection breaks. Whoever started the process ends it.
func JoinMeasure(p *Player, url, token string) {
	slots := runtime.GOMAXPROCS(0)
	// The runs of a connection that broke still take their CPUs until they end.
	free := make(chan struct{}, slots)
	for {
		err := p.join(url, token, slots, free)
		log.Printf("play: %v; connecting again", err)
		time.Sleep(time.Second)
	}
}

func (p *Player) join(url, token string, slots int, free chan struct{}) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{cluster.TokenHeader: {token}}})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	if err := wsjson.Write(ctx, conn, playMessage{Slots: slots}); err != nil {
		return err
	}
	log.Printf("play: joined %s with %d slots", url, slots)
	for {
		var msg playMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			return err
		}
		if msg.Run == nil {
			return errors.New("the measurement sent no run")
		}
		go func() {
			free <- struct{}{}
			defer func() { <-free }()
			if ctx.Err() != nil {
				return
			}
			if err := p.play(msg.Run); err != nil {
				msg = playMessage{ID: msg.ID, Error: err.Error()}
			}
			_ = wsjson.Write(ctx, conn, msg)
		}()
	}
}
