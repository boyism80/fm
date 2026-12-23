package load

import (
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

const (
	// kiteGap is how close a mob comes before the bot gets away from it while it attacks.
	kiteGap = 70
	// sameFloor is how far up or down a mob may stand and still count as on the bot's floor.
	sameFloor = 40
)

// aim is what pick finds in front of the bot, facing the way it faces, where it earns at the bot's pace what it costs
// the walk: a strike on the floor holds the walk for its action (VecCtrlUser_ReadInput 0x809EF5 reads no input while
// an attack plays), and one in the air holds it only for what is left of the action once it lands (flight), as the
// character flies on as it jumped and then stands until the action ends; both spend MP. Taking the whole action off
// one in the air had the bot shoot a weak air attack just before it landed and wait out the action there for the
// crowd attack it would have made at once. What a strike on the way earns is what it adds to the plan (huntExec.lap):
// what it takes of the mobs the plan does not strike, and the casts it saves the plan, which strikes until the mob it
// takes longest to kill dies. Counting what it took of the plan's mobs had the bot hit the crowd it went for one mob at
// a time: its Crusher struck 1.78 mobs, the user's 2.17 (docs/work-2026-12-12.ko.md 12-13). The walk held there costs
// the blows that land meanwhile as standing there does (exposure), and the bot strikes on no point where one throws it
// below every floor: a strike on the way that cost only the held walk had a Dark Knight shoot on the edge of the top
// floor, fall to the floor below, climb back and shoot there again: 26 falls in 10 minutes live, and 12.4 in 5 minutes
// of the sim, 7.6 once the blows were priced (docs/bot-history.ko.md 2026-12-13). A second the strike holds the walk
// puts off the plan and all the hunting after it, so it is worth what the plan earns a second and no less than what the
// hunt on the ground earns (huntRate): a plan that walks far to its mobs earns less than that, and weighed by it alone
// a Fire/Poison mage cast Meteor on the way at one or two mobs, 4.85 a cast against 7.61 standing (docs/bot-history.ko.md
// 2026-12-15).
func (e *huntExec) aim(a *BotActor) strikeChoice {
	return func(me types.Point[int16], facing bool, flight time.Duration, fall bot.Fall, hit map[uint32]bool, left purse) (uint32, bool) {
		o := e.pick(a, me, arrival{}, e.walkAttacks(a), []bool{facing}, flight > 0, hit, left)
		if len(o.targets) == 0 {
			return 0, false
		}
		cost := o.took - min(o.hold, flight.Seconds())
		p := a.prices(e.act)
		x := e.exposure(a, a.stats(), me, arrival{}, cost, fall, a.recovery(p, float64(a.mpWant(o.skill))/o.hold))
		if x.lost {
			return 0, false
		}
		cost += x.over(p)
		second := max(e.pace, a.huntRate())
		if o.besides(e.lap)+o.once+o.saves(e.lap)*second < second*cost {
			return 0, false
		}
		return o.skill, true
	}
}

// walkAttacks are the hunt's attacks a walk makes on its way: all but the keydown ones, which hold the character
// where it stands, and the ambushes, which go out as a skill use and not as an attack the walk puts among its moves.
func (e *huntExec) walkAttacks(a *BotActor) []uint32 {
	var list []uint32
	for _, skill := range a.attacks() {
		if t := traitOf(skill); t.hold == 0 && !t.ambush {
			list = append(list, skill)
		}
	}
	return list
}

// jumpOn is the jump to either side that makes the strike o in the air and lands where the strikes that kill its
// targets go on, where that beats making them standing, each with the walk to the next mobs after the kill counted:
// the best walk along the floor and wait (onward) from where the character kills them, without them. A player strikes
// a crowd jumping toward the next mobs, the flight taking the character on while the action plays, and strikes again
// as it lands. A Dark Knight 125 at 240040210 struck 76% of its attacks within 1.5 s of the one before as the user
// played it, 49% as the bot did, which stopped after the kill to walk 40 to 200 px along the floor to the next mob,
// 12.6 s a minute against the user's 4.1. Weighing the jump by the rate from its landing alone, against the strikes
// here with no walk after them, chose it hardly ever (docs/bot-history.ko.md 2026-12-13).
func (e *huntExec) jumpOn(a *BotActor, me types.Point[int16], o attackOption) (*moveExec, bool) {
	// A keydown attack holds the character where it stands (walkAttacks), and one the client makes on a floor alone,
	// as an Arrow Rain, goes out on no jump: the jump would strike with another. A Bowmaster weighed by its Arrow Rain
	// jumped and struck with an Arrow Blow, earning 4% less.
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	s, herd, spare := a.stats(), a.mobs.herd(), a.spare()
	if a.b.Foothold <= 0 || floor == nil || !slices.Contains(e.walkAttacks(a), o.skill) || !a.swings(o.skill, spare, true) {
		return nil, false
	}
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return nil, false
	}
	dead := make(map[uint32]bool, len(o.targets))
	for _, oid := range o.targets {
		dead[oid] = true
	}
	others := make(map[uint32]bool, len(a.b.Mobs))
	for oid := range a.b.Mobs {
		others[oid] = !dead[oid]
	}
	// then is what the hunt earns a second from the kill, exp in secs at from, on.
	then := func(from types.Point[int16], on *lane, way func(types.Point[int16]) (bot.Way, bool), exp, secs float64) float64 {
		rate := exp / secs
		struck := func([]uint32) float64 { return exp }
		for _, dir := range []int16{-1, 1} {
			rate = max(rate, e.onward(a, s, from, on, way, herd, dir, bideSteps, spare, secs, struck, dead).rate)
		}
		return rate
	}
	exp, secs, ok := e.stay(a, s, me, arrival{herd: herd}, o, 0)
	if !ok {
		return nil, false
	}
	rate := then(me, floor, travel, exp, secs)
	var best *moveExec
	for _, dir := range []int{-1, 1} {
		leap := newLeap(a, dir, (dir < 0) != o.left, e.aim(a))
		if !leap.prepare(a) || !leap.struck() {
			continue
		}
		on := lanes.find(m, leap.end)
		if on == nil {
			continue
		}
		// The strike in the air is one of the casts that kill the targets, the rest made where it lands after the flight
		// (stay), the action going on past it as long as it holds the character.
		flight := leap.span()
		mobs := arrival{herd: herd, after: flight}
		rest := e.pick(a, leap.end, mobs, []uint32{o.skill}, []bool{false, true}, false, others, spare)
		if len(rest.targets) < len(o.targets) {
			continue
		}
		exp, secs, ok := e.stay(a, s, leap.end, mobs, rest, 0)
		if !ok {
			continue
		}
		way, ok := a.b.TravelFrom(a.wz, leap.end, a.mobs.fire())
		if !ok {
			continue
		}
		if r := then(leap.end, on, way, exp, secs-rest.took+o.took-min(o.hold, flight.Seconds())); r > rate {
			best, rate = leap, r
		}
	}
	return best, best != nil
}

