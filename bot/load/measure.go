package load

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

type huntWay struct {
	Skills string  `json:"skills"`
	Ground uint32  `json:"ground"`
	Refill float64 `json:"refill"`
}

type measured struct {
	Version string `json:"version"`
	Class   uint16 `json:"class"`
	Level   uint8  `json:"level"`
	Tape    string `json:"tape"`
	Order   string `json:"order"`
	huntWay
	MesoTime float64        `json:"meso_time"`
	Seed     uint64         `json:"seed"`
	Play     int            `json:"play,omitempty"`
	Seconds  int            `json:"seconds"`
	Away     int            `json:"away"`
	Exp      int64          `json:"exp"`
	Died     bool           `json:"died"`
	Toll     float64        `json:"toll"`
	Windfall float64        `json:"windfall"`
	Kills    map[uint32]int `json:"kills"`
	Due      float64        `json:"due"`
	Dropped  int            `json:"dropped"`
	Taken    int            `json:"taken"`
	Looted   int64          `json:"looted"`
	UsedUp   int64          `json:"used_up"`
	Attacks  int64          `json:"attacks"`
	Potions  int64          `json:"potions"`
	Touches  int64          `json:"touches"`
	Struck   int64          `json:"struck"`
	Uncast   map[uint32]int `json:"uncast,omitempty"`
}

const deathWay = 60

func (m *measured) rates() (exp, income, spent float64) {
	seconds := float64(m.Seconds)
	if m.Died {
		seconds += deathWay
	}
	if seconds <= 0 {
		return 0, 0, 0
	}
	if m.Dropped > 0 {
		income = m.Due * float64(m.Taken) / float64(m.Dropped)
	}
	return (float64(m.Exp) - m.Windfall - m.Toll) / seconds, income / seconds, float64(m.UsedUp) / seconds
}

type outcome struct {
	n                        int
	exp, from, income, spent float64
	died                     int
}

func (t *outcome) add(m *measured) {
	exp, income, spent := m.rates()
	t.n++
	d := exp - t.exp
	t.exp += d / float64(t.n)
	t.from += d * (exp - t.exp)
	t.income += (income - t.income) / float64(t.n)
	t.spent += (spent - t.spent) / float64(t.n)
	if m.Died {
		t.died++
	}
}

type tried struct {
	outcome
	former  outcome
	running int
	seed    uint64
}

func (t *tried) ran() bool { return t != nil && t.n+t.former.n > 0 }

func (t *tried) weight(s spread) float64 { return float64(t.n) + s.formerly(t.former.n) }

func (t *tried) known() (exp, income, spent float64) {
	share := func(s spread) float64 { return s.formerly(t.former.n) / t.weight(s) }
	e, g := share(expSpread), share(gainSpread)
	return t.exp + e*(t.former.exp-t.exp), t.income + g*(t.former.income-t.income), t.spent + g*(t.former.spent-t.spent)
}

func (t *tried) meso() float64 {
	_, income, spent := t.known()
	return income - spent
}

const evenLoss = 0.05

func (t *tried) pays() bool {
	_, income, spent := t.known()
	return income >= spent*(1-evenLoss)
}

type subject struct {
	config.MeasureCharacter
	ways    []huntWay
	orders  map[string]string
	most    map[uint32]float64
	bar     float64
	tried   map[huntWay]*tried
	runs    int
	settled bool
}

type guess struct{ at, off float64 }

func (g guess) draw(rng *rand.Rand) float64 {
	return g.at + g.off*rng.NormFloat64()
}

func (g guess) over(least float64) float64 {
	return 0.5 * math.Erfc((least-g.at)/g.off/math.Sqrt2)
}

func (g guess) again(running int, weight float64) guess {
	return guess{at: g.at, off: g.off / math.Sqrt(1+float64(running)/weight)}
}

type outlook struct {
	exp, gain guess
	even      float64
	ran       bool
}

func (o outlook) pays() float64 {
	if !o.ran {
		return 1
	}
	return o.gain.over(o.even)
}

type spread struct {
	skills, refill, skillsRefill                           float64
	ground, groundSkills, groundRefill, groundSkillsRefill float64
	run, change                                            float64
}

func (s spread) formerly(n int) float64 {
	if n == 0 {
		return 0
	}
	return s.run / (s.run/float64(n) + s.change)
}

var (
	expSpread  = spread{0.011, 0.091, 0.0014, 0.489, 0.0055, 0.055, 0.0037, 0.0244, 0.01}
	gainSpread = spread{0.03, 0.034, 0.0055, 0.489, 0.012, 0.02, 0.003, 0.02, 0.02}
)

