package load

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// Heal hurts undead mobs; the client sends it as a magic attack on them.
const healSkill = 2301002

// The bot gives up on a target it has walked toward this long without getting it in reach.
const unreachable = 10 * time.Second

// The basic actions by the weapon's WZ attack number (1 to 9), as indexes of actionNames: the swings of
// Weapon_PickSwingAction (0x63A97F, table 0x96FF38), the shots of Skill_ShootAction (0x63ABB5, table 0x9700E8) and
// the spells of Weapon_PickMagicAction (0x63AC38, table 0x970208), each the row 2n-2 of its table. A skill of
// skillType 3 takes the final actions of row 2n-1 instead. Another client plays an attack only when its action is the
// skill's own or, for a skill without one, in the row it takes for the weapon (UserRemote_CanPlayAttack 0x78BB17).
var (
	swingActions      = [10][]uint8{1: {5, 6, 7, 16, 17}, 2: {10, 13, 14, 19, 20}, 3: {9, 11}, 4: {9, 19}, 5: {9, 10, 11, 16, 17}, 6: {6}, 7: {16, 17}, 8: {16, 17}, 9: {9, 10, 10}}
	shotActions       = [10][]uint8{3: {22}, 4: {23}, 7: {24, 25, 26}, 9: {92}}
	spellActions      = [10][]uint8{1: {28, 29}, 6: {28, 29}}
	finalSwingActions = [10][]uint8{1: {8, 18}, 2: {15, 21}, 3: {27}, 5: {12, 18}}
	finalShotActions  = [10][]uint8{3: {27}, 4: {23}, 7: {24, 25, 26}, 9: {92}}
)

// huntExec is the repeat hunt of one map: hit what is in reach, walk to the next mob in the zone, pick up the
// bot's drops, and patrol the zone's spawn points when nothing is in sight. It ends when one of the brain's
// limits is crossed, so the brain decides again.
type huntExec struct {
	act   *Action
	mapID uint32
	// zone is the part of the map the bot hunts in its party (BotActor.zone), nil for all of it.
	zone      zone
	walk      *moveExec
	walkGoal  types.Point[int16]
	nextSwing time.Time
	// low is whether HP or MP was under its ratio when the hunt last looked.
	low       bool
	waypoints []types.Point[int16]
	way       int
	laps      int
	lastKill  time.Time
	// pace is what the bot's plan earns a second, its MP and blows priced: the spot it walks to, the mobs it walks or
	// stands for, or the strike it last stood to make; every walk to mobs is one of these. lap is the strike the plan
	// makes there over and over, none without a plan. A strike on the way holds the walk for its action, so it must earn
	// at least that (aim).
	pace float64
	lap  attackOption
	// drops is the meso the drops of a kill of each mob bring the bot (mobDrops), the same while it hunts.
	drops map[uint32]float64
}

func newHuntExec(a *BotActor, act *Action) *huntExec {
	e := &huntExec{act: act, mapID: a.b.Map, lastKill: a.now, drops: make(map[uint32]float64)}
	paid := pointTimes{hp: act.HPTime, mp: act.MPTime, meso: act.MesoTime}
	if a.pointPaid != nil {
		paid.spare = a.pointPaid.spare
	}
	a.pointPaid = &paid
	if a.crew != nil {
		e.zone = a.zone(act)
	}
	if m := a.wz.Maps[a.b.Map]; m != nil {
		for _, sp := range m.MobSpawns {
			if e.inZone(a, sp.Position) {
				e.waypoints = append(e.waypoints, sp.Position)
			}
		}
		slices.SortFunc(e.waypoints, func(p, q types.Point[int16]) int { return int(p.X) - int(q.X) })
	}
	return e
}

// inZone reports whether pos lies in the bot's part of the map: over one of its floors, between its ends.
func (e *huntExec) inZone(a *BotActor, pos types.Point[int16]) bool {
	return e.zone.holds(a.wz.Maps[e.mapID], pos)
}

// idle reports whether the character stands still between swings, when the client regenerates.
func (e *huntExec) idle(a *BotActor) bool {
	return (e.walk == nil || !e.walk.moving(a)) && !a.now.Before(a.acting) && !a.now.Before(e.nextSwing)
}

func (e *huntExec) tick(a *BotActor) status {
	if a.b.Map != e.mapID {
		return failWith("TRANSFERRED")
	}
	// A walk goes on while the character acts: a teleport cast in a spell's action and a jump that strikes in the
	// air both play their path under it.
	if e.walk != nil {
		e.walk.tick(a)
	}
	if f := a.following(); f != nil && !a.now.Before(f.at) && !e.walk.follows(a, f) && !a.body.fall.follows(a, f) {
		if st := e.finalAttack(a, f); st.kind == failed {
			return st
		}
	}
	// HP or MP falling under the line the brain last told (lines) asks it again while the hunt goes on, in a spell's
	// action too, as the client drinks whatever the character does (Action.anytime).
	b := a.b
	low := b.MaxHP > 0 && float64(b.HP)/float64(b.MaxHP) < a.lines.hp || b.MaxMP > 0 && float64(b.MP)/float64(b.MaxMP) < a.lines.mp
	if low && !e.low {
		a.event("low")
	}
	e.low = low
	if a.now.Before(e.nextSwing) || a.now.Before(a.acting) {
		return status{kind: running}
	}
	if st, crossed := e.limits(a); crossed {
		return st
	}
	me, _ := a.b.Position(a.wz)
	if a.held != nil {
		return e.hold(a, me)
	}
	walking := e.walk != nil && e.walk.moving(a)
	// A walk off the floor goes on as the route goes, to the floor or rope it was making for: a halt in the air drops
	// the character short of the rope it then jumps for again, and one on a rope leaves it hanging there under the
	// mobs' fire, which throws it off.
	if walking && (a.b.Aloft() || a.b.OnRope()) {
		return status{kind: running}
	}

	if !walking && e.kite(a, me) {
		return status{kind: running}
	}
	// A player goes for a pile before the next strike when its first drop is about to vanish, and for the rest once
	// nothing is left to hit. Weighing drops only once nothing was in reach left two thirds of the meso on a ground
	// that always held a mob to strike (docs/bot-history.ko.md 2026-12-10).
	facing := a.b.Stance%2 != 0
	o := e.strikeFrom(a, me, arrival{}, nil, a.spare())
	prey := me
	if len(o.targets) > 0 {
		prey = a.b.Mobs[o.targets[0]].Position
	}
	if dropID, drop, ok := e.drop(a, me, len(o.targets) > 0, false); ok {
		return e.pickUp(a, dropID, drop)
	}
	if len(o.targets) > 0 && !o.jump {
		// The character holds still while it swings. Where a hit that lands meanwhile throws it off its floor, it gets
		// to a secure point striking on the way, a jump that shoots or a teleport, where it has one; else the swing
		// here is worth what it is with the climb back counted, against a better spot.
		lock := strikeTime(o.skill, a.meanDelay(o.skill, a.stats()))
		if !walking && !a.body.endures(me, lock) && e.evade(a, me) {
			return status{kind: running}
		}
		// A player walks in among the mobs where its crowd attack strikes more of them than it does from here, the walk
		// counted, rather than picking off one far mob after another with a single-target shot. Weighing a strike here
		// only against the forecast pace of the ground, which the walks between crowds pull down, kept the bot shooting
		// lone mobs from afar (docs/bot-history.ko.md 2026-12-10).
		here := e.rate(a, a.stats(), me, arrival{}, o, 0)
		plans := e.bide(a, me)
		// A Rush or a wait for the mobs beats the walk under way as well as the strike here: weighed against the strike
		// alone, they went out on the way to a spot worth more, and the floor ends a Dark Knight walked to in order to
		// rush every mob ahead were never rushed from (docs/bot-history.ko.md 2026-12-17).
		goal, onWay := e.leads(a, here)
		if st, ok := e.rush(a, me, prey, max(here, goal), walking, plans); ok {
			return st
		}
		if st, ok := e.await(a, me, prey, max(here, goal), walking, plans); ok {
			return st
		}
		if onWay {
			e.bound(a, me, e.walkGoal, goal)
			return status{kind: running}
		}
		// A walk under way was the spot worth most with its walk counted; once the strike here beats where it goes, the
		// bot strikes here, as a player shoots what comes into reach on the way. Picking a new spot from each point of
		// the walk chased the mobs as they moved: half the walks of a Bowmaster changed goal before a strike, and the
		// strike at the end hit fewer mobs than planned (docs/bot-history.ko.md 2026-12-18).
		if !walking {
			if c, ok := e.spot(a, me, prey, here); ok {
				e.head(a, me, here, c)
				return status{kind: running}
			}
		}
		// A walk on a floor breaks off where the character is and the strike goes at once; one in the air flies
		// on, and the strike waits for it.
		if walking {
			if e.walk.cut(a); e.walk.moving(a) {
				return status{kind: running}
			}
		}
		e.aimFor(here, o)
		if leap, ok := e.jumpOn(a, me, o); ok {
			a.metrics.add(&a.metrics.Leaps, 1)
			e.takeOff(a, leap)
			return status{kind: running}
		}
		return e.swing(a, me, o)
	}

	// With no strike from where it stands, the bot goes where a strike is worth most (spot), as it does with one: a
	// mob there that gives no exp is worth nothing and draws it nowhere. A strike that takes a jump goes out on it.
	here := 0.0
	if len(o.targets) > 0 {
		here = e.rate(a, a.stats(), me, arrival{}, o, 0)
	}
	plans := e.bide(a, me)
	goal, onWay := e.leads(a, here)
	if st, ok := e.rush(a, me, prey, max(here, goal), walking, plans); ok {
		return st
	}
	if st, ok := e.await(a, me, prey, max(here, goal), walking, plans); ok {
		return st
	}
	if onWay {
		e.bound(a, me, e.walkGoal, goal)
		return status{kind: running}
	}
	if c, ok := e.spot(a, me, prey, here); ok {
		e.head(a, me, here, c)
		return status{kind: running}
	}
	if here > 0 {
		// A walk on a floor breaks off where the character is and the strike goes at once; one in the air flies
		// on, and the strike waits for it.
		if walking {
			if e.walk.cut(a); e.walk.moving(a) {
				return status{kind: running}
			}
		}
		e.aimFor(here, o)
		if leap := newLeap(a, 0, o.left != facing, e.aim(a)); leap.prepare(a) && leap.struck() {
			a.metrics.add(&a.metrics.Leaps, 1)
			e.takeOff(a, leap)
			return status{kind: running}
		}
	}
	// spot weighs no point the walk gets to only past where a hit throws the bot below every floor (Way.Exposed); a
	// player closes in on the mobs all the same. A bot that walked its patrol instead earned a Priest 95 at 230040200
	// 8% less.
	if oid, mob, ok := e.nearest(a, me); ok {
		e.approach(a, me, mobKey(oid), e.standFor(a, me, mob))
		return status{kind: running}
	}

	if dropID, drop, ok := e.drop(a, me, false, true); ok {
		return e.pickUp(a, dropID, drop)
	}

	if e.walk != nil && e.walk.moving(a) {
		return status{kind: running}
	}
	if len(e.waypoints) == 0 {
		return failWith("NO_SPAWNS")
	}
	e.way = (e.way + 1) % len(e.waypoints)
	if e.way == 0 {
		e.laps++
		if e.laps >= 2 && a.now.Sub(e.lastKill) > time.Minute {
			return failWith("EMPTY")
		}
	}
	e.walkTo(a, e.waypoints[e.way])
	return status{kind: running}
}

