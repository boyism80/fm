package load

import (
	"log"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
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

type lootTicked struct{}

type BotActor struct {
	b         *bot.Bot
	moves     int
	measured  *charStats
	later     *BotActor
	pointPaid *pointTimes
	ranked    []uint32
	rankedOn  uint32
	wz        *wz.Resources
	profile   config.BotProfile
	brain     *Brain
	metrics   *Metrics
	root      *actor.RootContext
	self      *actor.PID
	stop      chan struct{}
	retick    chan time.Duration
	woken     time.Time
	rng       *rand.Rand
	now       time.Time
	ready     bool
	member    int

	L         *lua.LState
	orders    orders
	notes     []string
	buffs     map[uint32]*buff
	waiting   bool
	fails     map[string]failure
	events    []string
	skillRows map[uint32]lua.LValue

	progress progress
	ledger   ledger
	crew     *crew
	party    partyStep
	mobs     *mobControl
	body     *body
	loot     *looter
	pet      *pet
	cash     *cashShop
	// held is the keydown attack the bot holds (UserLocal +0x1C40), nil when none.
	held *keyDown
	// exclusive is when the last request the client sends one at a time went, and locked is whether the server has yet
	// to answer it; claimed is whether one was refused since the last tick and waits for its turn (lockExclusive).
	exclusive time.Time
	locked    bool
	claimed   bool
	// lines are the shares of HP and MP under which the hunt asks the brain again, as the brain last told them
	// (brain.lua lines), 0 for none; with them the HP line where no blow lands (hpFloor) and the HP kept above the
	// hardest blow (hpRoom).
	lines struct{ hp, mp, hpFloor, hpRoom float64 }
	// drank is when the bot last used an item.
	drank   time.Time
	inPlace inPlace
	// acting is when the action of the last attack sent ends; the client starts no attack or jump before it, whatever
	// order made the attack (Avatar_GetOneTimeAction 0x44364A).
	acting time.Time
	// slide is the slide the last attack sent gives the character from slid on (bot.Strike).
	slid  time.Time
	slide []bot.Slip
	// shoves is when the swings that shove mobs may go again after a Rush that hit (UserLocal_TryNormalAttack
	// 0x7A96FE, checked at 0x7A7A7D).
	shoves time.Time
	// final is the Final Attack the last attack rolled, until it goes out (following); nil for none.
	final *finalSwing
	// played is when the other clients finish playing the moves the bot sent. They queue a character's paths and
	// play them in turn (MovePath_Decode 0x5C8396), so a move sent now plays from then on, and the character is where
	// the last one ends only from then.
	played time.Time
	// trail is where the moves sent put the character and when, up to played (place).
	trail []footstep

	activity    activity
	activityLog *runLog
	combatLog   *runLog
	roster      *roster
	ground      uint32
	potions     float64
	strikers    []uint32
	listed      time.Time
	fullest     map[uint32]int
	paid        map[uint32]int
	today       daySales
	summons     map[uint32]*summon
	chase       struct {
		key   string
		since time.Time
	}
}

func NewBotActor(b *bot.Bot, resources *wz.Resources, profile config.BotProfile, member int, team *crew, brain *Brain, metrics *Metrics, activityLog, combatLog *runLog, roster *roster, root *actor.RootContext) *BotActor {
	a := &BotActor{
		b:       b,
		wz:      resources,
		profile: profile,
		brain:   brain,
		metrics: metrics,
		root:    root,
		stop:    make(chan struct{}),
		retick:  make(chan time.Duration, 1),
		rng:     rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(b.Index))),
		member:  member,
		crew:    team,
		fails:   make(map[string]failure),
		buffs:   make(map[uint32]*buff),
		fullest: make(map[uint32]int),
		paid:    make(map[uint32]int),
		summons: make(map[uint32]*summon),

		activityLog: activityLog,
		combatLog:   combatLog,
		roster:      roster,
	}
	a.progress = newProgress()
	a.mobs = newMobControl(a)
	a.body = newBody(a)
	a.loot = newLooter(a)
	a.pet = newPet(a)
	a.cash = newCashShop(a)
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
		// The connection a trip to the cash shop replaces closes on purpose.
		if msg.gen != a.b.Gen || a.cash.moving() {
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
		select {
		case a.retick <- a.nextTick():
		default:
		}
	case *lootTicked:
		a.pickUp()
	case *cashMoved:
		if msg.err != nil {
			a.metrics.add(&a.metrics.Disconnects, 1)
			log.Printf("%s cash shop trip: %v", a.b.Name, msg.err)
			a.close()
			ctx.Stop(a.self)
			return
		}
		a.cash.moved()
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
	a.listen()
	a.prepare()
	go func() {
		t, loot := time.NewTimer(tickInterval), time.NewTicker(lootInterval)
		defer t.Stop()
		defer loot.Stop()
		for {
			select {
			case <-a.stop:
				return
			case <-t.C:
				a.root.Send(a.self, &ticked{})
			case d := <-a.retick:
				t.Reset(d)
			case <-loot.C:
				a.root.Send(a.self, &lootTicked{})
			}
		}
	}()
}

