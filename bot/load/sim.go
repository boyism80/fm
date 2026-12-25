package load

import (
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/sim"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

// simStart is the clock a simulated run starts at; every run starts at the same time so a seed plays the same.
var simStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func RunSim(cfg *config.Bot, resources *wz.Resources, brain *Brain) error {
	profiles := min(len(cfg.Load.Profiles), len(cfg.Sim.Tapes))
	if profiles == 0 {
		return fmt.Errorf("sim: no load profile with a tape")
	}
	for town, shops := range brain.world.shops {
		brain.world.shops[town] = slices.DeleteFunc(shops, func(sh shop) bool { return sh.talk })
	}
	lessons, err := sim.ReadLessons(cfg.Sim.BuffTapes, func() (*bot.Bot, error) { return bot.New(cfg, "lessons", 1) })
	if err != nil {
		return err
	}
	seeds := len(cfg.Sim.Seeds)
	runs := make([]simRun, profiles*seeds)
	errs := make([]error, profiles*seeds)
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i := range runs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			runs[i], errs[i] = simulate(cfg, resources, brain, lessons, i/seeds, cfg.Sim.Seeds[i%seeds])
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	columns := []struct {
		name  string
		value func(r simRun) float64
	}{
		{"kills", func(r simRun) float64 { return float64(r.metrics.Kills.Load()) }},
		{"exp(M)", func(r simRun) float64 { return float64(r.metrics.Exp.Load()) / 1e6 }},
		{"attacks", func(r simRun) float64 { return float64(r.metrics.Attacks.Load()) }},
		{"air", func(r simRun) float64 { return float64(r.metrics.AirStrikes.Load()) }},
		{"touches", func(r simRun) float64 { return float64(r.metrics.Hits.Load()) }},
		{"struck", func(r simRun) float64 { return float64(r.metrics.AttackHits.Load()) }},
		{"potions", func(r simRun) float64 { return float64(r.metrics.Potions.Load()) }},
		{"loots", func(r simRun) float64 { return float64(r.metrics.Loots.Load()) }},
		{"deaths", func(r simRun) float64 { return float64(r.metrics.Deaths.Load()) }},
		{"meso(k)", func(r simRun) float64 { return float64(r.earned) / 1e3 }},
		{"petLoots", func(r simRun) float64 { return float64(r.metrics.PetLoots.Load()) }},
	}
	header := "seed"
	for _, c := range columns {
		header += fmt.Sprintf(" %8s", c.name)
	}
	for p := range profiles {
		profile := cfg.Load.Profiles[p]
		log.Printf("sim: profile %d (class %d, level %d, %s)", p, profile.Class, profile.Level, cfg.Sim.Tapes[p])
		log.Printf("sim: %s", header)
		group := runs[p*seeds : (p+1)*seeds]
		for i, r := range group {
			row := fmt.Sprintf("%4d", cfg.Sim.Seeds[i])
			for _, c := range columns {
				row += fmt.Sprintf(" %8.1f", c.value(r))
			}
			log.Printf("sim: %s", row)
		}
		mean, se := "mean", "  se"
		for _, c := range columns {
			var sum, sq float64
			for _, r := range group {
				v := c.value(r)
				sum += v
				sq += v * v
			}
			n := float64(len(group))
			avg := sum / n
			spread := 0.0
			if n > 1 {
				spread = math.Sqrt(max(sq/n-avg*avg, 0) * n / (n - 1) / n)
			}
			mean += fmt.Sprintf(" %8.1f", avg)
			se += fmt.Sprintf(" %8.2f", spread)
		}
		log.Printf("sim: %s", mean)
		log.Printf("sim: %s", se)
	}
	return nil
}

type simRun struct {
	metrics *Metrics
	earned  int64
}

func simulate(cfg *config.Bot, resources *wz.Resources, brain *Brain, lessons *sim.Lessons, p int, seed uint64) (simRun, error) {
	runID := fmt.Sprintf("sim%d-%d", p, seed)
	activityLog, err := newRunLog(cfg.ReportDir, runID, "activity")
	if err != nil {
		log.Printf("sim: activity log: %v", err)
	}
	combatLog, err := newRunLog(cfg.ReportDir, runID, "combat")
	if err != nil {
		log.Printf("sim: combat log: %v", err)
	}
	defer activityLog.close()
	defer combatLog.close()

	started := time.Now()
	s, err := newSimPlay(cfg, resources, brain, lessons, cfg.Load.Profiles[p], cfg.Sim.Tapes[p], runID, seed, activityLog, combatLog)
	if err != nil {
		return simRun{}, err
	}
	if len(cfg.Load.Profiles[p].Skills) > 0 {
		s.respec()
	}
	s.play(time.Duration(cfg.Sim.DurationSec)*time.Second, func() bool { return true })
	unanswered, uncast := s.world.Unanswered()
	log.Printf("sim %s: %s of play in %s, died %v: %s", runID, s.world.Now().Sub(simStart), time.Since(started).Round(time.Millisecond), s.world.Died(), s.bot.metrics)
	log.Printf("sim %s: unanswered %v, uncast skills %v", runID, unanswered, uncast)
	return simRun{metrics: s.bot.metrics, earned: s.world.Earned()}, nil
}

type simPlay struct {
	world *sim.World
	bot   *BotActor
}

func newSimPlay(cfg *config.Bot, resources *wz.Resources, brain *Brain, lessons *sim.Lessons, profile config.BotProfile, tape, runID string, seed uint64, activityLog, combatLog *runLog) (*simPlay, error) {
	b, err := bot.New(cfg, runID, 1)
	if err != nil {
		return nil, err
	}
	me, _ := bot.New(cfg, runID, 1)
	scratch, _ := bot.New(cfg, runID, 1)
	w := sim.New(resources, cfg.Load.Rates, me, seed, simStart, time.Duration(cfg.Sim.LatencyMs)*time.Millisecond)
	b.Attach(w.Link(), w.Now)
	a := NewBotActor(b, resources, profile, 0, nil, brain, NewMetrics(), activityLog, combatLog, newRoster("", ""), nil)
	a.rng = rand.New(rand.NewPCG(seed, uint64(b.Index)))
	w.Listen(func(opcode uint16, body []byte) {
		a.receive(&packetReceived{gen: b.Gen, opcode: opcode, body: body})
	})
	if err := w.Load(tape, scratch); err != nil {
		return nil, err
	}
	for _, entry := range a.carried() {
		var id uint32
		var count int
		if _, err := fmt.Sscanf(entry, "%d:%d", &id, &count); err == nil && !w.Give(id, count) {
			log.Printf("sim %s: no room for %s", runID, entry)
		}
	}
	for _, sale := range a.cash.wants() {
		if !w.Give(sale.ItemID, int(sale.Count)) {
			log.Printf("sim %s: no room for %d", runID, sale.ItemID)
		}
	}
	w.Learn(lessons)
	return &simPlay{world: w, bot: a}, nil
}

func (s *simPlay) play(long time.Duration, each func() bool) {
	w, a := s.world, s.bot
	var tick func()
	tick = func() {
		a.tick()
		w.At(w.Now().Add(a.nextTick()), tick)
	}
	w.At(w.Now().Add(tickInterval), tick)
	w.Every(lootInterval, a.pickUp)

	end := w.Now().Add(long)
	for at := w.Now(); at.Before(end) && !w.Died(); {
		if at = at.Add(time.Second); at.After(end) {
			at = end
		}
		w.Run(at)
		if !each() {
			return
		}
	}
}

func (s *simPlay) respec() {
	a := s.bot
	b := a.b
	levels := make(map[uint32]int)
	skills := a.profile.Skills
	a.profile.Skills = nil
	line := classLine(int(a.profile.Class))
	for id, level := range b.Skills {
		if slices.Contains(line, int(id/10000)) {
			levels[id] = 0
			a.profile.Skills = append(a.profile.Skills, fmt.Sprintf("%d:%d", id, level))
		}
	}
	hadHP, hadMP := a.grown()
	a.profile.Skills = skills
	hp, mp := a.grown()
	for _, entry := range skills {
		var id uint32
		var level int
		if _, err := fmt.Sscanf(entry, "%d:%d", &id, &level); err == nil {
			levels[id] = level
		}
	}
	s.world.Teach(levels, min(int(b.MaxHP)+hp-hadHP, maxHPMP), min(int(b.MaxMP)+mp-hadMP, maxHPMP))
}