// limits ends the hunt when one of the brain's thresholds is crossed: projectiles, free slots.
func (e *huntExec) limits(a *BotActor) (status, bool) {
	if v, ok := e.act.Until["projectiles"]; ok && float64(a.projectiles()) < v {
		return status{kind: done}, true
	}
	if v, ok := e.act.Until["free_slots"]; ok && float64(min(a.freeSlots(constant.InventoryTypeEquipment), a.freeSlots(constant.InventoryTypeETC))) < v {
		return status{kind: done}, true
	}
	return status{}, false
}

// goTo walks toward p unless the walk under way already ends close to it. It reports false where the way there passes
// a point where a mob's hit throws the bot below every floor (Bot.Travel).
func (e *huntExec) goTo(a *BotActor, p types.Point[int16]) bool {
	if e.walk == nil || !e.walk.moving(a) {
		if travel, ok := a.b.Travel(a.wz, a.mobs.fire()); ok {
			if way, ok := travel(p); ok && way.Exposed {
				return false
			}
		}
	}
	e.walkTo(a, p)
	return true
}

// walkTo walks toward p unless the walk under way already ends close to it, under fire or not: the patrol walks so
// when nothing else is left to the hunt, as standing where nothing is in reach earns nothing at all.
func (e *huntExec) walkTo(a *BotActor, p types.Point[int16]) {
	if e.walk != nil && e.walk.moving(a) {
		// A goal a little farther the same way is walked on to: kept for later, it is a step of its own after a stop.
		me, _ := a.b.Position(a.wz)
		farther := a.b.Foothold > 0 && absDiff(me.X, p.X) >= absDiff(me.X, e.walkGoal.X)+spotStep && (p.X > me.X) == (e.walkGoal.X > me.X)
		if absDiff(e.walkGoal.X, p.X) < 60 && absDiff(e.walkGoal.Y, p.Y) < 30 && !farther {
			return
		}
		// A walk to another floor goes on while its goal stays on that floor: a mob there moves along it, and a route
		// for each of its steps turns the bot back and forth under it.
		m := a.wz.Maps[a.b.Map]
		if to := lanes.find(m, p); to != nil && to == lanes.find(m, e.walkGoal) && to != lanes.find(m, me) {
			return
		}
		// A character in the air or on a rope ends that first; one on a floor turns or goes on from its stride. A jump
		// the walk took off on is the walk's to the end: a walk put in its place took over from the takeoff, found no
		// route from the top of the jump, and left a Bishop hanging there for the rest of the run
		// (docs/bot-history.ko.md 2026-12-21).
		if a.b.Aloft() || a.b.OnRope() {
			e.walk.stop(a)
			return
		}
	}
	e.redirect(a, p)
}

// redirect walks to p from where the moves sent leave the character, at the pace it has there, in place of the rest of
// the walk under way: a player changes its mind without letting go of the arrow keys first.
func (e *huntExec) redirect(a *BotActor, p types.Point[int16]) {
	e.walk, e.walkGoal = newMoveExec(a, p, e.aim(a)), p
	if st := e.walk.tick(a); st.kind == failed {
		e.walk = nil
	}
}

// The client sends a skill use only 300 ms after its last exclusive request (Skill_SendGenericPacket 0x7BFDC2).
const skillUseGap = 300 * time.Millisecond

// ambush casts the skill on the mobs in its box as the client does: a skill use that names them (Skill_UseOnMobs
// 0x7BCE88), with the time of the skill's own action, which the character plays meanwhile (Skill_SendGenericPacket
// 0x7BFD9D). The client sets the mobs after their caster as a hit does.
func (e *huntExec) ambush(a *BotActor, skill uint32, action uint8, targets []uint32) status {
	if !a.lockExclusive(skillUseGap) {
		return status{kind: running}
	}
	delay := a.actionDelay(skill, action, a.stats())
	tick := a.tick32()
	pkt := &request.ActiveSkill{OldX: int16(tick), OldY: int16(tick >> 16), SkillID: skill, SkillLevel: uint8(a.b.Skills[skill]), Mobs: targets, Delay: uint16(delay.Milliseconds())}
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	pairs := make([]dto.AttackPair, len(targets))
	for i, oid := range targets {
		pairs[i].OID = oid
	}
	a.strikeSent(&strike{delay: delay, targets: targets, pairs: pairs})
	return status{kind: running}
}

// A bolt flies from 50 px to 300 px in front of the caster (UserLocal_TryMagicAttack 0x7AC0B3, 0x7AC198).
const (
	boltNear = 50
	boltFar  = 300
)

// The client looks for the mob a shot or a bolt hits in 20 px slices from near to far in front, each a quarter of
// its distance high above and below a point 28 px over the feet, and takes the first it meets (sub_5B88AE, called
// from 0x7AA5F3 and 0x7AC1E3).
const (
	fanSlice  = 20
	fanSlope  = 4
	fanCenter = 28
)

// strikeZone is where an attack finds its mobs: its box, or for a shot or a bolt the fan it flies along, whose bounds
// box holds.
type strikeZone struct {
	box                  types.Rect[int32]
	fan                  bool
	x, y, near, far, dir int32
	// spot marks a box the server puts a status in on the mobs that stand in it, whichever the client names: it
	// finds them by where they stand, not by their frame (the game's combat.for_each_mob_in_skill_area).
	spot bool
}

// moved is the zone of the same attack made from me rather than from the origin.
func (z strikeZone) moved(me types.Point[int16]) strikeZone {
	x, y := int32(me.X), int32(me.Y)
	z.box = types.Rect[int32]{Left: z.box.Left + x, Top: z.box.Top + y, Right: z.box.Right + x, Bottom: z.box.Bottom + y}
	z.x, z.y = z.x+x, z.y+y
	return z
}

// meets reports whether a mob standing at pos with its frame box body lies in the zone (MobPool_FindInRect
// 0x5B839E).
func (z strikeZone) meets(pos types.Point[int16], body types.Rect[int32]) bool {
	switch {
	case z.spot:
		return z.box.ContainsPoint(types.Point[int32]{X: int32(pos.X), Y: int32(pos.Y)})
	case !z.fan:
		return z.box.Intersects(body)
	}
	for near := z.near; near < z.far; near += fanSlice {
		far, half := min(near+fanSlice, z.far), near/fanSlope
		slice := types.Rect[int32]{Left: z.x + near, Top: z.y - half, Right: z.x + far, Bottom: z.y + half}
		if z.dir < 0 {
			slice.Left, slice.Right = z.x-far, z.x-near
		}
		if slice.Intersects(body) {
			return true
		}
	}
	return false
}

// fanZone is the fan from near to far in front of me, facing left or right.
func fanZone(me types.Point[int16], near, far int32, left bool) strikeZone {
	z := strikeZone{fan: true, x: int32(me.X), y: int32(me.Y) - fanCenter, near: near, far: far, dir: 1}
	z.box = types.Rect[int32]{Left: z.x + near, Top: z.y - far/fanSlope, Right: z.x + far, Bottom: z.y + far/fanSlope}
	if left {
		z.dir = -1
		z.box.Left, z.box.Right = z.x-far, z.x-near
	}
	return z
}

