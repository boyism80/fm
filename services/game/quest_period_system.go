package game

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/boyism80/fm/core"
)

type QuestPeriod struct {
	QuestID uint32
	From    time.Time
	To      time.Time
}

// QuestPeriodSystem holds the periods scripts gave to quests. They replace the period of the quest data.
type QuestPeriodSystem struct {
	server  *core.ServerCore
	mu      sync.RWMutex
	periods map[uint32]QuestPeriod
}

func NewQuestPeriodSystem(server *core.ServerCore) *QuestPeriodSystem {
	return &QuestPeriodSystem{server: server, periods: map[uint32]QuestPeriod{}}
}

func (s *QuestPeriodSystem) Start() error { return nil }
func (s *QuestPeriodSystem) Stop()        {}

func (s *QuestPeriodSystem) Set(period QuestPeriod) {
	s.mu.Lock()
	s.periods[period.QuestID] = period
	s.mu.Unlock()
	s.showAll()
}

func (s *QuestPeriodSystem) Clear(questID uint32) {
	s.mu.Lock()
	delete(s.periods, questID)
	s.mu.Unlock()
	s.showAll()
}

func (s *QuestPeriodSystem) Find(questID uint32) (QuestPeriod, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	period, found := s.periods[questID]
	return period, found
}

func (s *QuestPeriodSystem) Periods() []QuestPeriod {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Collect(maps.Values(s.periods))
}

func (s *QuestPeriodSystem) showAll() {
	for ch := range charactersOn(s.server) {
		ch.listener.OnQuestPeriods(ch)
	}
}
