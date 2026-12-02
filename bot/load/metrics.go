package load

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Metrics counts what every bot of a run did; bot actors add to it from their own goroutines.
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

	mu       sync.Mutex
	via      map[string]int64
	failures map[string]int64
}

func NewMetrics() *Metrics {
	return &Metrics{via: make(map[string]int64), failures: make(map[string]int64)}
}

func (m *Metrics) add(counter *atomic.Int64, n int64) {
	counter.Add(n)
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