// area is where an attack with the action finds its mobs from where the bot stands facing the given way. A spell of
// areaSpells and a skill with an lt/rb box hit in that box, the same box the server checks; any other spell flies as
// a bolt, and a shot with no box of its own flies the weapon's shooting range, a basic one from past the swing it
// would make up close. A swing with no box of its own, basic or a skill's, hits in the weapon's afterimage box of the
// action (UserLocal_TryNormalAttack takes it at 0x7A80DC when Rect_IsEmpty 0x5F99BD finds the skill's box empty at
// 0x7A7E9F); false where that has no box.
func (a *BotActor) area(skill uint32, action uint8, me types.Point[int16], left bool) (strikeZone, bool) {
	d := a.skill(skill)
	boxed := d != nil && (d.LT != (types.Vector2[int32]{}) || d.RB != (types.Vector2[int32]{}))
	x, y := int32(me.X), int32(me.Y)
	switch {
	case skill == healSkill && boxed:
		// Heal looks for undead mobs in its box shrunk to 0.6 (UserLocal_TryMagicAttack 0x7AC644, dbl_8F5250).
		r := d.Area(0, 0, left)
		return strikeZone{box: types.Rect[int32]{Left: x + r.Left*3/5, Top: y + r.Top*3/5, Right: x + r.Right*3/5, Bottom: y + r.Bottom*3/5}}, true
	case d != nil && a.magicSkill(skill) && traitOf(skill).area:
		return strikeZone{box: d.Area(x, y, left)}, true
	case a.magicSkill(skill):
		return fanZone(me, boltNear, boltFar, left), true
	case boxed:
		return strikeZone{box: d.Area(x, y, left), spot: traitOf(skill).ambush}, true
	case !a.needsProjectile(skill):
		box, ok := a.swingBox(action, me, left)
		return strikeZone{box: box}, ok
	}
	near := int32(0)
	if skill == 0 {
		near = a.swingReach()
	}
	reach := int32(a.stats().shootRange)
	if d != nil && traitOf(skill).ownRange {
		reach = int32(d.Range)
	}
	return fanZone(me, near, reach, left), true
}

