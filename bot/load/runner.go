package load

import (
	"log"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

const reportInterval = 10 * time.Second

type spawnNext struct{}
type report struct{}
type listOnline struct{}
type finish struct{}

// seat is one bot to start: its profile and its place in its party.
type seat struct {
	profile config.BotProfile
	member  int
	crew    *crew
}

// Runner starts the bots of a load run at the configured rate, reports the counters, and stops them at the end.
type Runner struct {
	cfg     *config.Bot
	wz      *wz.Resources
	brain   *Brain
	metrics *Metrics
	done    chan<- int
	runID   string
	seats   []seat
	next    int
	bots    []*actor.PID
	started time.Time

	roster *roster

	// activityLog records every bot's activity changes and combatLog every attack and the hunt's choice of it. Each is
	// nil when it cannot be opened; the run goes on without it.
	activityLog, combatLog *runLog
}

// NewRunner starts a load run that lists its bots on the dashboard of the master at master.
func NewRunner(cfg *config.Bot, resources *wz.Resources, brain *Brain, master, token string, done chan<- int) *Runner {
	r := &Runner{cfg: cfg, wz: resources, brain: brain, metrics: NewMetrics(), done: done, runID: bot.NewRunID(resources), roster: newRoster(master, token)}
	var err error
	if r.activityLog, err = newRunLog(cfg.ReportDir, r.runID, "activity"); err != nil {
		log.Printf("load: activity log: %v", err)
	}
	if r.combatLog, err = newRunLog(cfg.ReportDir, r.runID, "combat"); err != nil {
		log.Printf("load: combat log: %v", err)
	}
	crews := make(map[string][]config.BotProfile)
	var names []string
	for _, p := range cfg.Load.Profiles {
		if p.Crew == "" {
			for range p.Count {
				r.seats = append(r.seats, seat{profile: p})
			}
			continue
		}
		if _, ok := crews[p.Crew]; !ok {
			names = append(names, p.Crew)
		}
		crews[p.Crew] = append(crews[p.Crew], p)
	}
	for _, name := range names {
		group := crews[name]
		parties := group[0].Count
		for _, p := range group {
			parties = min(parties, p.Count)
		}
		for range parties {
			team := newCrew(len(group))
			for i, p := range group {
				r.seats = append(r.seats, seat{profile: p, member: i, crew: team})
			}
		}
	}
	return r
}

func (r *Runner) Receive(ctx actor.Context) {
	switch ctx.Message().(type) {
	case *actor.Started:
		r.started = time.Now()
		log.Printf("load %s: %d bots at %.1f/s for %ds", r.runID, len(r.seats), r.cfg.Load.SpawnPerSecond, r.cfg.Load.DurationSec)
		ctx.Send(ctx.Self(), &spawnNext{})
		r.after(ctx, reportInterval, &report{})
		ctx.Send(ctx.Self(), &listOnline{})
		if r.cfg.Load.DurationSec > 0 {
			r.after(ctx, time.Duration(r.cfg.Load.DurationSec)*time.Second, &finish{})
		}
	case *spawnNext:
		r.spawn(ctx)
	case *report:
		log.Printf("load %s +%ds: %s", r.runID, int(time.Since(r.started).Seconds()), r.metrics)
		r.after(ctx, reportInterval, &report{})
	case *listOnline:
		go r.roster.send(r.runID)
		r.after(ctx, rosterInterval, &listOnline{})
	case *finish:
		log.Printf("load %s end: %s", r.runID, r.metrics)
		for _, pid := range r.bots {
			ctx.Stop(pid)
		}
		r.activityLog.close()
		r.combatLog.close()
		r.roster.end(r.runID)
		r.done <- 0
	}
}

func (r *Runner) spawn(ctx actor.Context) {
	if r.next >= len(r.seats) {
		return
	}
	s := r.seats[r.next]
	r.next++
	cfg := r.cfg
	if s.profile.Channel != nil {
		own := *r.cfg
		own.Channel = *s.profile.Channel
		cfg = &own
	}
	b, err := bot.New(cfg, r.runID, r.next)
	if err != nil {
		log.Printf("load: %v", err)
		return
	}
	root := ctx.ActorSystem().Root
	pid := ctx.Spawn(actor.PropsFromProducer(func() actor.Actor {
		return NewBotActor(b, r.wz, s.profile, s.member, s.crew, r.brain, r.metrics, r.activityLog, r.combatLog, r.roster, root)
	}))
	r.bots = append(r.bots, pid)
	gap := time.Second
	if r.cfg.Load.SpawnPerSecond > 0 {
		gap = time.Duration(float64(time.Second) / r.cfg.Load.SpawnPerSecond)
	}
	r.after(ctx, gap, &spawnNext{})
}

func (r *Runner) after(ctx actor.Context, d time.Duration, msg any) {
	self, root := ctx.Self(), ctx.ActorSystem().Root
	time.AfterFunc(d, func() { root.Send(self, msg) })
}
