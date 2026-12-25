package game

import (
	"sync"
	"time"

	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/core/clock"
)

// WeekdaySystem tells the clients the day of the week, which some equipment is drawn by.
type WeekdaySystem struct {
	server  *core.ServerCore
	mu      sync.Mutex
	shown   time.Weekday
	next    *time.Timer
	stopped bool
}

func NewWeekdaySystem(server *core.ServerCore) *WeekdaySystem {
	return &WeekdaySystem{server: server, shown: Weekday()}
}

func Weekday() time.Weekday {
	return clock.Now().In(time.Local).Weekday()
}

func (s *WeekdaySystem) Start() error {
	s.Refresh()
	return nil
}

func (s *WeekdaySystem) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	if s.next != nil {
		s.next.Stop()
	}
}

// Refresh runs at every midnight and whenever the server clock is set, which moves the next midnight.
func (s *WeekdaySystem) Refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	if s.next != nil {
		s.next.Stop()
	}
	now := clock.Now().In(time.Local)
	midnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.Local)
	s.next = time.AfterFunc(midnight.Sub(now), s.Refresh)

	if now.Weekday() == s.shown {
		return
	}
	s.shown = now.Weekday()
	for ch := range charactersOn(s.server) {
		ch.listener.OnWeekday(ch, s.shown)
	}
}