// swingReach is how far in front a basic shot starts. The client first rolls the swing the weapon would make up
// close and, as this client never swings a ranged weapon, shoots from the front of that swing's box on: its
// afterimage box at the first level, at most 65 px in (UserLocal_TryNormalAttack 0x7A8111, 0x7A836F). The bot takes
// the mean over the swings the roll picks from, so the same shot finds the same mobs each time it is weighed.
func (a *BotActor) swingReach() int32 {
	s := a.stats()
	weapon, ok := a.wz.Items[s.weaponID].(*wz.Weapon)
	if !ok {
		return 0
	}
	levels := a.wz.AfterImages[weapon.AfterImage]
	if len(levels) == 0 {
		return 0
	}
	sum, n := int32(0), int32(0)
	for _, action := range swingActions[s.weaponAttack] {
		if box, ok := levels[0][actionNames[action]]; ok {
			sum += -min(max(box.Left, -65), box.Right-1)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

// savageBox is the box the client gives Savage Blow's action whatever the weapon, as no afterimage draws it
// (AfterImage_GetBox 0x411F60).
var savageBox = types.Rect[int32]{Left: -88, Top: -62, Right: -18, Bottom: -6}

// swingBox is the box a swing of the action hits in front of the bot at me: the weapon's afterimage box of the
// action at the level of its mastery, the mastery value Skill_WeaponMastery (0x6392AF) gives, which is 0 for a
// weapon that shoots (AfterImage_MakePath 0x793442 names the level). The box is drawn facing left and mirrored to
// the right (0x7A8153).
func (a *BotActor) swingBox(action uint8, me types.Point[int16], left bool) (types.Rect[int32], bool) {
	s := a.stats()
	weapon, ok := a.wz.Items[s.weaponID].(*wz.Weapon)
	if !ok {
		return types.Rect[int32]{}, false
	}
	level := s.mastery
	if s.weapon.shoots() {
		level = 0
	}
	levels := a.wz.AfterImages[weapon.AfterImage]
	var box types.Rect[int32]
	switch {
	case action == actionCodes["savage"]:
		box = savageBox
	case level < len(levels):
		if box, ok = levels[level][actionNames[action]]; !ok {
			return types.Rect[int32]{}, false
		}
	default:
		return types.Rect[int32]{}, false
	}
	x, y := int32(me.X), int32(me.Y)
	if left {
		return types.Rect[int32]{Left: x + box.Left, Top: y + box.Top, Right: x + box.Right, Bottom: y + box.Bottom}, true
	}
	return types.Rect[int32]{Left: x - box.Right, Top: y + box.Top, Right: x - box.Left, Bottom: y + box.Bottom}, true
}

// attacks are the attacks the bot makes on its map, the basic one among them, the one worth most a second first: the
// exp of a full crowd of the map's mobs over the casts that kill it, each kind by its share of them, as the hunt
// weighs a strike (pick). An attack the mobs are immune to, or Heal among the living, comes last, as it is worth
// nothing there. They are ranked once between two packets, as the stats are.
func (a *BotActor) attacks() []uint32 {
	if a.ranked != nil && a.rankedOn == a.b.Map {
		return a.ranked
	}
	list := []uint32{0}
	for skill, level := range a.b.Skills {
		if level > 0 && (skill == healSkill || a.strikes(skill)) {
			list = append(list, skill)
		}
	}
	mobs := make(map[*wz.Mob]int)
	if m := a.wz.Maps[a.b.Map]; m != nil {
		for _, sp := range m.MobSpawns {
			if mob := a.wz.Monsters[sp.ID]; mob != nil && !mob.Boss && !mob.Invincible {
				mobs[mob]++
			}
		}
	}
	s := a.stats()
	worth := make(map[uint32]float64, len(list))
	for _, skill := range list {
		n := a.mobCount(skill)
		for mob, count := range mobs {
			if skill == healSkill && !mob.Undead {
				continue
			}
			hp := math.Max(float64(mob.MaxHP), 1)
			casts := 0.0
			for i := range n {
				dealt := s.worth(a, foe{Mob: mob}, skill, i, n, hp)
				if dealt <= 0 {
					casts = math.Inf(1)
					break
				}
				casts = max(casts, math.Ceil(hp/dealt))
			}
			worth[skill] += float64(count) * float64(n) * float64(mob.EXP) / casts
		}
		worth[skill] /= a.attackTime(skill, a.meanDelay(skill, s), n).Seconds()
	}
	slices.SortFunc(list, func(p, q uint32) int {
		return cmp.Or(cmp.Compare(worth[q], worth[p]), cmp.Compare(q, p))
	})
	a.ranked, a.rankedOn = list, a.b.Map
	return list
}

// dearest is the most MP an attack of the bot takes, of those its MP ever pays for.
func (a *BotActor) dearest() int {
	most := 0
	for _, skill := range a.attacks() {
		if cost := a.mpCost(skill); cost <= int(a.b.MaxMP) {
			most = max(most, cost)
		}
	}
	return most
}

// finalAttack makes the Final Attack that follows the last attack of a character no walk has: the client attacks once
// more with it, the way the character faces, on what it finds then, and holds the character for its action
// (UserLocal_FireFinalAttack 0x7BF751).
func (e *huntExec) finalAttack(a *BotActor, f *finalSwing) status {
	a.final = nil
	if a.b.OnRope() {
		return status{kind: running}
	}
	me, _ := a.b.Position(a.wz)
	pkt, st, ok := a.swingFinal(f, me, a.b.Stance%2 != 0, a.b.Foothold == 0, nil)
	if !ok {
		return status{kind: running}
	}
	// The client counts in place a swing that hits nothing and every shot.
	if (len(st.targets) == 0 || a.needsProjectile(f.skill)) && !a.inPlace.attack(me) {
		return status{kind: running}
	}
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	a.strikeSent(st)
	return status{kind: running}
}

// attackOption is an attack the bot makes from a point: the skill and the mobs it hits, with the exp its hits there are
// worth and the seconds it costs, its action and its MP at its price (Action.MPTime); hold is the seconds of its
// action alone, which the character stands still for. left is the way it faces, and jump tells a strike made at the top
// of a jump straight up from the point (strikeFrom).
type attackOption struct {
	skill   uint32
	left    bool
	jump    bool
	targets []uint32
	worth   float64
	// once is what the strike adds the first time only, as more casts of it do not: Showdown's mark.
	once float64
	took float64
	hold float64
	// casts is how many of it kill what it hits, cycle the exp of all their HP, and again the seconds before the client
	// lets the skill go once more (BotActor.again).
	casts int
	cycle float64
	again float64
	// then is the seconds the attack that finishes what a sparing one left takes (after).
	then float64
	// wounds are what the strike does to each mob it hits.
	wounds map[uint32]wound
}

// wound is what a strike does to one mob: the exp its damage is worth, the damage, what a cast of it takes of the mob at
// most, and the HP the mob had.
type wound struct {
	exp, dealt, cast, hp float64
}

// span is the seconds the casts that kill what the option hits take: one after another, each no sooner than the
// client lets the skill go again.
func (o attackOption) span() float64 {
	return o.took + float64(o.casts-1)*max(o.took, o.again) + o.then
}

// after is the sparing strike o with lap going on after it until what they hit is dead: o kills nothing however often it
// goes, so it is worth what it takes of the mobs lap does not hit and the casts it saves lap.
func (o attackOption) after(lap attackOption) attackOption {
	o.cycle, o.then = o.besides(lap), 0
	if lap.took > 0 {
		o.cycle += lap.cycle
		o.then = lap.span() - o.saves(lap)
	}
	return o
}

// besides is the exp of what the strike takes of the mobs lap, the strike a plan makes over and over where it goes,
// does not hit: the hunt kills them later all the same.
func (o attackOption) besides(lap attackOption) float64 {
	exp := 0.0
	for oid, b := range o.wounds {
		if _, ok := lap.wounds[oid]; !ok {
			exp += b.exp
		}
	}
	return exp
}

// saves is the seconds the strike takes off lap's casts: lap strikes until the mob it takes longest to kill dies, so
// what the strike takes of a mob lap hits counts only as it kills that mob in fewer casts of lap.
func (o attackOption) saves(lap attackOption) float64 {
	before, after := 0.0, 0.0
	for oid, b := range lap.wounds {
		if b.cast <= 0 {
			continue
		}
		before = max(before, math.Ceil(b.hp/b.cast))
		after = max(after, math.Ceil(math.Max(b.hp-o.wounds[oid].dealt, 0)/b.cast))
	}
	return (before - after) * max(lap.took, lap.again)
}

// pick chooses the attack of skills the bot can use now that is worth most a second on the mobs it would hit, over the
// casts of it that kill them all: the exp of their kills over the actions, each no sooner than the client lets the
// skill go again, and the MP at its price (Action.MPTime). A wounded mob's kill brings all its exp for the HP it has left:
// held to the share of its exp its HP left keeps, a Red Wyvern a Brandish left at a tenth of its HP was worth less than
// two whole ones a floor below, and a Hero left the top floor of 240040400 with mobs on it 12 times of 15
// (docs/bot-history.ko.md 2026-12-21). A player strikes a crowd until it is dead, so what a move that gathers one
// is worth is told by those casts, not by the next swing alone (gather, docs/bot-brain.ko.md 17). A crowd attack on one
// mob is worth what one hit of it is, so a strike on one mob wins there. On a tie the way the bot faces and the order
// of skills go first. A finisher spends the combo orbs the other attacks gain from, so it goes only when the orbs are
// worth spending (combo.spends). It weighs each action the client picks from by its chance, as the one it picks is
// known only once the attack goes (swung): weighed with one rolled for each point, the point that rolled the longest
// swing looked better than where the bot stood, and it walked on instead of striking. Weighing an attack by the kills
// it brings, as the forecast weighs a crowd, cast Meteor less and earned no more (docs/bot-history.ko.md 2026-12-06).
// A kill is worth its exp and its drops, at the price the brain puts on meso: priced without its
// drops, a Bishop on a ground that loses meso healed for its MP and killed a third as much (2026-12-16). Each second
// of an attack also costs the HP the ground's blows take meanwhile, at its price.
func (e *huntExec) pick(a *BotActor, me types.Point[int16], mobs arrival, skills []uint32, faces []bool, air bool, hit map[uint32]bool, left purse) attackOption {
	// The client makes no attack while the character holds a rope or ladder (UserLocal_TryNormalAttack 0x7A792A,
	// TryShootAttack and TryMagicAttack read the same VecCtrl+0x11C).
	if a.b.OnRope() {
		return attackOption{}
	}
	s := a.stats()
	// The exp of a kill, its drops counted at the hunt's exp a second (huntRate).
	kills, expUp := make(map[uint32]float64), a.expUp()
	killExp := func(model *wz.Mob) float64 {
		exp, ok := kills[model.ID]
		if !ok {
			drops, known := e.drops[model.ID]
			if !known {
				drops = a.mobDrops(model.ID)
				e.drops[model.ID] = drops
			}
			exp = float64(model.EXP)*expUp + drops*e.act.MesoTime*a.huntRate()
			kills[model.ID] = exp
		}
		return exp
	}
	var main, finisher attackOption
	var sparing []attackOption
	for _, skill := range skills {
		if !a.swings(skill, left, air) {
			continue
		}
		limit := a.mobCount(skill)
		delay := a.meanDelay(skill, s)
		hold := (strikeTime(skill, delay) + a.selfStun(skill)).Seconds()
		price := e.act.MPTime*float64(a.mpCost(skill)) + e.act.HPTime*float64(a.hpCost(skill))
		best := &main
		if sk := a.wz.Skills[skill]; sk != nil && sk.State() == wz.SkillStateCombo {
			best = &finisher
		}
		for _, left := range faces {
			finds := e.finds(a, skill, s, me, left, mobs, hit)
			targets := likely(finds, limit)
			if len(targets) == 0 {
				continue
			}
			took := a.attackTime(skill, delay, len(targets)).Seconds()*(1+e.act.HPUse*e.act.HPTime) + price
			w, once, cycle, casts := 0.0, 0.0, 0.0, 1
			wounds := make(map[uint32]wound)
			for _, f := range finds {
				hits := f.hits[:min(len(f.hits), limit)]
				for i, oid := range hits {
					model := a.wz.Monsters[a.b.Mobs[oid].MobId]
					hp := a.hpLeft(oid, model)
					dealt := s.worth(a, a.foe(oid), skill, i, len(hits), hp)
					exp := killExp(model) / math.Max(float64(model.MaxHP), 1)
					mark := float64(a.b.MobBuffs[oid][constant.MobBuffShowdown])
					w += f.share * dealt * exp * (100 + mark) / 100
					dmg := s.worth(a, a.foe(oid), skill, i, len(hits), math.Inf(1))
					// A mob the attack takes nothing of, or leaves 1 HP, is not killed by its casts.
					if traitOf(skill).sparing && !model.Boss {
						dmg = 0
					}
					prev := wounds[oid]
					wounds[oid] = wound{exp: prev.exp + f.share*dealt*exp*(100+mark)/100, dealt: prev.dealt + f.share*dealt, cast: max(prev.cast, dmg), hp: hp}
					if dmg > 0 {
						cycle += f.share * killExp(model) * (100 + mark) / 100
						casts = max(casts, int(math.Ceil(hp/dmg)))
					}
					if x, prop := a.mark(skill); x > mark {
						once += f.share * prop * math.Max(hp-dealt, 0) * exp * (x - mark) / 100
					}
				}
			}
			o := attackOption{skill: skill, left: left, targets: targets, worth: w, once: once, took: took, hold: hold, casts: casts, cycle: cycle, again: a.again(skill).Seconds(), wounds: wounds}
			if traitOf(skill).sparing && cycle == 0 {
				sparing = append(sparing, o)
				continue
			}
			if best.took == 0 || (o.cycle+o.once)/o.span() > (best.cycle+best.once)/best.span() {
				*best = o
			}
		}
	}
	lap := main
	for _, o := range sparing {
		if o = o.after(lap); main.took == 0 || o.cycle/o.span() > (main.cycle+main.once)/main.span() {
			main = o
		}
	}
	best := main
	if c, ok := a.combo(); ok && finisher.worth > 0 && c.spends(main.worth, main.took, finisher.worth, finisher.took) {
		best = finisher
	}
	if best.cycle+best.once <= 0 {
		return attackOption{}
	}
	return best
}

// again is how long after a cast of the skill the client lets it go once more: its cooldown, and for a swing that
// shoves mobs the rest after a Rush that hit (rushRest).
func (a *BotActor) again(skill uint32) time.Duration {
	var wait time.Duration
	if d := a.skill(skill); d != nil {
		wait = d.Cooldown
	}
	if traitOf(skill).shove == shoveRush {
		wait = max(wait, rushRest)
	}
	return wait
}

// mark is the exp percent Showdown's mark adds to a mob the skill hits, and the chance it marks one; 0 for a skill
// that marks none.
func (a *BotActor) mark(skill uint32) (x, prop float64) {
	d := a.skill(skill)
	if !traitOf(skill).marks || d == nil {
		return 0, 0
	}
	prop = 1
	if d.Prop > 0 {
		prop = float64(d.Prop) / 100
	}
	return float64(d.X), prop
}

// strikeFrom is the attack worth most on the mobs the bot finds from at on a floor: one it makes standing there, or
// where none reaches a mob, one at the top of a jump straight up. A player strikes the mobs of a floor above so from the
// floor below, where they hold the rope between the two (gauntlet): a jump takes its rise and its action, or its whole
// flight where that is longer.
func (e *huntExec) strikeFrom(a *BotActor, at types.Point[int16], mobs arrival, hit map[uint32]bool, left purse) attackOption {
	facing := a.b.Stance%2 != 0
	faces := []bool{facing, !facing}
	if o := e.pick(a, at, mobs, a.attacks(), faces, false, hit, left); len(o.targets) > 0 {
		return o
	}
	height, rise := a.b.JumpTop(a.wz)
	if height == 0 {
		return attackOption{}
	}
	at.Y -= height
	o := e.pick(a, at, mobs, e.walkAttacks(a), faces, true, hit, left)
	if len(o.targets) > 0 {
		cycle := max(rise.Seconds()+o.hold, 2*rise.Seconds())
		o.jump, o.took, o.hold = true, o.took+cycle-o.hold, cycle
	}
	return o
}

// finds are the mobs of the hunt an attack with the skill may find (BotActor.finds).
func (e *huntExec) finds(a *BotActor, skill uint32, s charStats, me types.Point[int16], left bool, mobs arrival, skip map[uint32]bool) []finding {
	finds := a.finds(skill, s, me, left, mobs, skip)
	for i, f := range finds {
		finds[i].hits = slices.DeleteFunc(f.hits, func(oid uint32) bool { return !e.inZone(a, a.b.Mobs[oid].Position) })
	}
	return finds
}

// finding is the mobs an attack finds, nearest first, when the client plays an action that strikes in one zone, and the
// share of the actions it picks from that do.
type finding struct {
	share float64
	hits  []uint32
}

// finds are the mobs an attack with the skill from me facing left or right may find, past those in skip, for each zone
// its actions strike in. A stab reaches far and low and a swing near and high, so the mean of their boxes meets mobs
// that none of them does.
func (a *BotActor) finds(skill uint32, s charStats, me types.Point[int16], left bool, mobs arrival, skip map[uint32]bool) []finding {
	zones := a.zones(skill, s, left)
	finds := make([]finding, len(zones))
	for i, z := range zones {
		finds[i] = finding{share: z.share, hits: a.reached(skill, z.moved(me), me, mobs, skip)}
	}
	return finds
}

// likely are the mobs, limit at most, that the attack finds more often than not.
func likely(finds []finding, limit int) []uint32 {
	var sure []uint32
	shares := make(map[uint32]float64)
	for _, f := range finds {
		for _, oid := range f.hits[:min(len(f.hits), limit)] {
			was := shares[oid]
			shares[oid] += f.share
			if was <= 0.5 && shares[oid] > 0.5 {
				sure = append(sure, oid)
			}
		}
	}
	return sure[:min(len(sure), limit)]
}

// sharedZone is a zone an attack strikes in, from the origin, and the share of the actions the client picks from that
// strike there.
type sharedZone struct {
	strikeZone
	share float64
}

// zones are the zones the attacks with the skill facing left or right strike in over the actions the client picks from.
func (a *BotActor) zones(skill uint32, s charStats, left bool) []sharedZone {
	var zones []sharedZone
	actions := a.attackActions(skill, s)
	share := 1 / float64(len(actions))
	for _, action := range actions {
		z, ok := a.area(skill, action, types.Point[int16]{}, left)
		if !ok {
			continue
		}
		if i := slices.IndexFunc(zones, func(o sharedZone) bool { return o.strikeZone == z }); i >= 0 {
			zones[i].share += share
		} else {
			zones = append(zones, sharedZone{strikeZone: z, share: share})
		}
	}
	return zones
}

// reached are the mobs an attack of the skill in area from me reaches, nearest first, past those in skip.
func (a *BotActor) reached(skill uint32, area strikeZone, me types.Point[int16], mobs arrival, skip map[uint32]bool) []uint32 {
	var hits []uint32
	across := make(map[uint32]int16)
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.Invincible || skip[oid] || a.ambushed(skill, oid) {
			continue
		}
		if skill == healSkill && !model.Undead {
			continue
		}
		// The client hits a mob whose frame box meets the attack's (MobPool_FindInRect 0x5B839E).
		pos := mobs.finds(oid, mob, me)
		if area.meets(pos, model.BodyAt(pos, mob.Stance%2 != 0)) {
			hits = append(hits, oid)
			across[oid] = absDiff(pos.X, me.X)
		}
	}
	slices.SortFunc(hits, func(p, q uint32) int { return int(across[p]) - int(across[q]) })
	return hits
}

// inPlace is the client's count of the attacks made from one spot (UserLocal_LimitAttacksInPlace 0x7A9BB6, state at
// UserLocal+0x1CD0, limit 100 set at 0x7A1374). An attack 6 px or more across, or 150 px or more up or down, from
// the spot starts a new count there; past the limit the client makes no attack until the character moves.
type inPlace struct {
	at    types.Point[int16]
	count int
}

const (
	inPlaceLimit = 100
	// inPlaceStep is how far the bot steps toward its target once the client stops attacking from the spot.
	inPlaceStep = 16
)

// attack reports whether the client lets one more counted attack go from p, and counts it.
func (c *inPlace) attack(p types.Point[int16]) bool {
	if absDiff(c.at.X, p.X) >= 6 || absDiff(c.at.Y, p.Y) >= 150 {
		c.at, c.count = p, 0
		return true
	}
	if c.count >= inPlaceLimit {
		return false
	}
	c.count++
	return true
}

// swing sends attack o the way the client builds it and holds the character for the action's delay. It faces the way
// o was weighed facing: a mob under the bot hits one way and not the other, as its body is not even about its
// center, and facing it by its center made a Corsair shoot at the air 93 times and stand 95 s
// (docs/bot-history.ko.md 2026-12-17). Facing the other way, the client turns first, and records the turn on the path
// it sends every flush (Bot.Play): the users' clients sent no turn on its own before a strike, where the bot's did 11
// to 59 times in 10 minutes. The attack goes as soon as the turn has played: a tick later, a Marksman lost a tenth of a
// second on 31% of its shots.
func (e *huntExec) swing(a *BotActor, me types.Point[int16], o attackOption) status {
	// The other clients play an attack as it comes, so it waits for the moves before it to play: the character
	// attacks from where they end.
	if a.now.Before(a.played) {
		return status{kind: running}
	}

	skill, left := o.skill, o.left
	if left != (a.b.Stance%2 != 0) {
		face := a.b.Face(a.wz, left)
		if err := a.b.Play(face, a.now); err != nil {
			return failWith("SEND")
		}
		e.nextSwing = a.now.Add(playTime(face))
		a.wake(e.nextSwing)
		return status{kind: running}
	}

	action, hits := a.swung(skill, me, left, nil)
	magic := a.magicSkill(skill)
	// The client counts in place a swing that hits nothing and every shot.
	if (len(hits) == 0 || magic || a.needsProjectile(skill)) && !traitOf(skill).stream && !a.inPlace.attack(me) {
		step := types.Point[int16]{X: me.X + inPlaceStep, Y: me.Y}
		if left {
			step.X = me.X - inPlaceStep
		}
		e.goTo(a, step)
		return status{kind: running}
	}

	e.review(a, me, skill)
	if traitOf(skill).hold > 0 {
		return e.press(a, skill, left)
	}
	if traitOf(skill).ambush {
		return e.ambush(a, skill, action, hits)
	}
	pkt, st := a.attack(skill, action, me, left, hits, 0)
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	a.strikeSent(st)
	if magic {
		e.blink(a, me, st.cost.mp)
	}
	return status{kind: running}
}

// pickUp walks to the drop for the looter to pick it up, and what lies on the way.
func (e *huntExec) pickUp(a *BotActor, oid uint32, drop types.Point[int16]) status {
	if e.walk != nil && e.walk.moving(a) && a.b.Foothold > 0 {
		if !a.loot.reaches(e.walkGoal, drop) {
			e.redirect(a, drop)
		}
	} else if !e.goTo(a, drop) {
		a.fail(dropKey(oid), "EXPOSED")
	}
	return status{kind: running}
}

// ownActions are the actions a skill at d brings of its own, none for one played with the weapon's.
func ownActions(sk *wz.Skill, d *wz.SkillLevelData) []string {
	switch {
	case sk == nil || sk.FinalActions:
		return nil
	case d != nil && d.Action != "":
		return []string{d.Action}
	}
	return sk.Actions
}

// attackActions are the actions the character may play for the skill: the skill's own, or the basic or final attacks
// of the weapon, of which the client picks one at random. A skill of skillType 3 takes the weapon's final actions even
// with its own.
func (a *BotActor) attackActions(skill uint32, s charStats) []uint8 {
	sk := a.wz.Skills[skill]
	final := sk != nil && sk.FinalActions
	if names := ownActions(sk, a.skill(skill)); len(names) > 0 {
		actions := make([]uint8, len(names))
		for i, name := range names {
			actions[i] = actionCodes[name]
		}
		return actions
	}
	swing, shot := swingActions, shotActions
	if final {
		swing, shot = finalSwingActions, finalShotActions
	}
	table := swing
	switch {
	case a.magicSkill(skill):
		table = spellActions
	case a.needsProjectile(skill):
		table = shot
	}
	if list := table[s.weaponAttack]; len(list) > 0 {
		return list
	}
	return []uint8{actionCodes["swingO1"]}
}

// attackAction is the action the character plays for the skill, picked at random like the client.
func (a *BotActor) attackAction(skill uint32, s charStats) uint8 {
	actions := a.attackActions(skill, s)
	return actions[a.rng.IntN(len(actions))]
}

// swung is the action the client plays for an attack with the skill from me facing left or right, and the mobs it finds
// in the box of that action, past those in gone.
func (a *BotActor) swung(skill uint32, me types.Point[int16], left bool, gone map[uint32]bool) (uint8, []uint32) {
	action := a.attackAction(skill, a.stats())
	area, ok := a.area(skill, action, me, left)
	if !ok {
		return action, nil
	}
	hits := a.reached(skill, area, me, arrival{}, gone)
	return action, hits[:min(len(hits), a.mobCount(skill))]
}

// meanArea is where an attack with the skill finds its mobs on average over the actions the client picks from: the
// mean of their boxes. What weighs attacks still to come takes it, as the action of each is rolled only when it goes.
func (a *BotActor) meanArea(skill uint32, s charStats, me types.Point[int16], left bool) (strikeZone, bool) {
	var zone strikeZone
	var sum types.Rect[int32]
	n := int32(0)
	for _, action := range a.attackActions(skill, s) {
		z, ok := a.area(skill, action, types.Point[int16]{}, left)
		if !ok {
			continue
		}
		zone = z
		sum = types.Rect[int32]{Left: sum.Left + z.box.Left, Top: sum.Top + z.box.Top, Right: sum.Right + z.box.Right, Bottom: sum.Bottom + z.box.Bottom}
		n++
	}
	if n == 0 {
		return strikeZone{}, false
	}
	zone.box = types.Rect[int32]{Left: sum.Left / n, Top: sum.Top / n, Right: sum.Right / n, Bottom: sum.Bottom / n}
	return zone.moved(me), true
}

// meanDelay is how long the client holds the character in an attack with the skill on average over the actions it
// picks from.
func (a *BotActor) meanDelay(skill uint32, s charStats) time.Duration {
	actions := a.attackActions(skill, s)
	var sum time.Duration
	for _, action := range actions {
		sum += a.actionDelay(skill, action, s)
	}
	return sum / time.Duration(len(actions))
}

// actionDelay is how long the client holds the character in the action of the skill: the WZ frame delays scaled by
// attack speed, delay × (speed + 10) / 16 (0x7a91ce).
func (a *BotActor) actionDelay(skill uint32, action uint8, s charStats) time.Duration {
	delay := a.wz.Actions[actionNames[action]].Delay
	if delay == 0 {
		delay = 600
	}
	return time.Duration(delay*(s.degree(skill)+10)/16) * time.Millisecond
}

// magicSkill reports whether the attack goes out as a spell: an attack skill of the magicians, Heal on the undead
// included.
func (a *BotActor) magicSkill(skill uint32) bool {
	sk := a.wz.Skills[skill]
	return sk != nil && skill/1000000%10 == 2 && (sk.Attack || skill == healSkill)
}

// ranged reports whether the weapon throws or shoots: bows, crossbows, claws, guns.
func (a *BotActor) ranged() bool {
	return a.stats().weapon.shoots()
}

// needsProjectile reports whether the attack is fired from the ranged weapon: its basic attack and its skills, but for
// spells and the skills the client swings on its melee path.
func (a *BotActor) needsProjectile(skill uint32) bool {
	if !a.ranged() || a.magicSkill(skill) {
		return false
	}
	sk := a.wz.Skills[skill]
	return sk == nil || !sk.Melee
}

// soulArrow reports whether Soul Arrow is on: a bow or crossbow then shoots without arrows.
func (a *BotActor) soulArrow() bool {
	_, ok := a.b.Buff(constant.BuffFlagSoulArrow)
	return ok && a.stats().weapon.free
}

// capsule reports whether only one skill fires the bullet; any other shot passes over it (UserLocal_FindProjectile
// 0x7A2103).
func capsule(itemID uint32) bool {
	return slices.Contains(capsules, itemID/1000)
}

// projectile is the use-tab slot, and the item in it, that the client fires for the skill with a weapon of the type
// (UserLocal_FindProjectile 0x7A2103): the first slot holding as many as the skill throws (shots), of the skill's
// capsule when it has one, otherwise of what the weapon fires but a capsule; slot 0 when there is none. The server
// drops a shot from a slot holding fewer without a word.
func (a *BotActor) projectile(weaponType int, skill uint32) (int16, uint32) {
	need := a.shots(skill)
	first := func(fits func(itemID uint32) bool) (int16, uint32) {
		var slot int16
		var id uint32
		for s, item := range a.b.Items[constant.InventoryTypeConsume] {
			if s > 0 && int(item.Count) >= need && projectileFor(weaponType, item.ItemID) && fits(item.ItemID) && (slot == 0 || s < slot) {
				slot, id = s, item.ItemID
			}
		}
		return slot, id
	}
	if group := traitOf(skill).capsule; group != 0 {
		if slot, id := first(func(itemID uint32) bool { return itemID/1000 == group }); slot != 0 {
			return slot, id
		}
	}
	return first(func(itemID uint32) bool { return !capsule(itemID) })
}

// shots is how many projectiles the skill takes from one slot: its bulletConsume, else its bulletCount, else one, and
// twice that while Shadow Partner throws beside the bot (UserLocal_FindProjectile 0x7A2103).
func (a *BotActor) shots(skill uint32) int {
	n := 1
	if d := a.skill(skill); d != nil {
		switch {
		case d.BulletConsume > 0:
			n = d.BulletConsume
		case d.BulletCount > 0:
			n = d.BulletCount
		}
	}
	if _, ok := a.b.Buff(constant.BuffFlagShadowPartner); ok {
		n *= 2
	}
	return n
}

// ammoCost is the meso the projectiles the skill takes cost (shots): a recharge's price of them, or a shop's; nothing
// for a weapon that fires none, a bow under Soul Arrow, or when the bot carries none to price.
func (a *BotActor) ammoCost(skill uint32) float64 {
	if !a.ranged() || a.soulArrow() {
		return 0
	}
	_, id := a.projectile(a.stats().weaponType, skill)
	if id == 0 {
		return 0
	}
	if c, ok := a.wz.Items[id].(*wz.Consume); ok && c.GetTraits()&constant.ItemTraitRechargeable != 0 {
		return c.UnitPrice * float64(a.shots(skill))
	}
	return float64(a.brain.world.prices[id] * a.shots(skill))
}

// loaded reports whether a shot of the skill goes through: a melee swing, a spell, or a bow under Soul Arrow needs no
// projectile; any other needs the slot the client fires from (projectile) to hold what the server takes for the
// shot: the skill's bulletConsume, else the most of its bulletCount and attackCount, twice that beside Shadow Partner;
// of an item that is not recharged, all the bot carries of it counts (services/game Character.ammo). The client asks
// the slot for only the bulletConsume or bulletCount, so with fewer left there it fires from it on and on, and the
// server drops each shot.
func (a *BotActor) loaded(skill uint32) bool {
	if !a.needsProjectile(skill) || a.soulArrow() {
		return true
	}
	slot, id := a.projectile(a.stats().weaponType, skill)
	if slot == 0 {
		return false
	}
	taken := 1
	if d := a.skill(skill); d != nil {
		taken = max(1, d.BulletCount, d.AttackCount)
		if d.BulletConsume > 0 {
			taken = d.BulletConsume
		}
	}
	if _, ok := a.b.Buff(constant.BuffFlagShadowPartner); ok {
		taken *= 2
	}
	held := int(a.b.Items[constant.InventoryTypeConsume][slot].Count)
	if c, ok := a.wz.Items[id].(*wz.Consume); !ok || c.GetTraits()&constant.ItemTraitRechargeable == 0 {
		held = 0
		for _, item := range a.b.Items[constant.InventoryTypeConsume] {
			if item.ItemID == id {
				held += int(item.Count)
			}
		}
	}
	return held >= taken
}

// projectileSlot is the use-tab slot the client fires for the skill, 0 when there is none.
func (a *BotActor) projectileSlot(skill uint32) int16 {
	slot, _ := a.projectile(a.stats().weaponType, skill)
	return slot
}

// projectiles counts what the weapon fires; a weapon that fires nothing, or a bow under Soul Arrow, never runs out.
func (a *BotActor) projectiles() int {
	if !a.ranged() || a.soulArrow() {
		return math.MaxInt32
	}
	wt := a.stats().weaponType
	total := 0
	for _, item := range a.b.Items[constant.InventoryTypeConsume] {
		if projectileFor(wt, item.ItemID) && !capsule(item.ItemID) {
			total += int(item.Count)
		}
	}
	return total
}

// recharges is how many more the shop's recharge can put in, by each kind the weapon fires that has room.
func (a *BotActor) recharges() map[uint32]int {
	wt := a.stats().weaponType
	room := make(map[uint32]int)
	for _, item := range a.b.Items[constant.InventoryTypeConsume] {
		if !projectileFor(wt, item.ItemID) {
			continue
		}
		if full := a.rechargeTo(item.ItemID); int(item.Count) < full {
			room[item.ItemID] += full - int(item.Count)
		}
	}
	return room
}

// ammoStack is how many of what the weapon fires a slot holds: the most a recharge fills a slot the bot holds to, 0
// while it holds none.
func (a *BotActor) ammoStack() int {
	wt := a.stats().weaponType
	most := 0
	for _, item := range a.b.Items[constant.InventoryTypeConsume] {
		if projectileFor(wt, item.ItemID) {
			most = max(most, a.rechargeTo(item.ItemID))
		}
	}
	return most
}

// ammoAttack is the attack of the best of what the weapon fires that the bot holds, spent or not, 0 while it holds none.
func (a *BotActor) ammoAttack() int {
	wt := a.stats().weaponType
	best := 0
	for _, item := range a.b.Items[constant.InventoryTypeConsume] {
		if c, ok := a.wz.Items[item.ItemID].(*wz.Consume); ok && projectileFor(wt, item.ItemID) && !capsule(item.ItemID) {
			best = max(best, int(c.ScrollIncPAD))
		}
	}
	return best
}

// rechargeTo is the count a shop's recharge fills a slot of the kind to: the WZ capacity, or more once the bot has
// seen it hold more.
func (a *BotActor) rechargeTo(itemID uint32) int {
	model := a.wz.Items[itemID]
	if model == nil {
		return 0
	}
	return max(int(model.GetCapacity()), a.fullest[itemID])
}

func (a *BotActor) freeSlots(typ constant.InventoryType) int {
	limit := int(a.b.SlotLimits[typ])
	if limit == 0 {
		limit = 24
	}
	used := 0
	for slot := range a.b.Items[typ] {
		if slot > 0 {
			used++
		}
	}
	return limit - used
}

// nearest is the closest mob in the zone the bot has not given up on; a floor away costs more than a step.
func (e *huntExec) nearest(a *BotActor, me types.Point[int16]) (uint32, types.Point[int16], bool) {
	var best uint32
	var pos types.Point[int16]
	bestCost, found := math.MaxFloat64, false
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		// A mob that gives no exp is worth no strike (pick), so the bot that went to it would stand by it striking none.
		if model == nil || model.Invincible || model.EXP == 0 || !e.inZone(a, mob.Position) || a.blocked(mobKey(oid)) || a.outOfReach(me, mob.Position) {
			continue
		}
		cost := math.Abs(float64(mob.Position.X-me.X)) + 3*math.Abs(float64(mob.Position.Y-me.Y))
		if cost < bestCost {
			best, pos, bestCost, found = oid, mob.Position, cost, true
		}
	}
	return best, pos, found
}

// outOfReach reports whether a point, a mob's or one to strike from, stands on another floor than the bot's that the
// bot lately failed to reach (approach).
func (a *BotActor) outOfReach(me, at types.Point[int16]) bool {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, at)
	return floor != nil && floor != lanes.find(m, me) && a.blocked(floorKey(m.ID, floor))
}

