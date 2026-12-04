package load

import (
	"log"
	"math/rand/v2"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	lua "github.com/yuin/gopher-lua"
)

const tickInterval = 100 * time.Millisecond

type entered struct{ err error }

type packetReceived struct {
	gen    int
	opcode uint16
	body   []byte
}

type disconnected struct {
	gen int
	err error
}

type ticked struct{}

// BotActor plays one bot: it owns the bot state, runs one action at a time, and keeps the routines a client runs
// on its own (mob control, hit reports, regeneration) going beside it.
type BotActor struct {
	b       *bot.Bot
	wz      *wz.Resources
	profile config.BotProfile
	brain   *Brain
	metrics *Metrics
	root    *actor.RootContext
	self    *actor.PID
	stop    chan struct{}
	rng     *rand.Rand
	now     time.Time
	ready   bool
	member  int

	L       *lua.LState
	orders  orders
	notes   []string
	buffs   map[uint32]time.Time
	waiting bool
	fails   map[string]failure
	events  []string

	progress  progress
	crew      *crew
	party     partyStep
	mobs      *mobControl
	body      *body
	exclusive time.Time
	locked    bool
	inPlace   inPlace

	activity    activity
	activityLog *activityLog
	// fullest is the most each rechargeable kind has held. The client leaves the recharge cap to the server
	// (0x62E890), so a mastery bonus past the WZ capacity shows only in the count the server fills in.
	fullest map[uint32]int
}

func NewBotActor(b *bot.Bot, resources *wz.Resources, profile config.BotProfile, member int, team *crew, brain *Brain, metrics *Metrics, activityLog *activityLog, root *actor.RootContext) *BotActor {
	a := &BotActor{
		b:       b,
		wz:      resources,
		profile: profile,
		brain:   brain,
		metrics: metrics,
		root:    root,
		stop:    make(chan struct{}),
		rng:     rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(b.Index))),
		member:  member,
		crew:    team,
		fails:   make(map[string]failure),
		buffs:   make(map[uint32]time.Time),
		fullest: make(map[uint32]int),

		activityLog: activityLog,
	}
	a.progress = newProgress()
	a.mobs = newMobControl(a)
	a.body = newBody(a)
	return a
}

func (a *BotActor) Receive(ctx actor.Context) {
	switch msg := ctx.Message().(type) {
	case *actor.Started:
		a.self = ctx.Self()
		go func() {
			a.root.Send(a.self, &entered{err: a.b.Enter()})
		}()
	case *entered:
		a.enter(msg.err)
	case *packetReceived:
		start := time.Now()
		a.receive(msg)
		a.metrics.spent(&a.metrics.ReadTime, start)
	case *disconnected:
		if msg.gen != a.b.Gen {
			return
		}
		a.metrics.add(&a.metrics.Disconnects, 1)
		log.Printf("%s disconnected: %v", a.b.Name, msg.err)
		a.close()
		ctx.Stop(a.self)
	case *ticked:
		start := time.Now()
		a.tick()
		a.metrics.spent(&a.metrics.TickTime, start)
	case *actor.Stopping:
		a.close()
	}
}

func (a *BotActor) enter(err error) {
	if err != nil {
		a.metrics.add(&a.metrics.LoginFailures, 1)
		log.Printf("%s enter: %v", a.b.Name, err)
		return
	}
	a.metrics.add(&a.metrics.Entered, 1)
	a.b.Listen(func(gen int, opcode uint16, body []byte) {
		a.root.Send(a.self, &packetReceived{gen: gen, opcode: opcode, body: body})
	}, func(gen int, err error) {
		a.root.Send(a.self, &disconnected{gen: gen, err: err})
	})
	a.prepare()
	go func() {
		t := time.NewTicker(tickInterval)
		defer t.Stop()
		for {
			select {
			case <-a.stop:
				return
			case <-t.C:
				a.root.Send(a.self, &ticked{})
			}
		}
	}()
}

func (a *BotActor) close() {
	select {
	case <-a.stop:
	default:
		close(a.stop)
	}
	a.b.Close()
	if a.L != nil {
		a.L.Close()
		a.L = nil
	}
}