// kite jumps off a spot next to a mob that came close and strikes it in the air: a bot that shoots jumps away from a
// mob about to reach it with its attack or touch and strikes back at it, and a bot a hit from a mob next to it would
// knock off its floor jumps over it, so a hit pushes it back onto the floor instead. It reports false where it does
// neither.
func (e *huntExec) kite(a *BotActor, me types.Point[int16]) bool {
	skill := a.attacks()[0]
	if a.b.Foothold <= 0 || !a.airStrike(skill) {
		return false
	}
	// A bot that shoots backs off a mob a jump at a time, shooting back on each, as far as the mob's reach: a jump away
	// is worth it only where it lands farther off the mob than the bot stands. One against a wall lands where the bot
	// stood, under the mob, and the bot would jump on there instead of shooting.
	if a.needsProjectile(skill) {
		if mob, ok := e.closing(a, me); ok {
			away := 1
			if mob.X > me.X {
				away = -1
			}
			leap := newLeap(a, away, true, e.aim(a))
			if leap.prepare(a) && absDiff(leap.end.X, mob.X) > absDiff(me.X, mob.X) && e.jump(a, me, leap, true) {
				return true
			}
		}
	}
	near, ok := e.near(a, me)
	if !ok {
		return false
	}
	away := 1
	if near.X > me.X {
		away = -1
	}
	if a.body.holds(me, away < 0) {
		return false
	}
	// A jump over the mob is worth it only where it lands past the mob on the floor it keeps: one a wall stops lands
	// where the bot stood, next to the mob again, and the bot would jump on there instead of striking; one past the end
	// of the floor drops it to a floor below, which is what the jump was to keep it from.
	leap := newLeap(a, -away, false, e.aim(a))
	if !leap.prepare(a) || (int(leap.end.X)-int(near.X))*away >= 0 {
		return false
	}
	m := a.wz.Maps[a.b.Map]
	return lanes.find(m, leap.end) == lanes.find(m, me) && e.jump(a, me, leap, true)
}