// spotStep is how far apart the points of a floor are that spot weighs.
const spotStep = 20

// spotChoice is a point spot picks: what striking from there is worth a second with the way and the blows counted, the
// attack it makes there on how many mobs, and the walk there.
type spotChoice struct {
	at      types.Point[int16]
	rate    float64
	skill   uint32
	targets int
	walk    time.Duration
	lap     attackOption
}

// spot is the point where the bot's attacks are worth most per second, the way there and the blows there counted
// (rate), when that beats rate, what attacking from here is worth per second. The bot knows where every mob of the map
// stands: it weighs each point of any floor from which one of its attacks reaches a mob, near or across the map, so a
// crowd attack draws it in among the mobs, before them or under them, and a crowd that built up elsewhere draws it
// there once striking it is worth the walk.
func (e *huntExec) spot(a *BotActor, me, prey types.Point[int16], rate float64) (spotChoice, bool) {
	if a.b.Foothold <= 0 {
		return spotChoice{}, false
	}
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return spotChoice{}, false
	}
	m := a.wz.Maps[a.b.Map]
	s := a.stats()
	spare := a.spare()
	attacks := a.attacks()
	walks := e.walkAttacks(a)
	height, _ := a.b.JumpTop(a.wz)
	herd := a.mobs.herd()
	leaving := e.leaving(a, prey)
	var best spotChoice
	found := false
	seen := make(map[types.Point[int16]]bool)
	var footholds []wz.Foothold
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.Invincible || !e.inZone(a, mob.Position) || a.blocked(mobKey(oid)) || a.outOfReach(me, mob.Position) {
			continue
		}
		body := model.BodyAt(mob.Position, mob.Stance%2 != 0)
		for _, skill := range attacks {
			// A strike at the top of a jump finds the mob from as much lower a floor.
			lift := int16(0)
			if slices.Contains(walks, skill) && a.swings(skill, spare, true) {
				lift = height
			} else if !a.swings(skill, spare, false) {
				continue
			}
			for _, left := range []bool{false, true} {
				zones := a.zones(skill, s, left)
				if len(zones) == 0 {
					continue
				}
				box := zones[0].box
				for _, z := range zones[1:] {
					box = types.Rect[int32]{Left: min(box.Left, z.box.Left), Top: min(box.Top, z.box.Top), Right: max(box.Right, z.box.Right), Bottom: max(box.Bottom, z.box.Bottom)}
				}
				// A box of the attack, drawn from a point, meets the mob's body from the points of this box.
				from := types.Rect[int16]{Left: int16(body.Left - box.Right), Top: int16(body.Top - box.Bottom), Right: int16(body.Right - box.Left), Bottom: int16(body.Bottom-box.Top) + lift}
				footholds = footholds[:0]
				m.Footholds.QueryRange(from, &footholds)
				for _, fh := range footholds {
					if fh.Wall || fh.X1 >= fh.X2 {
						continue
					}
					lo, hi := max(float64(fh.X1), float64(from.Left)), min(float64(fh.X2), float64(from.Right))
					for x := math.Ceil(lo/spotStep) * spotStep; x <= hi; x += spotStep {
						at := types.Point[int16]{X: int16(x), Y: fh.SurfaceY(int16(x))}
						if at.Y < from.Top || at.Y > from.Bottom || seen[at] || !e.inZone(a, at) || absDiff(at.Y, me.Y) <= sameFloor && absDiff(at.X, me.X) < 6 || a.outOfReach(me, at) {
							continue
						}
						seen[at] = true
						// A walk a hit throws below every floor on the way does not get there.
						way, ok := travel(at)
						if !ok || way.Exposed {
							continue
						}
						walk := way.Time
						mobs := arrival{herd: herd, after: walk}
						o := e.strikeFrom(a, at, mobs, nil, spare)
						if len(o.targets) == 0 {
							continue
						}
						// The blows on the way only lower the rate there, so they are reckoned (Way.Toll) only for a
						// spot that beats the best without them.
						if e.rate(a, s, at, mobs, o, leaving(at, o.targets)) <= rate {
							continue
						}
						mobs.hp, mobs.mp = way.Toll()
						if r := e.rate(a, s, at, mobs, o, leaving(at, o.targets)); r > rate {
							rate, found = r, true
							best = spotChoice{at: at, rate: r, skill: o.skill, targets: len(o.targets), walk: walk, lap: o}
						}
					}
				}
			}
		}
	}
	return best, found
}

