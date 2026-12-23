package load

import (
	"slices"
	"strings"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/sim"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

// reachWait is how long a run waits for its bot to come to its ground.
const reachWait = 2 * time.Minute

// Player plays the runs of a measurement in the simulator.
type Player struct {
	cfg       *config.Bot
	resources *wz.Resources
	brain     *Brain
	lessons   *sim.Lessons
}

func NewPlayer(cfg *config.Bot, resources *wz.Resources, brain *Brain) (*Player, error) {
	for town, shops := range brain.world.shops {
		brain.world.shops[town] = slices.DeleteFunc(shops, func(sh shop) bool { return sh.talk })
	}
	lessons, err := sim.ReadLessons(cfg.Sim.BuffTapes, func() (*bot.Bot, error) { return bot.New(cfg, "lessons", 1) })
	if err != nil {
		return nil, err
	}
	return &Player{cfg: cfg, resources: resources, brain: brain, lessons: lessons}, nil
}

// play plays the run row names and fills in what came of it.
func (m *Player) play(row *measured) error {
	profile := config.BotProfile{Class: row.Class, Level: row.Level, Ground: row.Ground, MesoTime: row.MesoTime, Skills: strings.Fields(row.Skills)}
	p, err := newSimPlay(m.cfg, m.resources, m.brain, m.lessons, profile, row.Tape, "measure", row.Seed, nil, nil)
	if err != nil {
		return err
	}
	p.respec()

	a := p.bot
	take := func() *measured {
		h := p.world.Haul()
		return &measured{
			Exp: a.metrics.Exp.Load(), Kills: h.Kills, Dropped: h.Dropped, Taken: h.Taken, Looted: h.Looted, UsedUp: h.UsedUp,
			Attacks: a.metrics.Attacks.Load(), Potions: a.metrics.Potions.Load(), Touches: a.metrics.Hits.Load(), Struck: a.metrics.AttackHits.Load(),
		}
	}
	var came, start *measured
	var arrived time.Time
	settle := time.Duration(m.cfg.Measure.SettleSec) * time.Second
	since, away := 0, 0
	began := p.world.Now()
	p.play(reachWait+settle+time.Duration(m.cfg.Measure.PlaySec)*time.Second, func() bool {
		here, now := a.b.Map == row.Ground, p.world.Now()
		switch {
		case came == nil && here:
			came, arrived = take(), now
		case came == nil:
			return now.Sub(began) < reachWait
		case start == nil && now.Sub(arrived) >= settle:
			start = take()
			since, away = 0, 0
		}
		if here {
			since++
		} else {
			away++
		}
		return since+away < m.cfg.Measure.PlaySec || start == nil
	})
	row.Died = p.world.Died()
	if row.Died || start == nil {
		start = came
		since = int(p.world.Now().Sub(arrived).Seconds())
	}
	if came == nil {
		start, since = &measured{}, 0
	}
	last := take()
	row.Seconds, row.Away = since, away
	row.Exp = last.Exp - start.Exp
	row.Dropped, row.Taken = last.Dropped-start.Dropped, last.Taken-start.Taken
	row.Looted, row.UsedUp = last.Looted-start.Looted, last.UsedUp-start.UsedUp
	row.Attacks, row.Potions = last.Attacks-start.Attacks, last.Potions-start.Potions
	row.Touches, row.Struck = last.Touches-start.Touches, last.Struck-start.Struck
	row.Kills = make(map[uint32]int)
	gives := 0.0
	for id, n := range last.Kills {
		if n -= start.Kills[id]; n > 0 {
			row.Kills[id] = n
			mob := m.resources.Monsters[id]
			gives += float64(n) * float64(mob.EXP)
			if mob.Boss {
				row.Windfall += float64(n) * float64(mob.EXP)
				continue
			}
			row.Due += float64(n) * a.mobDrops(id)
		}
	}
	if gives > 0 {
		row.Windfall *= float64(row.Exp) / gives
	}
	if row.Died {
		row.Toll = a.deathExp()
	}
	_, row.Uncast = p.world.Unanswered()
	return nil
}
