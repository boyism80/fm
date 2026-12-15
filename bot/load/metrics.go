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
	WalkStrikes   atomic.Int64
	AirStrikes    atomic.Int64
	SummonAttacks atomic.Int64
	Leaps         atomic.Int64
	Teleports     atomic.Int64
	Kills         atomic.Int64
	Exp           atomic.Int64
	LevelUps      atomic.Int64
	Loots         atomic.Int64
	PetLoots      atomic.Int64
	Hits          atomic.Int64
	AttackHits    atomic.Int64
	KnockFalls    atomic.Int64
	Dodges        atomic.Int64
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
	attacks  map[uint32]*attackTally
	choices  choiceTally
	times    map[string]time.Duration
}

// attackTally sums a skill's attacks: how many went out, the mobs they hit, and the damage they dealt of the most
// they do.
type attackTally struct {
	n, targets  int64
	dealt, most float64
}

// choiceTally sums the hunt's choices of attack: how many, how many were the best, and the exp a second the attacks
// chosen and the best ones earn.
type choiceTally struct {
	n, best     int64
	rate, ideal float64
}

func NewMetrics() *Metrics {
	return &Metrics{started: time.Now(), via: make(map[string]int64), failures: make(map[string]int64), attacks: make(map[uint32]*attackTally),
		times: make(map[string]time.Duration)}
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

// attacked tallies an attack of the skill on targets mobs that dealt of the most it does.
func (m *Metrics) attacked(skill uint32, targets int, dealt, most float64) {
	m.mu.Lock()
	t := m.attacks[skill]
	if t == nil {
		t = &attackTally{}
		m.attacks[skill] = t
	}
	t.n, t.targets, t.dealt, t.most = t.n+1, t.targets+int64(targets), t.dealt+dealt, t.most+most
	m.mu.Unlock()
}

// passed adds time a bot spent on kind (pastimes).
func (m *Metrics) passed(kind string, took time.Duration) {
	m.mu.Lock()
	m.times[kind] += took
	m.mu.Unlock()
}

// reviewed tallies a choice of the hunt whose attack earns rate a second where the best earns ideal.
func (m *Metrics) reviewed(rate, ideal float64) {
	m.mu.Lock()
	m.choices.n++
	if rate >= ideal {
		m.choices.best++
	}
	m.choices.rate += rate
	m.choices.ideal += ideal
	m.mu.Unlock()
}

func (m *Metrics) String() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "entered=%d loginFail=%d disc=%d done=%d failed=%d moves=%d mobMoves=%d mobActions=%d attacks=%d walkStrikes=%d airStrikes=%d summonAttacks=%d leaps=%d teleports=%d kills=%d exp=%d levelUps=%d loots=%d petLoots=%d hits=%d attackHits=%d knockFalls=%d dodges=%d deaths=%d potions=%d casts=%d mateBuffs=%d buys=%d sales=%d",
		m.Entered.Load(), m.LoginFailures.Load(), m.Disconnects.Load(), m.ActionsDone.Load(), m.ActionsFailed.Load(),
		m.Moves.Load(), m.MobMoves.Load(), m.MobActions.Load(), m.Attacks.Load(), m.WalkStrikes.Load(), m.AirStrikes.Load(), m.SummonAttacks.Load(), m.Leaps.Load(), m.Teleports.Load(), m.Kills.Load(), m.Exp.Load(), m.LevelUps.Load(), m.Loots.Load(), m.PetLoots.Load(), m.Hits.Load(), m.AttackHits.Load(), m.KnockFalls.Load(), m.Dodges.Load(),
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
	skills := make([]uint32, 0, len(m.attacks))
	for skill := range m.attacks {
		skills = append(skills, skill)
	}
	slices.SortFunc(skills, func(p, q uint32) int { return int(m.attacks[q].n - m.attacks[p].n) })
	parts := make([]string, 0, len(skills))
	for _, skill := range skills {
		t := m.attacks[skill]
		share := 0.0
		if t.most > 0 {
			share = t.dealt / t.most * 100
		}
		parts = append(parts, fmt.Sprintf("%d:x%d/%.1f/%.0f%%", skill, t.n, float64(t.targets)/float64(t.n), share))
	}
	sb.WriteString(" strike{" + strings.Join(parts, " ") + "}")
	if c := m.choices; c.n > 0 && c.ideal > 0 {
		fmt.Fprintf(&sb, " choice{x%d best:%.0f%% loss:%.0f%%}", c.n, float64(c.best)/float64(c.n)*100, (1-c.rate/c.ideal)*100)
	}
	var total time.Duration
	for _, took := range m.times {
		total += took
	}
	if total > 0 {
		parts = parts[:0]
		for _, k := range pastimes {
			parts = append(parts, fmt.Sprintf("%s:%.0f%%", k, m.times[k].Seconds()/total.Seconds()*100))
		}
		sb.WriteString(" time{" + strings.Join(parts, " ") + "}")
	}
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