// leaving tells what going to a point of another floor than prey's costs on top of the way there, prey being where the
// mobs stand the bot strikes from where it is: the way back, its time with what the hits on it lose (Way.Time), when
// mobs the strike there (struck) leaves alive stay on prey's floor. The mobs it provoked go on chasing it and hold the
// ropes their attacks reach, wherever on their floor it comes back by then. A strike that takes every mob of that floor
// along needs no way back: the hunt goes on from there. Counting the way down and not the climb back made a drop to pick off one mob look
// cheap, and the climb to a floor that strikes the mobs below with those around it dear (docs/bot-history.ko.md
// 2026-12-12).
func (e *huntExec) leaving(a *BotActor, prey types.Point[int16]) func(to types.Point[int16], struck []uint32) time.Duration {
	m := a.wz.Maps[a.b.Map]
	home, fire := lanes.find(m, prey), a.mobs.fire()
	later := func(at types.Point[int16], after float64) bot.Shots {
		return fire(at, after+chaseBase.Seconds()*1000)
	}
	var left []uint32
	if home != nil {
		for oid, mob := range a.b.Mobs {
			model := a.wz.Monsters[mob.MobId]
			if model != nil && !model.Invincible && e.inZone(a, mob.Position) && !a.blocked(mobKey(oid)) && lanes.find(m, mob.Position) == home {
				left = append(left, oid)
			}
		}
	}
	back := make(map[*lane]time.Duration)
	return func(to types.Point[int16], struck []uint32) time.Duration {
		floor := lanes.find(m, to)
		if home == nil || floor == nil || floor == home || !slices.ContainsFunc(left, func(oid uint32) bool { return !slices.Contains(struck, oid) }) {
			return 0
		}
		lost, ok := back[floor]
		if !ok {
			if travel, ok := a.b.TravelFrom(a.wz, to, later); ok {
				way, _ := travel(prey)
				lost = way.Time
			}
			back[floor] = lost
		}
		return lost
	}
}

