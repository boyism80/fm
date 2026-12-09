package load

import (
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/sim"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

// simStart is the clock a simulated run starts at; every run starts at the same time so a seed plays the same.
var simStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// RunSim plays the bot of each load profile that has a tape in the config's sim against a server in this process
// (bot/sim), once for each seed, as many at a time as there are CPUs, and writes each run's logs as a load run does,
// under the run ID sim<profile>-<seed>. It reports each profile's runs and their mean with its standard error.
func RunSim(cfg *config.Bot, resources *wz.Resources, brain *Brain) error {
	profiles := min(len(cfg.Load.Profiles), len(cfg.Sim.Tapes))
	if profiles == 0 {
		return fmt.Errorf("sim: no load profile with a tape")
	}
	seeds := len(cfg.Sim.Seeds)
	runs := make([]*Metrics, profiles*seeds)
	errs := make([]error, profiles*seeds)
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i := range runs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			runs[i], errs[i] = simulate(cfg, resources, brain, i/seeds, cfg.Sim.Seeds[i%seeds])
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	columns := []struct {
		name  string
		value func(m *Metrics) float64
	}{
		{"kills", func(m *Metrics) float64 { return float64(m.Kills.Load()) }},
		{"exp(M)", func(m *Metrics) float64 { return float64(m.Exp.Load()) / 1e6 }},
		{"attacks", func(m *Metrics) float64 { return float64(m.Attacks.Load()) }},
		{"air", func(m *Metrics) float64 { return float64(m.AirStrikes.Load()) }},
		{"touches", func(m *Metrics) float64 { return float64(m.Hits.Load()) }},
		{"struck", func(m *Metrics) float64 { return float64(m.AttackHits.Load()) }},
		{"potions", func(m *Metrics) float64 { return float64(m.Potions.Load()) }},
		{"loots", func(m *Metrics) float64 { return float64(m.Loots.Load()) }},
		{"deaths", func(m *Metrics) float64 { return float64(m.Deaths.Load()) }},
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
		for i, m := range group {
			row := fmt.Sprintf("%4d", cfg.Sim.Seeds[i])
			for _, c := range columns {
				row += fmt.Sprintf(" %8.1f", c.value(m))
			}
			log.Printf("sim: %s", row)
		}
		mean, se := "mean", "  se"
		for _, c := range columns {
			var sum, sq float64
			for _, m := range group {
				v := c.value(m)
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

// simulate plays one run: the world makes the recorded character, and the bot then plays at the world's clock, its
// ticks and the world's packets taken in time order on this goroutine, until the run's time is up or it dies.
func simulate(cfg *config.Bot, resources *wz.Resources, brain *Brain, p int, seed uint64) (*Metrics, error) {
	runID := fmt.Sprintf("sim%d-%d", p, seed)
	b, err := bot.New(cfg, runID, 1)
	if err != nil {
		return nil, err
	}
	me, _ := bot.New(cfg, runID, 1)
	scratch, _ := bot.New(cfg, runID, 1)
	w := sim.New(resources, cfg.Load.Rates, me, seed, simStart, time.Duration(cfg.Sim.LatencyMs)*time.Millisecond)
	b.Attach(w.Link(), w.Now)

	metrics := NewMetrics()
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

	a := NewBotActor(b, resources, cfg.Load.Profiles[p], 0, nil, brain, metrics, activityLog, combatLog, newRoster("", ""), nil)
	a.rng = rand.New(rand.NewPCG(seed, uint64(b.Index)))
	w.Listen(func(opcode uint16, body []byte) {
		a.receive(&packetReceived{gen: b.Gen, opcode: opcode, body: body})
	})
	started := time.Now()
	if err := w.Load(cfg.Sim.Tapes[p], scratch); err != nil {
		return nil, err
	}
	w.Every(tickInterval, a.tick)

	end := simStart.Add(time.Duration(cfg.Sim.DurationSec) * time.Second)
	for at := w.Now(); at.Before(end) && !w.Died(); {
		if at = at.Add(time.Second); at.After(end) {
			at = end
		}
		w.Run(at)
	}
	unanswered, uncast := w.Unanswered()
	log.Printf("sim %s: %s of play in %s, died %v: %s", runID, w.Now().Sub(simStart), time.Since(started).Round(time.Millisecond), w.Died(), metrics)
	log.Printf("sim %s: unanswered %v, uncast skills %v", runID, unanswered, uncast)
	return metrics, nil
}