const ceilingPull = 0.5

const leastMeso = 1.0 / 300

const (
	closeCall = 0.05
	unlikely  = 0.2
	sureRuns  = 8
)

type matrix [][]float64

func newMatrix(n int) matrix {
	m := make(matrix, n)
	for i := range m {
		m[i] = make([]float64, n)
	}
	return m
}

func (m matrix) inverse() matrix {
	n := len(m)
	left, right := newMatrix(n), newMatrix(n)
	for i := range m {
		copy(left[i], m[i])
		right[i][i] = 1
	}
	for i := range n {
		pivot := left[i][i]
		for k := range n {
			left[i][k] /= pivot
			right[i][k] /= pivot
		}
		for j := range n {
			by := left[j][i]
			if j == i || by == 0 {
				continue
			}
			for k := range n {
				left[j][k] -= by * left[i][k]
				right[j][k] -= by * right[i][k]
			}
		}
	}
	return right
}

type forecast struct {
	spread  spread
	skills  map[string]int
	refills map[float64]int
	grounds map[uint32]*groundRuns
	sides   []float64
	unsure  matrix
}

type groundRuns struct {
	ways  []huntWay
	found []float64
	held  matrix
}

func (f *forecast) sidesOf(c huntWay) [4]int {
	skills, refill := f.skills[c.Skills], f.refills[c.Refill]
	return [4]int{0, 1 + skills, 1 + len(f.skills) + refill, 1 + len(f.skills) + len(f.refills) + skills*len(f.refills) + refill}
}

func (s spread) shared(x, y huntWay) float64 {
	v := s.ground
	if x.Skills == y.Skills {
		v += s.groundSkills
	}
	if x.Refill == y.Refill {
		v += s.groundRefill
	}
	if x.Skills == y.Skills && x.Refill == y.Refill {
		v += s.groundSkillsRefill
	}
	return v
}

func (s *subject) forecast(spread spread, found func(c huntWay, t *tried) float64) *forecast {
	f := &forecast{spread: spread, skills: make(map[string]int), refills: make(map[float64]int), grounds: make(map[uint32]*groundRuns)}
	for _, c := range s.ways {
		if _, ok := f.skills[c.Skills]; !ok {
			f.skills[c.Skills] = len(f.skills)
		}
		if _, ok := f.refills[c.Refill]; !ok {
			f.refills[c.Refill] = len(f.refills)
		}
		if t := s.tried[c]; t.ran() {
			g := f.grounds[c.Ground]
			if g == nil {
				g = &groundRuns{}
				f.grounds[c.Ground] = g
			}
			g.ways = append(g.ways, c)
			g.found = append(g.found, found(c, t))
		}
	}

	n := 1 + len(f.skills) + len(f.refills) + len(f.skills)*len(f.refills)
	known, toward := newMatrix(n), make([]float64, n)
	for i := range n {
		switch {
		case i == 0:
			known[i][i] = 1e-3
		case i <= len(f.skills):
			known[i][i] = 1 / spread.skills
		case i <= len(f.skills)+len(f.refills):
			known[i][i] = 1 / spread.refill
		default:
			known[i][i] = 1 / spread.skillsRefill
		}
	}
	for _, g := range f.grounds {
		vary := newMatrix(len(g.ways))
		for i, x := range g.ways {
			for j, y := range g.ways {
				vary[i][j] = spread.shared(x, y)
			}
			vary[i][i] += spread.run / s.tried[x].weight(spread)
		}
		g.held = vary.inverse()
		for i, x := range g.ways {
			for j, y := range g.ways {
				for _, a := range f.sidesOf(x) {
					toward[a] += g.held[i][j] * g.found[j]
					for _, b := range f.sidesOf(y) {
						known[a][b] += g.held[i][j]
					}
				}
			}
		}
	}
	f.unsure = known.inverse()
	f.sides = make([]float64, n)
	for i, row := range f.unsure {
		for j, v := range row {
			f.sides[i] += v * toward[j]
		}
	}
	return f
}

func (f *forecast) of(c huntWay) guess {
	at, vary := 0.0, f.spread.shared(c, c)
	sides := make([]float64, len(f.sides))
	for _, a := range f.sidesOf(c) {
		sides[a] = 1
	}
	if g := f.grounds[c.Ground]; g != nil {
		for i, x := range g.ways {
			weight := 0.0
			for j, y := range g.ways {
				weight += g.held[i][j] * f.spread.shared(c, y)
			}
			at += weight * g.found[i]
			vary -= weight * f.spread.shared(c, x)
			for _, a := range f.sidesOf(x) {
				sides[a] -= weight
			}
		}
	}
	for i, x := range sides {
		if x == 0 {
			continue
		}
		at += x * f.sides[i]
		for j, y := range sides {
			vary += x * y * f.unsure[i][j]
		}
	}
	return guess{at: at, off: math.Sqrt(max(vary, 1e-9))}
}