// aimFor makes the plan the bot hunts by: it earns pace a second, making strike lap over and over where it goes.
func (e *huntExec) aimFor(pace float64, lap attackOption) {
	e.pace, e.lap = pace, lap
}

// head walks to the spot picked over striking from here at rate here, and hunts at its pace.
func (e *huntExec) head(a *BotActor, me types.Point[int16], here float64, c spotChoice) {
	a.combatLog.write(fmt.Sprintf("%s %s spot from=(%d,%d) to=(%d,%d) here=%.0f there=%.0f skill=%d targets=%d walk=%.1fs map=%d",
		a.now.Format("15:04:05.000"), a.b.Name, me.X, me.Y, c.at.X, c.at.Y, here, c.rate, c.skill, c.targets,
		c.walk.Seconds(), a.b.Map))
	e.aimFor(c.rate, c.lap)
	if e.bound(a, me, c.at, c.rate) {
		return
	}
	e.approach(a, me, mobKey(c.lap.targets[0]), c.at)
}

// approach walks to the point to, where the bot strikes the mob of key. One it does not get to in time, or only under
// the mobs' fire, it gives up: the mob, or the floor of to where that is another floor than the bot's, as the climb
// there may keep it under the mobs' fire and knock it down whichever of them it goes after.
func (e *huntExec) approach(a *BotActor, me types.Point[int16], key string, to types.Point[int16]) {
	m := a.wz.Maps[a.b.Map]
	if floor := lanes.find(m, to); floor != nil && floor != lanes.find(m, me) {
		key = floorKey(m.ID, floor)
	}
	if a.chase.key != key {
		a.chase.key, a.chase.since = key, a.now
	} else if a.now.Sub(a.chase.since) > unreachable {
		a.fail(key, "UNREACHABLE")
		a.chase.key = ""
		return
	}
	if !e.goTo(a, to) {
		a.fail(key, "EXPOSED")
		a.chase.key = ""
	}
}

// leads reports whether the walk under way still leads to a point worth more a second than rate, striking from there
// with the rest of the walk counted (rate), and what that point is worth. The bot keeps on to where it was going while
// that is so, as a player does, rather than turning for each other point that looks a little better as the mobs move:
// the crowd it heads for comes at it as well. A walk that came to pass a point where a hit throws it below every floor,
// as a mob turned on it, leads nowhere (spot).
func (e *huntExec) leads(a *BotActor, rate float64) (float64, bool) {
	if e.walk == nil || !e.walk.moving(a) {
		return 0, false
	}
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return 0, false
	}
	way, ok := travel(e.walkGoal)
	if !ok || way.Exposed {
		return 0, false
	}
	mobs := arrival{herd: a.mobs.herd(), after: way.Time}
	o := e.strikeFrom(a, e.walkGoal, mobs, nil, a.spare())
	if len(o.targets) == 0 {
		return 0, false
	}
	there := e.rate(a, a.stats(), e.walkGoal, mobs, o, 0)
	return there, there > rate
}

