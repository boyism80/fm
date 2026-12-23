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

// BotActor plays one bot: it owns the bot state, runs one action at a time, and keeps the routines a client runs
// on its own (mob control, hit reports, regeneration) going beside it.
type BotActor struct {
	b *bot.Bot
	// moves is how many move packets the bot had sent at the last tick, which the metrics counted.
	moves int
	// measured are the stats since the last packet (stats).
	measured *charStats
	// later is the character at the level above its own the brain last forecast a ground for (matured).
	later *BotActor
	// pointPaid is what a point of HP and of MP cost the bot on its last hunt (Action.HPTime, Action.MPTime), nil
	// before its first.
	pointPaid *pointTimes
	// ranked are the attacks of rankedOn since then (attacks).
	ranked   []uint32
	rankedOn uint32
	wz       *wz.Resources
	profile  config.BotProfile
	brain    *Brain
	metrics  *Metrics
	root     *actor.RootContext
	self     *actor.PID
	stop     chan struct{}
	// retick is how long after the tick it played the actor wants the next (nextTick), and woken when a routine asked to
	// play again (wake).
	retick chan time.Duration
	woken  time.Time
	rng    *rand.Rand
	now    time.Time
	ready  bool
	member int

	L       *lua.LState
	orders  orders
	notes   []string
	buffs   map[uint32]*buff
	waiting bool
	fails   map[string]failure
	events  []string
	// skillRows are the skills the script asked of the decision it runs (skillTable).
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
	// ground is the map the brain chose to hunt on, as the roster shows it to the other bots.
	ground uint32
	// potions is the meso of potions a second the forecast it chose that ground by says the hunt there drinks.
	potions float64
	// strikers are the mobs of that ground.
	strikers []uint32
	listed   time.Time
	// fullest is the most each rechargeable kind has held. The client leaves the recharge cap to the server
	// (0x62E890), so a mastery bonus past the WZ capacity shows only in the count the server fills in.
	fullest map[uint32]int
	// paid is what the bot paid a piece for each supply it bought last, which the shops of other towns may sell for
	// less (stock).
	paid map[uint32]int
	// today is what the bot bought today of the goods a shop sells only so many of a day (shop.daily).
	today daySales
	// summons are the bot's own summons by object id.
	summons map[uint32]*summon
	// chase is what the bot is going after to strike, the mob or, on another floor, that floor, and since when. A
	// hunt starts over after each drink, so the actor keeps it.
	chase struct {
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

// listen hands the actor what the bot's connection reads, until it closes.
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
			// A potion's buff comes under its item id negated; the bot keeps it under the item id.
			a.buffed(uint32(-p.BuffID), p.Buffs, a.now.Add(p.Duration))
		}
	case *response.UpdateSelfRidding:
		a.buffed(uint32(p.BuffID), p.Buffs, time.Time{})
	case *response.CancelSelfBuff:
		a.cancelled(p.Buffs)
	case *response.SpawnMob:
		// A mob that banishes sends the bot out of the map again and again (the labs' security systems, the field
		// bosses that cast Banish), so the bot hunts elsewhere until it leaves after its removeAfter.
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

// nextTick is how long after the tick it played the bot plays the next: a tick's time, or less where the action the
// character plays ends sooner, as the client starts the next attack of a held key the frame the action ends, or a
// routine asked to play again sooner (wake). On the tick's beat alone the bot struck each tick after its action ended:
// a Marksman shot every 0.8 s where the user shot every 0.74, and every class's attacks came on tenths of a second
// (docs/bot-history.ko.md 2026-12-15).
func (a *BotActor) nextTick() time.Duration {
	next := tickInterval
	for _, at := range []time.Time{a.acting, a.woken} {
		if left := at.Sub(a.now); left > 0 && left < next {
			next = left
		}
	}
	return next
}

// wake asks for a tick at at, where it comes before the next.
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
	// What happens to the character now finds it where the walk it plays has it.
	a.play()
	moves := a.b.Moves()
	a.metrics.add(&a.metrics.Moves, int64(moves-a.moves))
	a.moves = moves
	a.mobs.tick()
	a.body.tick()
	defer a.body.fly()
	a.tickSummons()
	a.wearOff()
	// A falling bot goes on only with what it does in the air, and reconsiders only when something happens. A reflex
	// that ends answered one fact; the brain is asked again before the plan it cut goes on, as another may be due. The
	// item a reflex uses beside the order goes first: the client's one request at a time (lockExclusive) takes a
	// potion before the order's own.
	// A stunned bot moves and attacks no more than a falling one.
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
	// Spending points takes the client's one request at a time only when the order left it free.
	a.spendPoints()
	if !reconsider && r != nil && a.orders.running != nil && len(a.events) == 0 {
		return
	}
	if !reconsider && len(a.events) == 0 && (a.begin(nil) || falling) {
		return
	}
	a.decide()
}

// decide asks the brain from a fresh snapshot and puts the plan it answers; a plan the brain keeps runs on. Either
// goes on at once from its next order when none runs, as after a reflex that cut in.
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

// buff is a skill's buff on the bot: the stats it set, and when it wears off; a ride has no end and lasts until the
// server cancels it.
type buff struct {
	flags []constant.BuffFlag
	since time.Time
	ends  time.Time
}

// left is how long the buff still holds at now.
func (b *buff) left(now time.Time) time.Duration {
	if b.ends.IsZero() {
		return time.Duration(math.MaxInt64)
	}
	return b.ends.Sub(now)
}

// buffed notes the buff the server put on the bot for the skill. A stat holds one value, as the client keeps it: the
// buff takes its stats over from another skill's that set them, as a charge does from the charge before it, and one
// left with none no longer holds.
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

// hidden is how long the bot has hidden in Dark Sight, 0 out of it.
func (a *BotActor) hidden() time.Duration {
	for _, id := range wz.SkillStateDarkSight.Sources() {
		if b, ok := a.buffs[id]; ok {
			return a.now.Sub(b.since)
		}
	}
	return 0
}

// unhide takes the bot out of Dark Sight as the client does, by cancelling the skill (Skill_SendCancel 0x7C01CE).
func (a *BotActor) unhide() {
	for _, id := range wz.SkillStateDarkSight.Sources() {
		if _, ok := a.buffs[id]; ok {
			_ = a.b.Send(&request.CancelBuff{SourceID: int32(id)})
		}
	}
}

// cancelled drops the buffs whose stats the server took off before their time.
func (a *BotActor) cancelled(flags []constant.BuffFlag) {
	for id, b := range a.buffs {
		if slices.ContainsFunc(b.flags, func(f constant.BuffFlag) bool { return slices.Contains(flags, f) }) {
			delete(a.buffs, id)
			a.event("buff")
		}
	}
}

// wearOff drops the buffs whose time is up: a buff running out is a change the brain answers.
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

// lockExclusive starts a request the client allows one at a time, gap after the last one at the earliest. One refused
// claims the next turn until the bot's next tick, when it is tried again.
func (a *BotActor) lockExclusive(gap time.Duration) bool {
	if !a.exclusiveFree(gap) {
		a.claimed = true
		return false
	}
	a.locked, a.exclusive = true, a.now
	return true
}

// exclusiveFree reports whether a request the client allows one at a time may start now: the server answered the last,
// which went at least gap ago. The gap is that of the request to start, whatever the last one was
// (UserLocal_CanSendExclusiveRequest 0x4C76DD).
func (a *BotActor) exclusiveFree(gap time.Duration) bool {
	return !a.locked && a.now.Sub(a.exclusive) >= gap && a.b.HP != 0
}