// closing is the closest mob on the bot's floor that reaches it, with its attack or its touch, by the time the bot's
// first attack ends: a mob the bot's shot outreaches, so the bot can stand off it and shoot on. A shot that reaches no
// farther than the mob is no reason to back off it.
func (e *huntExec) closing(a *BotActor, me types.Point[int16]) (types.Point[int16], bool) {
	skill := a.attacks()[0]
	s := a.stats()
	area, ok := a.meanArea(skill, s, types.Point[int16]{}, false)
	if !ok {
		return types.Point[int16]{}, false
	}
	shot := float64(area.box.Right)
	lock := strikeTime(skill, a.meanDelay(skill, s)).Seconds()
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	var best types.Point[int16]
	found := false
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || floor == nil || a.mobs.floor(oid, mob.Position) != floor {
			continue
		}
		reach := 0.0
		if model.BodyAttack != 0 {
			reach = touchX
		}
		for i := range model.Attacks {
			if r, ok := reachAcross(&model.Attacks[i], int32(me.Y)-int32(mob.Position.Y)); ok {
				reach = math.Max(reach, r)
			}
		}
		closes := 0.0
		if model.Mobile {
			closes = walkPace(model) * lock
		}
		across := float64(absDiff(mob.Position.X, me.X))
		if reach == 0 || reach >= shot || across > reach+closes {
			continue
		}
		if !found || absDiff(mob.Position.X, me.X) < absDiff(best.X, me.X) {
			best, found = mob.Position, true
		}
	}
	return best, found
}

// evade gets the bot to a secure point while it strikes, as a player does from a spot where a hit would throw it off
// its floor: a jump either way that shoots ahead or back at what it finds, or a teleport.
func (e *huntExec) evade(a *BotActor, me types.Point[int16]) bool {
	if a.b.Foothold > 0 && a.airStrike(a.attacks()[0]) {
		for _, dir := range []int{-1, 1} {
			for _, turn := range []bool{false, true} {
				if e.jump(a, me, newLeap(a, dir, turn, e.aim(a)), true) {
					return true
				}
			}
		}
	}
	return e.blink(a, me, 0)
}

// jump starts the leap planned where it lands well (lands), meets no hit on its way, and where strike is asked, strikes
// on the way.
func (e *huntExec) jump(a *BotActor, me types.Point[int16], leap *moveExec, strike bool) bool {
	if !e.lands(a, me, leap) || strike && !leap.struck() || !a.body.clears(leap.packets) {
		return false
	}
	a.metrics.add(&a.metrics.Leaps, 1)
	e.takeOff(a, leap)
	return true
}

// lands reports whether the leap or teleport planned ends in the zone, no lower than the floor it leaves and secure.
func (e *huntExec) lands(a *BotActor, me types.Point[int16], move *moveExec) bool {
	return move.prepare(a) && e.inZone(a, move.end) && move.end.Y <= me.Y+sameFloor && e.secure(a, move.end)
}

// takeOff makes the leap or teleport planned in place of the walk under way.
func (e *huntExec) takeOff(a *BotActor, move *moveExec) {
	if e.walk != nil {
		e.walk.stop(a)
	}
	e.walk, e.walkGoal = move, move.end
	e.walk.tick(a)
}

// secure reports whether a hit would leave the bot standing at at on that floor, or no mob can hit it there: a hit
// pushes the bot away from the mob that lands it, so a mob keeps it on the floor where its push does, and one at the
// bot's x where a push either way does.
func (e *huntExec) secure(a *BotActor, at types.Point[int16]) bool {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, at)
	if floor == nil {
		return true
	}
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil {
			continue
		}
		strikes := slices.ContainsFunc(model.Attacks, func(attack wz.MobAttack) bool {
			return covers(&attack, mob.Position, at, true) || covers(&attack, mob.Position, at, false)
		})
		if threatens := a.mobs.floor(oid, mob.Position) == floor && (model.BodyAttack != 0 || len(model.Attacks) > 0) || strikes; !threatens {
			continue
		}
		for _, left := range []bool{true, false} {
			if left && mob.Position.X < at.X || !left && mob.Position.X > at.X {
				continue
			}
			if back, _, ok := a.b.Fall(a.wz, at, left); !ok || back != 0 {
				return false
			}
		}
	}
	return true
}

// A mob touches the character standing at at while its position lies this far across and up or down from at
// (body.finds).
const (
	touchX     = 30
	touchAbove = 60
	touchBelow = 20
)

// prices are what the bot's losses cost it in seconds of hunting: a point of HP and of MP, a death, and a Dispel that
// takes its buffs off (BotActor.rebuff); with what a drink of the potions it pays HP and MP with gives back, which
// tells how fast it pays them.
type prices struct{ hp, mp, death, dispel, hpDrink, mpDrink float64 }

