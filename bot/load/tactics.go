package load

import (
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

const (
	// leapGap is how far off a mob on the bot's floor may stand for the bot to jump at it and strike in the air.
	leapGap = 250
	// kiteGap is how close a mob comes before the bot gets away from it while it attacks.
	kiteGap = 70
	// sameFloor is how far up or down a mob may stand and still count as on the bot's floor.
	sameFloor = 40
)

// teleports are the skills Skill_Dispatch hands to UserLocal_TeleportInField with no check of the action under way
// (0x7BC081), so the character teleports while a spell plays.
var teleports = []uint32{2101002, 2201002, 2301001}

// choose is what a walk of the hunt strikes on its way: whatever pick finds in front of the bot.
func (e *huntExec) choose(a *BotActor) strikeChoice {
	return e.aim(a)
}

// aim is what pick finds in front of the bot, facing the way it faces, where it earns at the bot's pace what it costs
// the walk: a strike on the floor holds the walk for its action (VecCtrlUser_ReadInput 0x809EF5 reads no input while
// an attack plays), and one in the air does not, as the character flies on as it jumped; both spend MP.
func (e *huntExec) aim(a *BotActor) strikeChoice {
	return func(me types.Point[int16], left, air bool, hit map[uint32]bool, mp int) (uint32, uint8, []uint32) {
		o := e.pick(a, me, e.walkAttacks(), []bool{left}, air, hit, mp)
		cost := o.took
		if air {
			cost -= o.hold
		}
		if len(o.targets) == 0 || o.worth < e.pace*cost {
			return 0, 0, nil
		}
		return o.skill, o.action, o.targets
	}
}

// walkAttacks are the hunt's attacks a walk makes on its way: all but the keydown ones, which hold the character
// where it stands, and the ambushes, which go out as a skill use and not as an attack the walk puts among its moves.
func (e *huntExec) walkAttacks() []attackChoice {
	var list []attackChoice
	for _, choice := range e.attacks() {
		if _, held := keyDowns[constant.SkillID(choice.ID)]; !held && !slices.Contains(ambushes, constant.SkillID(choice.ID)) {
			list = append(list, choice)
		}
	}
	return list
}

// first is the brain's first attack of the hunt, the one it closes in to use.
func (e *huntExec) first() uint32 {
	if len(e.act.Skills) == 0 {
		return 0
	}
	return e.act.Skills[0].ID
}

// leap jumps at a mob near the bot, on its floor or on one above, and strikes it in the air, so the bot closes in
// and attacks in one move where its attack is one the client makes in the air; a mob above may be in reach of a jump
// straight up when the jump toward it is not. It reports false where no such jump reaches it.
func (e *huntExec) leap(a *BotActor, me, mob types.Point[int16]) bool {
	if a.b.Foothold <= 0 || !a.airStrike(e.first()) || mob.Y > me.Y+sameFloor || absDiff(mob.X, me.X) > leapGap {
		return false
	}
	dir := 1
	if mob.X < me.X {
		dir = -1
	}
	if e.jump(a, me, newLeap(a, dir, false, e.aim(a)), true) {
		return true
	}
	return mob.Y < me.Y-sameFloor && e.jump(a, me, newLeap(a, 0, false, e.aim(a)), true)
}

// kite jumps off a spot next to a mob that came close and strikes it in the air: a bot that shoots jumps away from a
// mob about to reach it with its attack or touch and strikes back at it, and a bot a hit from a mob next to it would
// knock off its floor jumps over it, so a hit pushes it back onto the floor instead. It reports false where it does
// neither.
func (e *huntExec) kite(a *BotActor, me types.Point[int16]) bool {
	skill := e.first()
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
	skill := e.first()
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
	if a.b.Foothold > 0 && a.airStrike(e.first()) {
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

// jump starts the leap planned when it lands in the zone, no lower than the floor it leaves and secure, meets no hit
// on its way, and where strike is asked, strikes on the way.
func (e *huntExec) jump(a *BotActor, me types.Point[int16], leap *moveExec, strike bool) bool {
	if !leap.prepare(a) || !e.inZone(a, leap.end) || leap.end.Y > me.Y+sameFloor || !e.secure(a, leap.end) || strike && leap.struck() == 0 || !a.body.clears(leap.packets) {
		return false
	}
	if e.walk != nil {
		e.walk.stop(a)
	}
	e.walk, e.walkGoal = leap, leap.end
	a.metrics.add(&a.metrics.Leaps, 1)
	e.walk.tick(a)
	return true
}

// secure reports whether a hit would leave the bot standing at at on that floor, pushed either way, or no mob can hit
// it there: a mob of at's floor walks anywhere on it, through the bot as well, and touches or strikes it from either
// side, and a mob whose attack reaches at from another floor walks along its own past the bot as well.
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
		if a.mobs.floor(oid, mob.Position) == floor && (model.BodyAttack != 0 || len(model.Attacks) > 0) || strikes {
			back, _, ok := a.b.Fall(a.wz, at)
			return ok && back == 0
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

// exposure is what standing somewhere for a while costs the bot in blows: how many land on it, the seconds of hunting
// each costs and the HP and MP it takes, the flight each throws it into and the way back where a hit pushed either way
// throws it off that floor (Bot.Fall), lost where it comes down on no floor.
type exposure struct {
	blows        float64
	cost         float64
	hp, mp       float64
	back, flight time.Duration
	lost         bool
}

// exposure is what standing at at for stand seconds costs the bot in blows, from the mobs of its map as they stand
// now.
func (e *huntExec) exposure(a *BotActor, s charStats, at types.Point[int16], stand float64) exposure {
	var x exposure
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, at)
	if floor == nil || stand <= 0 {
		return x
	}
	for oid, mob := range a.b.Mobs {
		if model := a.wz.Monsters[mob.MobId]; model != nil {
			x.meet(a, s, a.mobs.floor(oid, mob.Position) == floor, model, mob.Position, at, 1, stand, e.act.HPTime, e.act.MPTime)
		}
	}
	x.end(stand, func() (time.Duration, time.Duration, bool) { return a.b.Fall(a.wz, at) })
	return x
}

// meet adds the blows n mobs of model at pos land on the bot standing at at for stand seconds, the mobs on the bot's
// floor where onFloor. A chasing mob comes at the bot, a walking one along at's floor and a flying one across and up or
// down at its speed: once its attack reaches at it attacks and again each time the attack's motion ends
// (mobControl.act), and once it touches the bot it touches it again each time the bot's invincibility ends. Each blow
// costs the HP and MP the hardest of the mobs takes, Magic Guard's share from MP, at hpTime and mpTime seconds of
// hunting a point.
func (x *exposure) meet(a *BotActor, s charStats, onFloor bool, model *wz.Mob, pos, at types.Point[int16], n, stand, hpTime, mpTime float64) {
	window := invincibleAfterHit.Seconds()
	blows := 0.0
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
		if covers(attack, pos, at, true) || covers(attack, pos, at, false) {
			blows = max(blows, stand/math.Max(float64(attack.Duration)/1000, window))
			continue
		}
		// A flying mob closes in up or down as well, to the height its attack reaches across from.
		dy, height := int32(at.Y)-int32(pos.Y), 0.0
		if model.Fly {
			dy, height = 0, math.Abs(float64(at.Y)-float64(pos.Y))
		}
		if reach, ok := reachAcross(attack, dy); ok {
			blows = max(blows, (stand-arrive(reach, height))/math.Max(float64(attack.Duration)/1000, window))
		}
	}
	if model.BodyAttack != 0 {
		height := math.Max(math.Max(float64(pos.Y)-float64(at.Y)-touchBelow, float64(at.Y)-float64(pos.Y)-touchAbove), 0)
		blows = max(blows, (stand-arrive(touchX, height))/window)
	}
	if blows <= 0 {
		return
	}
	x.blows += blows * n
	hp, mp := s.hardestHit(a, model)
	if cost := hp*hpTime + mp*mpTime; cost > x.cost {
		x.cost, x.hp, x.mp = cost, hp, mp
	}
}

// end takes the blows the mobs met land at most: none within the bot's invincibility of the one before
// (invincibleAfterHit). Where any lands, fall tells the way back from where a hit pushed either way throws the bot.
func (x *exposure) end(stand float64, fall func() (time.Duration, time.Duration, bool)) {
	if x.blows == 0 {
		return
	}
	x.blows = min(x.blows, stand/invincibleAfterHit.Seconds())
	back, flight, ok := fall()
	x.back, x.flight, x.lost = back, flight, !ok
}

// over is what the blows cost: the HP and MP of each, the flight it throws the bot into, and the way back after each
// that throws the bot off its floor.
func (x exposure) over() float64 {
	return x.blows * (x.cost + x.flight.Seconds() + x.back.Seconds())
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

// blink teleports, from a floor as the client does, while the spell just cast plays or to close in: toward the
// nearest mob on the bot's floor where it stands past a teleport and the spell's reach, or away from a mob that came
// close, else past it. It lands only where it is secure, never below the floor it leaves. mp is what the spell cast
// took. It reports whether it teleports.
func (e *huntExec) blink(a *BotActor, me types.Point[int16], mp int) bool {
	skill := e.teleport(a)
	if skill == 0 || a.b.Foothold <= 0 {
		return false
	}
	d := a.skill(skill)
	if a.spare()-mp < a.mpCost(skill) {
		return false
	}
	var dirs []int
	if near, ok := e.near(a, me); ok {
		away := 1
		if near.X > me.X {
			away = -1
		}
		dirs = []int{away, -away}
	} else if _, mob, ok := e.nearest(a, me); ok && absDiff(mob.Y, me.Y) <= sameFloor && int(absDiff(mob.X, me.X)) > d.Range+int(e.reach(a)) {
		toward := 1
		if mob.X < me.X {
			toward = -1
		}
		dirs = []int{toward}
	}
	for _, dir := range dirs {
		jump := &moveExec{mapID: a.b.Map}
		jump.route = func(time.Duration) ([]bot.Outbound, types.Point[int16], bool) {
			packets, end, ok := a.b.Teleport(a.wz, dir, d.Range)
			if !ok {
				return nil, end, false
			}
			tick := a.tick32()
			use := &request.ActiveSkill{OldX: int16(tick), OldY: int16(tick >> 16), SkillID: skill, SkillLevel: uint8(a.b.Skills[skill])}
			return append([]bot.Outbound{use}, packets...), end, true
		}
		if !jump.prepare(a) || !e.inZone(a, jump.end) || jump.end.Y > me.Y+sameFloor {
			continue
		}
		if !e.secure(a, jump.end) {
			continue
		}
		if e.walk != nil {
			e.walk.stop(a)
		}
		e.walk, e.walkGoal = jump, jump.end
		a.metrics.add(&a.metrics.Teleports, 1)
		e.walk.tick(a)
		return true
	}
	return false
}

// teleport is the teleport skill the bot has learned, or 0.
func (e *huntExec) teleport(a *BotActor) uint32 {
	for _, skill := range teleports {
		if a.skill(skill) != nil {
			return skill
		}
	}
	return 0
}