func (s *subject) outlooks() map[huntWay]outlook {
	least := s.bar * leastMeso
	ceiling := func(c huntWay) float64 { return math.Log(max(s.most[c.Ground], 1)) }
	exp := s.forecast(expSpread, func(c huntWay, t *tried) float64 {
		exp, _, _ := t.known()
		return math.Log(max(exp, 1)) - ceilingPull*ceiling(c)
	})
	gain := s.forecast(gainSpread, func(_ huntWay, t *tried) float64 {
		_, income, spent := t.known()
		return math.Log((income + least) / (spent + least))
	})

	out := make(map[huntWay]outlook, len(s.ways))
	for _, c := range s.ways {
		o := outlook{exp: exp.of(c), gain: gain.of(c)}
		o.exp.at += ceilingPull * ceiling(c)
		if t := s.tried[c]; t.ran() {
			_, _, spent := t.known()
			o.ran, o.even = true, math.Log((spent*(1-evenLoss)+least)/(spent+least))
		} else {
			o.exp.at = min(o.exp.at, ceiling(c))
		}
		out[c] = o
	}
	return out
}

func (s *subject) best(looks map[huntWay]outlook, paying bool) (huntWay, bool) {
	var best huntWay
	found := false
	for _, c := range s.ways {
		if t := s.tried[c]; !t.ran() || paying && !t.pays() {
			continue
		}
		if !found || looks[c].exp.at > looks[best].exp.at {
			best, found = c, true
		}
	}
	return best, found
}

func (s *subject) told(looks map[huntWay]outlook, paying bool) bool {
	best, ok := s.best(looks, paying)
	if !ok || s.tried[best].n < sureRuns {
		return false
	}
	least := looks[best].exp.at + math.Log(1+closeCall)
	chances := make(map[uint32]float64)
	for _, c := range s.ways {
		if c == best {
			continue
		}
		chance := looks[c].exp.over(least)
		if paying {
			chance *= looks[c].pays()
		}
		chances[c.Ground] = max(chances[c.Ground], chance)
	}
	any := 0.0
	for _, chance := range chances {
		any += chance
	}
	return any <= unlikely
}

func (s *subject) next(rng *rand.Rand) (huntWay, bool) {
	looks := s.outlooks()
	all, pays := s.told(looks, false), s.told(looks, true)
	s.settled = all && pays
	if s.settled {
		return huntWay{}, false
	}

	paying := all || !pays && s.runs%2 == 1
	var pick huntWay
	top, found := 0.0, false
	for _, c := range s.ways {
		o := looks[c]
		if t := s.tried[c]; t != nil && t.running > 0 {
			if !t.ran() {
				continue
			}
			o.exp, o.gain = o.exp.again(t.running, t.weight(expSpread)), o.gain.again(t.running, t.weight(gainSpread))
		}
		if paying && o.ran && o.gain.draw(rng) < o.even {
			continue
		}
		if exp := o.exp.draw(rng); !found || exp > top {
			pick, top, found = c, exp, true
		}
	}
	return pick, found
}

type measurement struct {
	*Player
	mu       sync.Mutex
	running  int
	kept     int
	landed   *sync.Cond
	rng      *rand.Rand
	store    *os.File
	subjects []*subject
}

var errSettled = errors.New("every character is settled")

func newMeasurement(p *Player) (*measurement, error) {
	m := &measurement{Player: p, rng: rand.New(rand.NewPCG(1, uint64(time.Now().UnixNano())))}
	m.landed = sync.NewCond(&m.mu)
	return m, m.open()
}

func RunMeasure(p *Player, budget time.Duration) error {
	end := time.Now().Add(budget)
	m, err := newMeasurement(p)
	if err != nil {
		return err
	}
	defer m.store.Close()

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	timer := time.AfterFunc(time.Until(end), func() { cancel(context.DeadlineExceeded) })
	defer timer.Stop()
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Go(func() { cancel(m.work(ctx, p.play)) })
	}
	wg.Wait()
	m.report()
	if err := context.Cause(ctx); !errors.Is(err, errSettled) && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