// exposure is what standing somewhere for a while costs the bot in blows: how many strike it, how many of those push
// it to the left, the chance that one lands, the HP and MP each takes on average, those that miss too, and the mean square of that HP, the most the hardest takes
// (top), the chance that the blows kill it and of that the chance that one does at all the bot's HP (sure), which no
// potion helps (recovery.deaths), the flight each throws it into and the way back where it throws the bot off that
// floor (Bot.Fall), lost where one comes down on no floor; and how many times a mob takes the bot's buffs off.
type exposure struct {
	blows, left  float64
	lands        float64
	dispels      float64
	hp, mp, hp2  float64
	top          float64
	deaths, sure float64
	back, flight time.Duration
	lost         bool
}

// recovery is how the bot holds its HP up as blows land: it drinks back up to its line, the hardest blow and room
// above it, at least floor and at most full, hpDrink HP a drink. Its drinks of HP and of MP go one each slot seconds:
// the client lets an item use through once none waits for the server's answer and 200 ms passed since the last
// (useGap, UserLocal_CanSendExclusiveRequest), and the bot's tick comes half a tick after that on average
// (tickInterval). So the drinks of mpDrink MP that pay Magic Guard's share of a blow and the MP its attacks cast a
// second (cast) take the turns of the HP ones.
type recovery struct{ floor, room, full, slot, hpDrink, mpDrink, cast float64 }

// recovery is how the bot holds its HP up drinking the potions it pays HP and MP with (p), at the lines its brain last
// told, as its attacks cast MP a second.
func (a *BotActor) recovery(p prices, cast float64) recovery {
	full := float64(a.b.MaxHP)
	floor := full
	if a.lines.hp > 0 {
		floor = a.lines.hpFloor * full
	}
	return recovery{floor: floor, room: a.lines.hpRoom, full: full, slot: (useGap + tickInterval/2).Seconds(),
		hpDrink: p.hpDrink, mpDrink: p.mpDrink, cast: cast}
}

// deaths is the chance that each blow of mean hp and mp (mean square hp2 of the HP) that lands every gap seconds, the
// hardest taking at most top HP, kills the bot along with those before it: each takes the bot under its line by what
// the drinks since the last did not give back, and one that finds less HP than it takes kills it. A point of MP the
// blow or the casts take costs as many HP as the drink of HP the drink of MP would have been, and a blow's MP no more
// than itself, as one that finds no MP takes it of HP. The bot's deficit under its line walks up by the blow and down
// by the drinks, never under nothing, as a drift with that spread; the chance is one over the blows it takes to reach
// the line less a mean blow (Harrison, reflected Brownian motion's first passage).
func (r recovery) deaths(hp, mp, hp2, top, gap float64) float64 {
	line := min(max(r.floor, top+r.room), r.full)
	reach := line - hp
	if reach <= 0 {
		return 1
	}
	guard, cast := mp, 0.0
	if r.mpDrink > 0 {
		trade := r.hpDrink / r.mpDrink
		guard, cast = mp*min(trade, 1), r.cast*gap*trade
	}
	taken, scale := hp+guard, 1.0
	if hp > 0 {
		scale = taken / hp
	}
	drift, spread := taken+cast-r.hpDrink/r.slot*gap, max(hp2-hp*hp, 0)*scale*scale
	var blows float64
	switch {
	case spread == 0 && drift <= 0:
		return 0
	case spread == 0:
		blows = reach / drift
	case math.Abs(drift) < 1e-9:
		blows = reach * reach / spread
	default:
		k := 2 * drift / spread
		blows = (math.Exp(-k*reach)-1)/(k*drift) + reach/drift
	}
	return min(1/max(blows, 1), 1)
}

// exposure is what standing at at for stand seconds costs the bot in blows, from the mobs of its map as it finds them
// there; fall is what a blow there costs it, and r how it drinks back what they take.
func (e *huntExec) exposure(a *BotActor, s charStats, at types.Point[int16], mobs arrival, stand float64, fall bot.Fall, r recovery) exposure {
	var x exposure
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, at)
	if floor == nil || stand <= 0 {
		return x
	}
	harms := s.harms(a)
	for oid, mob := range a.b.Mobs {
		if model := a.wz.Monsters[mob.MobId]; model != nil {
			p := harms(model).approach(model, mobs.finds(oid, mob, at), at, a.mobs.floor(oid, mob.Position) == floor, a.mobs.chases(oid))
			x.meet(&p, 1, stand)
		}
	}
	x.end(stand, fall, r)
	return x
}

// mobSkillDispel is the mob skill that takes the buffs off the character it reaches (the game's script/mob/skill/127.lua).
const mobSkillDispel = 127

