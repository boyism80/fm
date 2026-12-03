package load

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics counts what every bot of a run did, and the nanoseconds the bot actors spent reading packets, ticking
// (deciding included), and deciding; bot actors add to it from their own goroutines.
type Metrics struct {
	Entered       atomic.Int64
	LoginFailures atomic.Int64
	Disconnects   atomic.Int64
	ActionsDone   atomic.Int64
	ActionsFailed atomic.Int64
	Moves         atomic.Int64
	MobMoves      atomic.Int64
	MobActions    atomic.Int64
	Attacks       atomic.Int64
	Kills         atomic.Int64
	Exp           atomic.Int64
	LevelUps      atomic.Int64
	Loots         atomic.Int64
	Hits          atomic.Int64
	AttackHits    atomic.Int64
	Deaths        atomic.Int64
	Potions       atomic.Int64
	Casts         atomic.Int64
	MateBuffs     atomic.Int64
	Sales         atomic.Int64
	Purchases     atomic.Int64

	ReadTime   atomic.Int64
	TickTime   atomic.Int64
	DecideTime atomic.Int64
	Decisions  atomic.Int64

	started  time.Time
	mu       sync.Mutex
	via      map[string]int64
	failures map[string]int64
}

func NewMetrics() *Metrics {
	return &Metrics{started: time.Now(), via: make(map[string]int64), failures: make(map[string]int64)}
}

func (m *Metrics) add(counter *atomic.Int64, n int64) {
	counter.Add(n)
}

// spent adds the time since start to a time counter.
func (m *Metrics) spent(counter *atomic.Int64, start time.Time) {
	counter.Add(int64(time.Since(start)))
}

// decided counts which branch of the brain chose the action.
func (m *Metrics) decided(via string) {
	m.mu.Lock()
	m.via[via]++
	m.mu.Unlock()
}

func (m *Metrics) failed(key string) {
	m.mu.Lock()
	m.failures[key]++
	m.mu.Unlock()
}

func (m *Metrics) String() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "entered=%d loginFail=%d disc=%d done=%d failed=%d moves=%d mobMoves=%d mobActions=%d attacks=%d kills=%d exp=%d levelUps=%d loots=%d hits=%d attackHits=%d deaths=%d potions=%d casts=%d mateBuffs=%d buys=%d sales=%d",
		m.Entered.Load(), m.LoginFailures.Load(), m.Disconnects.Load(), m.ActionsDone.Load(), m.ActionsFailed.Load(),
		m.Moves.Load(), m.MobMoves.Load(), m.MobActions.Load(), m.Attacks.Load(), m.Kills.Load(), m.Exp.Load(), m.LevelUps.Load(), m.Loots.Load(), m.Hits.Load(), m.AttackHits.Load(),
		m.Deaths.Load(), m.Potions.Load(), m.Casts.Load(), m.MateBuffs.Load(), m.Purchases.Load(), m.Sales.Load())
	if bots, secs := m.Entered.Load(), time.Since(m.started).Seconds(); bots > 0 && secs > 0 {
		per := func(c *atomic.Int64) float64 { return float64(c.Load()) / 1e6 / secs / float64(bots) }
		decide := 0.0
		if n := m.Decisions.Load(); n > 0 {
			decide = float64(m.DecideTime.Load()) / 1e3 / float64(n)
		}
		fmt.Fprintf(&sb, " cpu{read:%.3f tick:%.3f decide:%.3f ms/s/bot, decide:%.0fus x%d}", per(&m.ReadTime), per(&m.TickTime), per(&m.DecideTime), decide, m.Decisions.Load())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sb.WriteString(top(" via", m.via))
	sb.WriteString(top(" fail", m.failures))
	return sb.String()
}

func top(label string, counts map[string]int64) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(p, q string) int { return int(counts[q] - counts[p]) })
	if len(keys) > 8 {
		keys = keys[:8]
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s:%d", k, counts[k]))
	}
	return label + "{" + strings.Join(parts, " ") + "}"
}