func (m *measurement) work(ctx context.Context, play func(*measured) error) error {
	defer context.AfterFunc(ctx, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.landed.Broadcast()
	})()
	for {
		s, row, err := m.take(ctx)
		if err != nil {
			return err
		}
		err = play(row)
		if err == nil {
			err = m.keep(s, row)
		}
		m.land(s, row, err == nil)
		if err != nil {
			return err
		}
	}
}

func (m *measurement) open() error {
	settings := m.cfg.Measure
	if len(settings.Characters) == 0 || len(settings.Refills) == 0 || settings.Store == "" {
		return fmt.Errorf("measure: no characters, refills or store")
	}
	m.subjects = make([]*subject, len(settings.Characters))
	errs := make([]error, len(settings.Characters))
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, c := range settings.Characters {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			m.subjects[i], errs[i] = m.subject(c)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}

	old, err := os.Open(settings.Store)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		lines := bufio.NewScanner(old)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			row := &measured{}
			if err := json.Unmarshal(lines.Bytes(), row); err != nil {
				log.Printf("measure: a broken line of %s left out: %v", settings.Store, err)
				continue
			}
			for _, s := range m.subjects {
				if s.Class != row.Class || s.Level != row.Level || s.Tape != row.Tape {
					continue
				}
				switch row.Version {
				case settings.Version:
					t := s.of(row.huntWay)
					t.add(row)
					t.seed = max(t.seed, row.Seed)
					s.runs++
				case s.Former:
					s.of(row.huntWay).former.add(row)
				}
			}
		}
		err = lines.Err()
		old.Close()
		if err != nil {
			return err
		}
	}
	m.store, err = os.OpenFile(settings.Store, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	return err
}

func (s *subject) of(c huntWay) *tried {
	t := s.tried[c]
	if t == nil {
		t = &tried{}
		s.tried[c] = t
	}
	return t
}

func (m *measurement) subject(c config.MeasureCharacter) (*subject, error) {
	s := &subject{MeasureCharacter: c, orders: make(map[string]string), most: make(map[uint32]float64), tried: make(map[huntWay]*tried)}
	orders := []config.MeasureOrder{{Name: "own"}}
	for _, class := range classLine(int(c.Class)) {
		orders = append(orders, m.cfg.Measure.Orders[uint16(class)]...)
	}
	var kits []string
	for _, order := range orders {
		profile := config.BotProfile{Class: c.Class, Level: c.Level, Order: order.Steps}
		p, err := newSimPlay(m.cfg, m.resources, m.brain, m.lessons, profile, c.Tape, "measure", 1, nil, nil)
		if err != nil {
			return nil, err
		}
		kit := p.bot.learn()
		skills := strings.Join(kit, " ")
		if name, ok := s.orders[skills]; ok {
			s.orders[skills] = name + "," + order.Name
			continue
		}
		s.orders[skills] = order.Name
		kits = append(kits, skills)
		p.bot.profile.Skills = kit
		p.respec()
		p.world.Run(p.world.Now().Add(time.Second))
		prices := m.brain.world.points
		s.bar = max(s.bar, prices.HP*float64(p.bot.b.MaxHP)+prices.MP*float64(p.bot.b.MaxMP))
		for _, g := range m.brain.world.grounds {
			if g.level > float64(c.Level)+groundsAbove {
				continue
			}
			if exp, _ := p.bot.ceiling(g.mapID, nil, 1); exp > 0 {
				s.most[g.mapID] = max(s.most[g.mapID], exp)
			}
		}
	}
	grounds := make([]uint32, 0, len(s.most))
	for id := range s.most {
		grounds = append(grounds, id)
	}
	slices.Sort(grounds)
	for _, skills := range kits {
		for _, ground := range grounds {
			for _, refill := range m.cfg.Measure.Refills {
				s.ways = append(s.ways, huntWay{Skills: skills, Ground: ground, Refill: refill})
			}
		}
	}
	return s, nil
}

const groundsAbove = 3

func (m *measurement) take(ctx context.Context) (*subject, *measured, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for {
		if ctx.Err() != nil {
			return nil, nil, context.Cause(ctx)
		}
		left := slices.Clone(m.subjects)
		slices.SortStableFunc(left, func(x, y *subject) int { return cmp.Compare(x.runs, y.runs) })
		for _, s := range left {
			if s.settled {
				continue
			}
			if c, ok := s.next(m.rng); ok {
				t := s.of(c)
				t.running++
				t.seed++
				s.runs++
				m.running++
				return s, &measured{
					Version: m.cfg.Measure.Version, Class: s.Class, Level: s.Level, Tape: s.Tape, Order: s.orders[c.Skills], huntWay: c,
					MesoTime: c.Refill / s.bar, Seed: t.seed, Play: cmp.Or(s.PlaySec, m.cfg.Measure.PlaySec),
				}, nil
			}
		}
		if m.running == 0 {
			return nil, nil, errSettled
		}
		m.landed.Wait()
	}
}