// approach is how a mob of the harm h, model at pos, comes at the character standing at at, the mob on its floor where
// onFloor. A chasing mob comes at it, a walking one along at's floor and a flying one across and up or down at its speed:
// once its attack reaches at it attacks and again each time the attack's motion ends (mobControl.act), and once it
// touches the character it touches it again each time the character's invincibility ends. A mob that chases the
// character, whose controller it is, casts its Dispel on it each cooldown while it stands in the skill's area: the
// server grants the skill whenever the controller asks and it is off cooldown (MobSkills.Choice), a chasing mob asks on
// its moves (mobControl.asks), and the skill reaches the controller alone (the game's skill_characters). It is the same
// however long the character stands, so a forecast weighs it once for all the attacks it tries there.
func (h harm) approach(model *wz.Mob, pos, at types.Point[int16], onFloor, chasing bool) approach {
	p := approach{harm: h}
	if d := h.dispel; d != nil && chasing && d.CooltimeMs > 0 {
		if area, ok := d.Area(int32(pos.X), int32(pos.Y), at.X < pos.X); !ok || area.ContainsPoint(types.Point[int32]{X: int32(at.X), Y: int32(at.Y)}) {
			p.dispels = 1 / (float64(d.CooltimeMs) / 1000)
		}
	}
	// A blow pushes the character away from the mob that lands it, and one standing at its x either way: 26 falls of
	// 219 knocks off a floor of the user's, where pushing either way would have made 75 (docs/bot-history.ko.md
	// 2026-12-14).
	switch {
	case pos.X > at.X:
		p.left = 1
	case pos.X == at.X:
		p.left = 0.5
	}
	window := invincibleAfterHit.Seconds()
	across := math.Abs(float64(at.X) - float64(pos.X))
	// arrive is when the mob comes within reach across of at, height up or down still to close.
	arrive := func(reach, height float64) float64 {
		gap := math.Max(across-reach, 0)
		switch {
		case gap == 0 && height == 0:
			return 0
		case !model.Mobile:
			return math.Inf(1)
		case model.Fly:
			return (gap + height) / flyPace(model)
		case height == 0 && onFloor:
			return gap / walkPace(model)
		}
		return math.Inf(1)
	}
	for i := range model.Attacks {
		attack := &model.Attacks[i]
		every := math.Max(float64(attack.Duration)/1000, window)
		if covers(attack, pos, at, true) || covers(attack, pos, at, false) {
			p.ways = append(p.ways, strikeWay{every: every, by: h.attacks[i]})
			continue
		}
		// A flying mob closes in up or down as well, to the height its attack reaches across from.
		dy, height := int32(at.Y)-int32(pos.Y), 0.0
		if model.Fly {
			dy, height = 0, math.Abs(float64(at.Y)-float64(pos.Y))
		}
		if reach, ok := reachAcross(attack, dy); ok {
			if from := arrive(reach, height); !math.IsInf(from, 1) {
				p.ways = append(p.ways, strikeWay{every: every, from: from, by: h.attacks[i]})
			}
		}
	}
	if model.BodyAttack != 0 {
		height := math.Max(math.Max(float64(pos.Y)-float64(at.Y)-touchBelow, float64(at.Y)-float64(pos.Y)-touchAbove), 0)
		if from := arrive(touchX, height); !math.IsInf(from, 1) {
			p.ways = append(p.ways, strikeWay{every: window, from: from, by: h.touch})
		}
	}
	return p
}

// approach is how one mob comes at the character where it stands (harm.approach): the ways it strikes, the Dispels it
// casts a second, and the share of its blows that push the character left.
type approach struct {
	harm
	ways          []strikeWay
	dispels, left float64
}

// strikeWay is one way a mob strikes the character: a blow every so many seconds from the second it reaches it, each
// taking what that way does.
type strikeWay struct {
	every, from float64
	by          hurt
}

// meet adds the blows n mobs that come at the bot as p does land on it standing there for stand seconds. Each blow
// takes what its way of striking does (hurt), Magic Guard's share from MP, or the bot's life. The mob strikes by the
// way that comes most, as each leaves the bot invincible to the others, and they share its blows as often as each
// comes.
func (x *exposure) meet(p *approach, n, stand float64) {
	x.dispels += n * stand * p.dispels
	blows, sum := 0.0, 0.0
	var mix hurt
	for _, w := range p.ways {
		k := (stand - w.from) / w.every
		if k <= 0 {
			continue
		}
		blows, sum = max(blows, k), sum+k
		mix.lands, mix.hp, mix.mp = mix.lands+k*w.by.lands, mix.hp+k*w.by.hp, mix.mp+k*w.by.mp
		mix.hp2, mix.kills = mix.hp2+k*w.by.hp2, mix.kills+k*w.by.kills
	}
	if blows <= 0 {
		return
	}
	blows *= n
	x.blows += blows
	x.left += blows * p.left
	kills := mix.kills / sum
	x.lands += blows * mix.lands / sum
	x.hp, x.mp = x.hp+blows*(1-kills)*mix.hp/sum, x.mp+blows*(1-kills)*mix.mp/sum
	x.hp2 += blows * (1 - kills) * mix.hp2 / sum
	x.top = max(x.top, p.top)
	x.deaths += blows * kills
}