func (a *BotActor) listen() {
	a.b.Listen(func(gen int, opcode uint16, body []byte) {
		a.root.Send(a.self, &packetReceived{gen: gen, opcode: opcode, body: body})
	}, func(gen int, err error) {
		a.root.Send(a.self, &disconnected{gen: gen, err: err})
	})
}

func (a *BotActor) close() {
	select {
	case <-a.stop:
	default:
		close(a.stop)
	}
	a.roster.remove(a.b.Name)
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
	a.now = a.b.Now()
	level, exp := a.b.Level, a.b.EXP
	a.bookDrop(pkt)
	a.b.Update(pkt)
	a.measured, a.ranked = nil, nil
	a.earned(pkt, level, exp)
	switch p := pkt.(type) {
	case *response.UpdateSelfBuff:
		switch {
		case p.BuffID > 0:
			a.buffed(uint32(p.BuffID), p.Buffs, a.now.Add(p.Duration))
			if a.b.Skills[uint32(p.BuffID)] == 0 {
				a.metrics.add(&a.metrics.MateBuffs, 1)
			}
		case p.BuffID < 0:
			a.buffed(uint32(-p.BuffID), p.Buffs, a.now.Add(p.Duration))
		}
	case *response.UpdateSelfRidding:
		a.buffed(uint32(p.BuffID), p.Buffs, time.Time{})
	case *response.CancelSelfBuff:
		a.cancelled(p.Buffs)
	case *response.SpawnMob:
		if mob := a.wz.Monsters[p.Mob.MobId]; mob != nil && mob.Banish != nil {
			hunt := Action{Kind: "hunt", Map: a.b.Map}
			a.keepOff(hunt.key(), "BANISHER", a.now.Add(time.Duration(mob.RemoveAfter)*time.Second))
		}
	case *response.Notice:
		a.setupStep(p.Message)
	case *response.FieldRelocate:
		a.body.placed()
	case *response.Warp:
		a.mobs.clear()
		a.body.placed()
		a.locked = false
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
	a.cash.receive(pkt)
	a.receiveParty(pkt)
	a.receiveSummon(pkt)
	a.mobs.receive(pkt)
	a.body.receive(pkt)
	if r := a.orders.running; r != nil {
		r.exec.receive(a, pkt)
	}
	if s := a.orders.aside; s != nil && s.exec != nil {
		s.exec.receive(a, pkt)
	}
}

func (a *BotActor) nextTick() time.Duration {
	next := tickInterval
	for _, at := range []time.Time{a.acting, a.woken} {
		if left := at.Sub(a.now); left > 0 && left < next {
			next = left
		}
	}
	return next
}

func (a *BotActor) wake(at time.Time) {
	a.woken = at
}

func (a *BotActor) tick() {
	a.now = a.b.Now()
	if !a.ready || a.cash.tick() {
		return
	}
	a.claimed = false
	a.account()
	a.publish()
	a.list()
	a.formParty()
	a.play()
	moves := a.b.Moves()
	a.metrics.add(&a.metrics.Moves, int64(moves-a.moves))
	a.moves = moves
	a.mobs.tick()
	a.body.tick()
	defer a.body.fly()
	a.tickSummons()
	a.wearOff()
	falling, reconsider := a.body.falling() || a.b.Sick(constant.DebuffFlagStun), false
	if s := a.orders.aside; s != nil && s.exec != nil {
		if st := s.exec.tick(a); st.kind != running {
			a.ended(a.orders.finish(a, s, st.kind == done), st)
			reconsider = true
		}
	}
	r := a.orders.running
	if r != nil && (!falling || r.act.anytime()) {
		if st := r.exec.tick(a); st.kind != running {
			a.ended(a.orders.finish(a, r, st.kind == done), st)
			reconsider = reconsider || r.reflex
		}
	}
	a.rest()
	a.spendPoints()
	if !reconsider && r != nil && a.orders.running != nil && len(a.events) == 0 {
		return
	}
	if !reconsider && len(a.events) == 0 && (a.begin(nil) || falling) {
		return
	}
	a.decide()
}

func (a *BotActor) decide() {
	events := a.events
	a.events = nil
	start := time.Now()
	plan, aside, keep := a.brain.Decide(a, events)
	a.metrics.spent(&a.metrics.DecideTime, start)
	a.metrics.add(&a.metrics.Decisions, 1)
	if !keep {
		a.orders.put(a, plan, a.activity.path)
	}
	if aside != nil || !keep {
		a.orders.lay(a, aside)
	}
	if s, ok := a.orders.beside(a); ok {
		a.started(s.via, s.reflex, s.act, events)
	}
	if a.orders.running == nil {
		a.begin(events)
	}
}

func (a *BotActor) begin(events []string) bool {
	ord := a.orders.next(a)
	if ord == nil {
		return false
	}
	a.started(ord.via, ord.reflex, ord.act, events)
	return true
}

func (a *BotActor) started(via string, reflex bool, act *Action, events []string) {
	a.metrics.decided(via)
	a.settle(via, reflex, act, events)
}

func (a *BotActor) ended(act *Action, st status) {
	if st.kind == done {
		a.metrics.add(&a.metrics.ActionsDone, 1)
		return
	}
	a.metrics.add(&a.metrics.ActionsFailed, 1)
	a.metrics.failed(act.Kind + ":" + st.reason)
	a.fail(act.key(), st.reason)
}

type buff struct {
	flags []constant.BuffFlag
	since time.Time
	ends  time.Time
}

func (b *buff) left(now time.Time) time.Duration {
	if b.ends.IsZero() {
		return time.Duration(math.MaxInt64)
	}
	return b.ends.Sub(now)
}

func (a *BotActor) buffed(skill uint32, stats []dto.BuffEntry, ends time.Time) {
	b := &buff{since: a.now, ends: ends}
	for _, st := range stats {
		b.flags = append(b.flags, st.Buff)
	}
	for id, other := range a.buffs {
		if id == skill {
			continue
		}
		if other.flags = slices.DeleteFunc(other.flags, func(f constant.BuffFlag) bool { return slices.Contains(b.flags, f) }); len(other.flags) == 0 {
			delete(a.buffs, id)
		}
	}
	a.buffs[skill] = b
}

func (a *BotActor) hidden() time.Duration {
	for _, id := range wz.SkillStateDarkSight.Sources() {
		if b, ok := a.buffs[id]; ok {
			return a.now.Sub(b.since)
		}
	}
	return 0
}

func (a *BotActor) unhide() {
	for _, id := range wz.SkillStateDarkSight.Sources() {
		if _, ok := a.buffs[id]; ok {
			_ = a.b.Send(&request.CancelBuff{SourceID: int32(id)})
		}
	}
}

func (a *BotActor) cancelled(flags []constant.BuffFlag) {
	for id, b := range a.buffs {
		if slices.ContainsFunc(b.flags, func(f constant.BuffFlag) bool { return slices.Contains(flags, f) }) {
			delete(a.buffs, id)
			a.event("buff")
		}
	}
}

func (a *BotActor) wearOff() {
	for id, b := range a.buffs {
		if b.left(a.now) <= 0 {
			delete(a.buffs, id)
			a.event("buff")
		}
	}
}

func (a *BotActor) event(name string) {
	a.events = append(a.events, name)
}

func (a *BotActor) lockExclusive(gap time.Duration) bool {
	if !a.exclusiveFree(gap) {
		a.claimed = true
		return false
	}
	a.locked, a.exclusive = true, a.now
	return true
}

func (a *BotActor) exclusiveFree(gap time.Duration) bool {
	return !a.locked && a.now.Sub(a.exclusive) >= gap && a.b.HP != 0
}