func (m *measurement) land(s *subject, row *measured, kept bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.of(row.huntWay).running--
	if !kept {
		s.runs--
	}
	m.running--
	m.landed.Broadcast()
}

func (m *measurement) keep(s *subject, row *measured) error {
	line, err := json.Marshal(row)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s.of(row.huntWay).add(row)
	s.settled = false
	m.kept++
	_, err = m.store.Write(append(line, '\n'))
	return err
}

type MeasureReport struct {
	Kept       int                 `json:"kept"`
	Running    int                 `json:"running"`
	Characters []MeasuredCharacter `json:"characters"`
}

type MeasuredCharacter struct {
	Class   uint16        `json:"class"`
	Level   uint8         `json:"level"`
	Version string        `json:"version"`
	Runs    int           `json:"runs"`
	Former  int           `json:"former"`
	Tried   int           `json:"tried"`
	Ways    int           `json:"ways"`
	Settled bool          `json:"settled"`
	Bar     float64       `json:"bar"`
	Any     []MeasuredWay `json:"any"`
	Pays    []MeasuredWay `json:"pays"`
}

type MeasuredWay struct {
	Ground     uint32  `json:"ground"`
	GroundName string  `json:"ground_name"`
	Refill     float64 `json:"refill"`
	Order      string  `json:"order"`
	Exp        float64 `json:"exp"`
	Off        float64 `json:"off"`
	Meso       float64 `json:"meso"`
	Runs       int     `json:"runs"`
	Former     int     `json:"former"`
	Died       int     `json:"died"`
}

const waysShown = 5

func (s *subject) standing(resources *wz.Resources) MeasuredCharacter {
	c := MeasuredCharacter{Class: s.Class, Level: s.Level, Ways: len(s.ways), Settled: s.settled, Bar: s.bar}
	for _, t := range s.tried {
		if t.ran() {
			c.Tried++
			c.Runs, c.Former = c.Runs+t.n, c.Former+t.former.n
		}
	}
	looks := s.outlooks()
	best := func(paying bool) []MeasuredWay {
		var ways []huntWay
		for _, w := range s.ways {
			if t := s.tried[w]; t.ran() && (!paying || t.pays()) {
				ways = append(ways, w)
			}
		}
		slices.SortFunc(ways, func(x, y huntWay) int { return cmp.Compare(looks[y].exp.at, looks[x].exp.at) })
		rows := make([]MeasuredWay, 0, waysShown)
		for _, w := range ways[:min(len(ways), waysShown)] {
			t := s.tried[w]
			row := MeasuredWay{Ground: w.Ground, Refill: w.Refill, Order: s.orders[w.Skills], Meso: t.meso(), Runs: t.n, Former: t.former.n, Died: t.died}
			row.Exp, _, _ = t.known()
			row.GroundName, _ = resources.GetMapName(w.Ground)
			if t.n > 1 {
				row.Off = math.Sqrt(t.from / float64(t.n-1) / float64(t.n))
			}
			rows = append(rows, row)
		}
		return rows
	}
	c.Any, c.Pays = best(false), best(true)
	return c
}

func (m *measurement) report() *MeasureReport {
	r := m.standings()
	for _, c := range r.Characters {
		log.Printf("measure: class %d level %d: %d runs, %d of %d ways tried, settled %v, a bar %.0f meso", c.Class, c.Level, c.Runs, c.Tried, c.Ways, c.Settled, c.Bar)
		for i, w := range slices.Concat(c.Any, c.Pays) {
			name := "any"
			if i >= len(c.Any) {
				name = "pays"
			}
			log.Printf("measure: %-4s %d refill %-5g exp %.0f +-%.0f meso %.0f runs %d died %d order %s", name, w.Ground, w.Refill, w.Exp, w.Off, w.Meso, w.Runs, w.Died, w.Order)
		}
	}
	return r
}

func (m *measurement) standings() *MeasureReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := &MeasureReport{Kept: m.kept, Running: m.running, Characters: make([]MeasuredCharacter, len(m.subjects))}
	for i, s := range m.subjects {
		r.Characters[i] = s.standing(m.resources)
		r.Characters[i].Version = m.cfg.Measure.Version
	}
	return r
}