// end takes the blows the mobs met land at most: none within the bot's invincibility of the one before
// (invincibleAfterHit), and none after the one that kills it, one at all its HP (hurt.kills) or one that finds
// it under as its drinks fall behind the blows before (recovery.deaths). Where any lands, fall tells the way back from
// where a hit pushing to either side throws the bot, and each costs the bot as the blows pushing to that side share
// them.
func (x *exposure) end(stand float64, fall bot.Fall, r recovery) {
	if x.blows == 0 {
		return
	}
	met := x.blows
	share := x.left / met
	x.blows = min(met, stand/invincibleAfterHit.Seconds())
	x.lands, x.hp, x.mp, x.hp2 = x.lands/met, x.hp/met, x.mp/met, x.hp2/met
	lethal := x.deaths / met
	x.sure = 1 - math.Exp(-lethal*x.blows)
	under := 0.0
	if x.lands > 0 {
		under = x.lands * r.deaths(x.hp/x.lands, x.mp/x.lands, x.hp2/x.lands, x.top, stand/(x.blows*x.lands))
	}
	x.deaths = 1 - math.Exp(-(lethal+(1-lethal)*under)*x.blows)
	for _, side := range []struct {
		left  bool
		share float64
	}{{true, share}, {false, 1 - share}} {
		if side.share == 0 {
			continue
		}
		back, flight, ok := fall(side.left)
		x.back += time.Duration(side.share * float64(back))
		x.flight += time.Duration(side.share * float64(flight))
		x.lost = x.lost || !ok
	}
}

// over is what the blows cost: the HP and MP of each, the flight one that lands throws the bot into, and the way back after each
// that throws the bot off its floor, and the death one may bring; and the buffs each Dispel takes off.
func (x exposure) over(p prices) float64 {
	return x.blows*(x.hp*p.hp+x.mp*p.mp+x.lands*(x.flight.Seconds()+x.back.Seconds())) + x.deaths*p.death + x.dispels*p.dispel
}

// rebuff is what a Dispel costs the bot at mpPrice seconds a point of MP: the cast of each buff it takes off, its
// seconds and its MP, as the bot casts them again (skills.keep_up). It leaves a morph and a ride (the game's 127.lua).
func (a *BotActor) rebuff(mpPrice float64) float64 {
	cost := 0.0
	for id, b := range a.buffs {
		if b.ends.IsZero() || slices.Contains(b.flags, constant.BuffFlagMorph) {
			continue
		}
		cost += a.castTime(id, false).Seconds() + float64(a.mpCost(id))*mpPrice
	}
	return cost
}

// near is the closest mob on the bot's floor, its whole lane up or down a slope, within kiteGap of it.
func (e *huntExec) near(a *BotActor, me types.Point[int16]) (types.Point[int16], bool) {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	var best types.Point[int16]
	found := false
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || floor == nil || a.mobs.floor(oid, mob.Position) != floor || absDiff(mob.Position.X, me.X) > kiteGap {
			continue
		}
		if !found || absDiff(mob.Position.X, me.X) < absDiff(best.X, me.X) {
			best, found = mob.Position, true
		}
	}
	return best, found
}

// blink teleports, from a floor as the client does, while the spell just cast plays: away from a mob that came close,
// else past it. It lands only where it is secure, never below the floor it leaves. mp is what the spell cast took. It
// reports whether it teleports. A teleport to close in on mobs is a step of the walk to the spot (Bot.Travel).
func (e *huntExec) blink(a *BotActor, me types.Point[int16], mp int) bool {
	skill := e.teleport(a)
	if skill == 0 || a.b.Foothold <= 0 {
		return false
	}
	if a.spare().mp-mp < a.mpCost(skill) {
		return false
	}
	near, ok := e.near(a, me)
	if !ok {
		return false
	}
	away := 1
	if near.X > me.X {
		away = -1
	}
	for _, dir := range []int{away, -away} {
		jump := &moveExec{mapID: a.b.Map}
		jump.route = func(time.Time) ([]bot.Outbound, types.Point[int16], bool) {
			return a.b.Teleport(a.wz, dir)
		}
		if e.lands(a, me, jump) {
			a.metrics.add(&a.metrics.Teleports, 1)
			e.takeOff(a, jump)
			return true
		}
	}
	return false
}