func (a *BotActor) receive(msg *packetReceived) {
	if msg.gen != a.b.Gen {
		return
	}
	pkt, err := conn.Decode(msg.opcode, msg.body)
	if err != nil || pkt == nil {
		return
	}
	a.now = time.Now()
	level, exp := a.b.Level, a.b.EXP
	a.b.Update(pkt)
	a.earned(pkt, level, exp)
	switch p := pkt.(type) {
	case *response.UpdateSelfBuff:
		if p.BuffID > 0 {
			a.buffs[uint32(p.BuffID)] = a.now.Add(p.Duration)
			if a.b.Skills[uint32(p.BuffID)] == 0 {
				a.metrics.add(&a.metrics.MateBuffs, 1)
			}
		}
	case *response.Notice:
		a.setupStep(p.Message)
	case *response.Warp:
		a.mobs.clear()
		a.body.warped()
		a.locked = false
		// A ship field asks the state of its ship as it starts (0x50B83B), and shows the ship from the answer.
		if m := a.wz.Maps[a.b.Map]; m != nil && m.FieldType == wz.FieldTypeContiMove && m.ShipKind <= 1 {
			_ = a.b.Send(&request.ShipObject{MapID: a.b.Map, Kind: uint8(m.ShipKind)})
		}
		a.event("warp")
	case *response.InventoryOperation:
		if p.FromDrop {
			a.locked = false
		}
		for _, change := range p.Changes {
			item, ok := a.b.Items[change.InventoryType][change.Slot]
			if !ok {
				continue
			}
			if model := a.wz.Items[item.ItemID]; model != nil && model.GetTraits()&constant.ItemTraitRechargeable != 0 {
				a.fullest[item.ItemID] = max(a.fullest[item.ItemID], int(item.Count))
			}
		}
	case *response.UpdateStats:
		if p.UnlockAction {
			a.locked = false
		}
	case *response.UpdateSkills:
		if p.UnlockAction {
			a.locked = false
		}
	}
	a.receiveParty(pkt)
	a.mobs.receive(pkt)
	a.body.receive(pkt)
	if r := a.orders.running; r != nil {
		r.exec.receive(a, pkt)
	}
}

func (a *BotActor) tick() {
	a.now = time.Now()
	if !a.ready {
		return
	}
	a.publish()
	a.formParty()
	a.spendPoints()
	a.mobs.tick()
	a.body.tick()
	if r := a.orders.running; r != nil {
		switch st := r.exec.tick(a); st.kind {
		case running:
			if len(a.events) == 0 {
				return
			}
		default:
			a.ended(a.orders.finish(st.kind == done), st)
		}
	}
	if len(a.events) == 0 && a.begin(nil) {
		return
	}
	a.decide()
}

// decide asks the brain from a fresh snapshot and puts the plan it answers; a plan the brain keeps runs on.
func (a *BotActor) decide() {
	events := a.events
	a.events = nil
	start := time.Now()
	plan, keep := a.brain.Decide(a, events)
	a.metrics.spent(&a.metrics.DecideTime, start)
	a.metrics.add(&a.metrics.Decisions, 1)
	if keep {
		return
	}
	if a.orders.put(a, plan) {
		a.begin(events)
	}
}

// begin starts the next order of the plan, and reports whether there was one.
func (a *BotActor) begin(events []string) bool {
	ord := a.orders.next(a)
	if ord == nil {
		return false
	}
	a.started(ord.via, ord.reflex, ord.act, events)
	return true
}

// started counts an action as it starts and records the branch that chose it.
func (a *BotActor) started(via string, reflex bool, act *Action, events []string) {
	a.metrics.decided(via)
	a.settle(via, reflex, act, events)
}

// ended counts how an action ended, and blocks it a while when it failed.
func (a *BotActor) ended(act *Action, st status) {
	if st.kind == done {
		a.metrics.add(&a.metrics.ActionsDone, 1)
		return
	}
	a.metrics.add(&a.metrics.ActionsFailed, 1)
	a.metrics.failed(act.Kind + ":" + st.reason)
	a.fail(act.key(), st.reason)
}

func (a *BotActor) event(name string) {
	a.events = append(a.events, name)
}

// lockExclusive starts a request the client allows one at a time: the next waits for the server's answer and gap.
func (a *BotActor) lockExclusive(gap time.Duration) bool {
	if a.locked || a.now.Before(a.exclusive) || a.b.HP == 0 {
		return false
	}
	a.locked, a.exclusive = true, a.now.Add(gap)
	return true
}