// bound makes the way toward to on the bot's floor in a jump that strikes in the air (aim) in place of the walk there,
// where the strikes from where it lands beat rate, what the walk there is worth a second: the strike in the air is one
// of the casts that kill what the bot strikes where it lands, made in the flight as far as its action holds the
// character. The hunt asks it whenever its strike is ready and it moves along its floor: to a spot, for the mobs that
// come on, or on a walk under way. The user jumped and struck 0.07 s apart, took 88% of its jumps once the strike was
// ready and struck in 78-97% of them, and walked between strikes; the bot spent 70% of the time its strike was ready
// with a mob in reach walking or waiting for the mobs, and struck once there (docs/bot-history.ko.md 2026-12-14). A jump
// goes as fast along the floor as a walk, 120-125 px a second, so it costs what the action holds the character past the
// landing, but a short action also leaves the rest of the flight without a strike: a Captain that jumped whenever the
// jump struck earned 12% less, striking 10% less often.
func (e *huntExec) bound(a *BotActor, me, to types.Point[int16], rate float64) bool {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	if a.b.Foothold <= 0 || floor == nil || floor != lanes.find(m, to) || to.X == me.X {
		return false
	}
	dir := 1
	if to.X < me.X {
		dir = -1
	}
	leap := newLeap(a, dir, (dir < 0) != (a.b.Stance%2 != 0), e.aim(a))
	if !e.lands(a, me, leap) || !leap.struck() {
		return false
	}
	flight := leap.span()
	mobs := arrival{herd: a.mobs.herd(), after: flight}
	rest := e.strikeFrom(a, leap.end, mobs, nil, a.spare())
	if len(rest.targets) == 0 {
		return false
	}
	exp, secs, ok := e.stay(a, a.stats(), leap.end, mobs, rest, 0)
	if !ok || exp/(secs-min(rest.hold, flight.Seconds())) <= rate {
		return false
	}
	a.metrics.add(&a.metrics.Leaps, 1)
	e.takeOff(a, leap)
	return true
}

// rate is what the option is worth a second struck from at, with the walk there and the blows there counted: the bot
// stays for the strikes that kill what it hits, so the walk is spread over them with the HP and MP the blows on it take
// (arrival), and the mobs that can hit it there land their blows while it stands (exposure). left is what leaving for
// at loses the bot later (leaving). Priced by its time alone, a walk under a crowd's shots looked cheap: a Bowmaster
// walked 15 seconds from point to point through them and died (docs/bot-history.ko.md 2026-12-16).
func (e *huntExec) rate(a *BotActor, s charStats, at types.Point[int16], mobs arrival, o attackOption, left time.Duration) float64 {
	exp, secs, ok := e.stay(a, s, at, mobs, o, left)
	if !ok {
		return 0
	}
	return exp / secs
}

// stay is the exp and the seconds of the option's casts from at (rate); ok is false where a blow there throws the bot
// off for good.
func (e *huntExec) stay(a *BotActor, s charStats, at types.Point[int16], mobs arrival, o attackOption, left time.Duration) (exp, secs float64, ok bool) {
	p := a.prices(e.act)
	x := e.exposure(a, s, at, mobs, float64(o.casts)*o.hold, func(left bool) (time.Duration, time.Duration, bool) { return a.b.Fall(a.wz, at, left) },
		a.recovery(p, float64(a.mpWant(o.skill))/o.hold))
	if x.lost {
		return 0, 0, false
	}
	return o.cycle + o.once, o.span() + mobs.after.Seconds() + mobs.hp*p.hp + mobs.mp*p.mp + left.Seconds() + x.over(p), true
}

// prices are what the bot's losses cost it as it hunts by act: a death the way back, and the exp it takes at what the
// ground promises a second, as the ledger books it (BotActor.earned).
func (a *BotActor) prices(act *Action) prices {
	p := prices{hp: act.HPTime, mp: act.MPTime, death: act.DeathTime, hpDrink: act.HPGain, mpDrink: act.MPGain}
	if a.free() {
		p.mp = 0
	}
	p.dispel = a.rebuff(p.mp)
	if rate := a.ledger.promise[a.b.Map].exp; rate > 0 {
		p.death += a.deathExp() / rate
	}
	return p
}

// standFor is where to stand to hit the mob: on its floor, in front of it inside the first attack's reach, on the
// side the bot comes from, the one its walk gets to sooner. Taking the side of the mob the bot stood on sent a bot
// under a mob on the floor above walking for one side, past the mob, and back for the other, for minutes
// (docs/bot-history.ko.md 2026-12-17). A hit pushes the character away from the mob, so the bot takes the far side
// where only there the floor goes on far enough behind it to hold it.
func (e *huntExec) standFor(a *BotActor, me, mob types.Point[int16]) types.Point[int16] {
	gap := e.reach(a)
	near, far := types.Point[int16]{X: mob.X - gap, Y: mob.Y}, types.Point[int16]{X: mob.X + gap, Y: mob.Y}
	// A mob stands near the end of its floor, over a gap or by a rope; the bot stands on the floor short of it.
	if floor := lanes.find(a.wz.Maps[a.b.Map], mob); floor != nil {
		for _, p := range []*types.Point[int16]{&near, &far} {
			x := min(max(float64(p.X), floor.left), floor.right)
			_, y := floor.at(x)
			p.X, p.Y = int16(x), int16(y)
		}
	}
	if me.X > mob.X {
		near, far = far, near
	}
	if travel, ok := a.b.Travel(a.wz, a.mobs.fire()); ok {
		toNear, nearOK := travel(near)
		toFar, farOK := travel(far)
		if farOK && (!nearOK || toFar.Time < toNear.Time) {
			near, far = far, near
		}
	}
	if e.inZone(a, far) && !a.body.holds(near, near.X < mob.X) && a.body.holds(far, far.X < mob.X) {
		return far
	}
	return near
}

// reach is how far in front of the bot it stands from a mob to hit it with the first attack.
func (e *huntExec) reach(a *BotActor) int16 {
	skill := a.attacks()[0]
	area, _ := a.meanArea(skill, a.stats(), types.Point[int16]{}, false)
	return int16(float64(area.box.Right) * 0.6)
}

// drop is the bot's own drop in the zone that the hunt walks to now. Drops pile up where they fell while the bot hunts:
// it goes for a pile only when its first drop would vanish (constant.ItemExpireTime after the bot saw it fall) were the
// bot to wait a beat longer than the walk there takes, and walks to that drop, so the pile is as large as it gets and
// the walk takes all of it: what the looter picks up on the way and what the pet sweeps up where it ends (gathering).
// It goes only when the pile brings more meso a second of the way there and back than hunting picks up here (ledger),
// and leaves a smaller one to vanish. What the bot stands at or is about to pass needs no walk. One that mobs strike on
// the way to waits while the bot has a mob to strike where it is (striking). With nothing to hit (idle) the walk costs
// no hunting: it goes by the nearest drop to the last one that way.
func (e *huntExec) drop(a *BotActor, me types.Point[int16], striking, idle bool) (uint32, types.Point[int16], bool) {
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return 0, types.Point[int16]{}, false
	}
	now, _ := a.place()
	picked := a.gathering(now, me)
	type loot struct {
		oid  uint32
		d    bot.Drop
		way  bot.Way
		pile float64
	}
	var list []loot
	for oid, d := range a.b.Drops {
		if picked(d.Position) || !a.mayLoot(d) || !e.inZone(a, d.Position) || a.blocked(dropKey(oid)) || !a.keeps(d) {
			continue
		}
		way, ok := travel(d.Position)
		if !ok || way.Exposed || striking && way.Hits > 0 {
			continue
		}
		list = append(list, loot{oid: oid, d: d, way: way})
	}
	if len(list) == 0 {
		return 0, types.Point[int16]{}, false
	}

	if idle {
		near := slices.MinFunc(list, func(p, q loot) int { return cmp.Compare(p.way.Time, q.way.Time) })
		best := near
		for _, l := range list {
			if l.way.Time > best.way.Time && a.gathering(me, l.d.Position)(near.d.Position) {
				best = l
			}
		}
		return best.oid, best.d.Position, true
	}

	// The hunt decides once a tick, and the looter takes the drop a beat after the bot reaches it.
	late := constant.ItemExpireTime - tickInterval - lootInterval
	_, _, income, _ := a.ledger.yielded(a.b.Map)
	slices.SortFunc(list, func(p, q loot) int { return p.d.Seen.Compare(q.d.Seen) })
	for _, l := range list {
		if a.now.Before(l.d.Seen.Add(late - l.way.Time)) {
			break
		}
		takes := a.gathering(me, l.d.Position)
		for _, o := range list {
			if takes(o.d.Position) {
				l.pile += float64(a.lootWorth(o.d))
			}
		}
		if income <= 0 || l.pile/(2*l.way.Time.Seconds()) > income {
			return l.oid, l.d.Position, true
		}
	}
	return 0, types.Point[int16]{}, false
}

func (e *huntExec) receive(a *BotActor, pkt any) {
	if p, ok := pkt.(*response.DieMob); ok {
		if _, mine := a.progress.struck[p.OID]; mine {
			e.lastKill, e.laps = a.now, 0
		}
	}
}

func (e *huntExec) stop(a *BotActor) {
	if e.walk != nil {
		e.walk.stop(a)
	}
	if a.held != nil {
		e.release(a)
	}
}

func absDiff(p, q int16) int16 {
	if p > q {
		return p - q
	}
	return q - p
}

func mobKey(oid uint32) string { return "mob:" + strconv.FormatUint(uint64(oid), 10) }
func floorKey(mapID uint32, l *lane) string {
	return "floor:" + strconv.FormatUint(uint64(mapID), 10) + ":" + strconv.Itoa(int(l.footholds[0].ID))
}
func dropKey(oid uint32) string { return "drop:" + strconv.FormatUint(uint64(oid), 10) }