// teleport is the teleport skill the bot has learned, or 0.
func (e *huntExec) teleport(a *BotActor) uint32 {
	for skill, level := range a.b.Skills {
		if level > 0 && traitOf(skill).teleport {
			return skill
		}
	}
	return 0
}

// rush makes the gathering swing (gather) where it is worth more a second than beat, the strike here or the walk
// under way, and than every spot the bot may walk to.
func (e *huntExec) rush(a *BotActor, me, prey types.Point[int16], beat float64, walking bool, plans [2]plan) (status, bool) {
	g, rate := e.gather(a, me, plans)
	if rate <= beat {
		return status{}, false
	}
	if c, ok := e.spot(a, me, prey, rate); ok {
		e.head(a, me, rate, c)
		return status{kind: running}, true
	}
	if walking {
		if e.walk.cut(a); e.walk.moving(a) {
			return status{kind: running}, true
		}
	}
	e.pace = rate
	return e.swing(a, me, g), true
}

// await walks or stands for the mobs that come on (bide) where that is worth more a second than beat, the strike here
// or the walk under way, and than every spot the bot may walk to.
func (e *huntExec) await(a *BotActor, me, prey types.Point[int16], beat float64, walking bool, plans [2]plan) (status, bool) {
	p := plans[0]
	if plans[1].rate > p.rate {
		p = plans[1]
	}
	near := absDiff(p.to.X, me.X) < 6
	if p.rate <= beat || near && p.after == 0 {
		return status{}, false
	}
	if c, ok := e.spot(a, me, prey, p.rate); ok {
		e.head(a, me, p.rate, c)
		return status{kind: running}, true
	}
	// The walk there strikes on its way by what the plan earns (aim), as one to a spot does (head).
	e.aimFor(p.rate, p.lap)
	switch {
	case !near && e.bound(a, me, p.to, p.rate):
	case !near:
		e.walkTo(a, p.to)
	case walking:
		e.walk.cut(a)
	}
	return status{kind: running}, true
}

// plan is a walk along the floor to the point to and a wait, after in all, before the strikes lap that kill what they
// hit there, and what that is worth a second (onward).
type plan struct {
	to    types.Point[int16]
	after time.Duration
	rate  float64
	lap   attackOption
}

// bide is the walk along its floor and the wait for the mobs that chase the bot (onward) it gains most by, to the left
// and to the right. A player steps up to the mobs that come on, or stands for them, rather than striking the one
// already in reach and then the next: this is also what the strikes after a gathering swing are weighed by (gather),
// which the bot did not follow when it struck what stood in front at once.
func (e *huntExec) bide(a *BotActor, me types.Point[int16]) [2]plan {
	var plans [2]plan
	floor := lanes.find(a.wz.Maps[a.b.Map], me)
	if a.b.Foothold <= 0 || floor == nil {
		return plans
	}
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return plans
	}
	s := a.stats()
	herd := a.mobs.herd()
	for i, dir := range []int16{-1, 1} {
		plans[i] = e.onward(a, s, me, floor, travel, herd, dir, bideSteps, a.spare(), 0, nil, nil)
	}
	return plans
}

// gathers are the waits for the mobs that chase the bot to come on that it weighs, gatherSteps the walks on the way a
// gathering swing went after it, and bideSteps those from where it stands, as far as such a swing and a walk after it
// take the character.
var (
	gathers     = []time.Duration{0, 450 * time.Millisecond, 900 * time.Millisecond}
	gatherSteps = []int16{0, 40, 80, 120}
	bideSteps   = []int16{0, 40, 80, 120, 160, 200, 240}
)

// gather is the swing that shoves the mobs it hits along (a Rush) the bot gains most by now, and what it is worth a
// second: what its hits take of the mobs it leaves out, and the casts that kill those it puts together, from where the
// swing leaves the character, after a walk of gatherSteps on and a wait of gathers for them to come on. A player
// rushes the mobs that stand apart into one point and strikes them all there; weighed by its one swing, the Rush lost
// to any strike and the bot hunted them one by one (docs/bot-brain.ko.md 17). The swing counts only for what the
// gathering gives: it goes where it beats the same walks and waits from here without it, as far as the swing takes
// the character on. Against the strike here alone, a Rush on one mob won by the walk and the wait it came with, and
// the strike after it found no more (docs/work-2026-12-12.ko.md 23:55). Without a crowd attack the casts there are
// worth no more than those here, so it rushes nothing.
func (e *huntExec) gather(a *BotActor, me types.Point[int16], plans [2]plan) (attackOption, float64) {
	var best attackOption
	rate := 0.0
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	if a.b.Foothold <= 0 || floor == nil {
		return best, 0
	}
	s := a.stats()
	spare := a.spare()
	for _, skill := range a.attacks() {
		kind, d := traitOf(skill).shove, a.skill(skill)
		if kind == 0 || d == nil || !a.swings(skill, spare, false) {
			continue
		}
		for _, left := range []bool{false, true} {
			o := e.pick(a, me, arrival{}, []uint32{skill}, []bool{left}, false, nil, spare)
			if len(o.targets) == 0 {
				continue
			}
			sh := shove{kind: kind, x: float64(me.X), front: d.LT.X, back: d.RB.X}
			herd := a.mobs.herd()
			for _, oid := range o.targets {
				c, ok := a.mobs.mobs[oid]
				if !ok {
					continue
				}
				p := a.mobs.pursuer(oid, a.b.Mobs[oid])
				on := p.lane
				if on == nil {
					on = lanes.find(m, p.pos)
				}
				if on == nil {
					continue
				}
				x := min(max(sh.to(float64(c.wz.OriginX), 9, !left), on.left), on.right)
				_, y := on.at(x)
				p.pos = types.Point[int16]{X: int16(x), Y: int16(y)}
				herd[oid] = p
			}
			at := me
			if kind == shoveRush {
				x := float64(me.X)
				for _, slip := range rushSlide(d.LT.X, left) {
					x += float64(slip.X)
				}
				x = min(max(x, floor.left), floor.right)
				_, y := floor.at(x)
				at = types.Point[int16]{X: int16(x), Y: int16(y)}
			}
			dir := int16(1)
			if left {
				dir = -1
			}
			spent := purse{hp: spare.hp - a.hpCost(skill), mp: spare.mp - a.mpCost(skill)}
			struck := func(next []uint32) float64 {
				exp := 0.0
				for i, oid := range o.targets {
					if slices.Contains(next, oid) {
						continue
					}
					model := a.wz.Monsters[a.b.Mobs[oid].MobId]
					exp += s.worth(a, a.foe(oid), skill, i, len(o.targets), a.hpLeft(oid, model)) * float64(model.EXP) / math.Max(float64(model.MaxHP), 1)
				}
				return exp
			}
			way, ok := a.b.TravelFrom(a.wz, at, a.mobs.fire())
			if !ok {
				continue
			}
			r := e.onward(a, s, at, floor, way, herd, dir, gatherSteps, spent, o.took, struck, nil).rate
			if r <= rate || r <= plans[(dir+1)/2].rate {
				continue
			}
			best, rate = o, r
		}
	}
	return best, rate
}

// onward is the plan the bot gains most by from from on, walking one of steps along its floor the way dir goes (way) and
// waiting one of gathers for the mobs of herd that chase it to come on, then striking standing until those it hits
// are dead:
// lead is the seconds it spends before it walks, struck the exp it takes before of the mobs the strikes then leave
// out, and dead the mobs it kills before, which the strikes then find no more.
func (e *huntExec) onward(a *BotActor, s charStats, from types.Point[int16], floor *lane, way func(types.Point[int16]) (bot.Way, bool), herd herd, dir int16, steps []int16, left purse, lead float64, struck func(next []uint32) float64, dead map[uint32]bool) plan {
	best := plan{to: from}
	last := from
	attacks, faces := a.attacks(), []bool{false, true}
	waits := gathers[:1]
	for _, p := range herd {
		if p.lane != nil {
			waits = gathers
			break
		}
	}
	for _, step := range steps {
		to := from
		var walk time.Duration
		if step > 0 {
			x := min(max(float64(from.X+dir*step), floor.left), floor.right)
			_, y := floor.at(x)
			to = types.Point[int16]{X: int16(x), Y: int16(y)}
			if to == last {
				break
			}
			w, ok := way(to)
			if !ok || w.Exposed {
				continue
			}
			walk = w.Time
		}
		last = to
		for _, wait := range waits {
			mobs := arrival{herd: herd, after: walk + wait}
			next := e.pick(a, to, mobs, attacks, faces, false, dead, left)
			if len(next.targets) == 0 {
				continue
			}
			exp, secs, ok := e.stay(a, s, to, mobs, next, 0)
			if !ok {
				continue
			}
			if struck != nil {
				exp += struck(next.targets)
			}
			if r := exp / (lead + secs); r > best.rate {
				best = plan{to: to, after: walk + wait, rate: r, lap: next}
			}
		}
	}
	return best
}
