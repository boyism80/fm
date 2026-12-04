package load

import (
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

// A drop still lying this long after the first pick-up is left alone.
const lootWait = 2 * time.Second

// A drop this close is picked up before the bot goes after the next mob.
const lootDetour = 150

// The client lets one pick-up through every 30 ms once the server answered the last (sub_4C76DD).
const lootGap = 30 * time.Millisecond

// Basic attack actions by weapon type, one picked at random per swing like the client.
var weaponActions = map[int][]string{
	30: {"swingO1", "swingO2", "swingO3", "stabO1"},
	31: {"swingO1", "swingO2", "swingO3"},
	32: {"swingO1", "swingO2", "swingO3"},
	33: {"stabO1", "stabO2", "swingO1", "swingO2"},
	37: {"swingO1", "swingO2", "swingO3"},
	38: {"swingO1", "swingO2", "swingO3"},
	40: {"swingT1", "swingT2", "swingT3", "stabT1"},
	41: {"swingT1", "swingT2", "swingT3"},
	42: {"swingT1", "swingT2", "swingT3"},
	43: {"stabT1", "stabT2", "swingP1", "swingP2"},
	44: {"stabT1", "stabT2", "swingP1", "swingP2"},
	45: {"shoot1"},
	46: {"shoot2"},
	47: {"swingO1", "swingO2"},
}

// huntExec is the repeat hunt of one map: hit what is in reach, walk to the next mob in the zone, pick up the
// bot's drops, and patrol the zone's spawn points when nothing is in sight. It ends when one of the brain's
// limits is crossed, so the brain decides again.
type huntExec struct {
	act       *Action
	mapID     uint32
	walk      *moveExec
	walkGoal  types.Point[int16]
	chasing   uint32
	chaseFrom time.Time
	nextSwing time.Time
	waypoints []types.Point[int16]
	way       int
	laps      int
	lastKill  time.Time
	looted    map[uint32]time.Time
}

func newHuntExec(a *BotActor, act *Action) *huntExec {
	e := &huntExec{act: act, mapID: a.b.Map, lastKill: a.now, looted: make(map[uint32]time.Time)}
	if m := a.wz.Maps[a.b.Map]; m != nil {
		for _, sp := range m.MobSpawns {
			if e.inZone(sp.Position.X) {
				e.waypoints = append(e.waypoints, sp.Position)
			}
		}
		slices.SortFunc(e.waypoints, func(p, q types.Point[int16]) int { return int(p.X) - int(q.X) })
	}
	return e
}

func (e *huntExec) inZone(x int16) bool {
	return len(e.act.Zone) < 2 || (x >= e.act.Zone[0] && x <= e.act.Zone[1])
}

// idle reports whether the character stands still between swings, when the client regenerates.
func (e *huntExec) idle(a *BotActor) bool {
	return (e.walk == nil || !e.walk.moving(a)) && !a.now.Before(e.nextSwing)
}

func (e *huntExec) tick(a *BotActor) status {
	if a.b.Map != e.mapID {
		return failWith("TRANSFERRED")
	}
	if a.now.Before(e.nextSwing) {
		return status{kind: running}
	}
	if st, crossed := e.limits(a); crossed {
		return st
	}
	if e.walk != nil {
		e.walk.tick(a)
	}
	me, _ := a.b.Position(a.wz)

	if skill, targets := e.pick(a, me); len(targets) > 0 {
		if e.walk != nil && e.walk.moving(a) {
			e.walk.stop(a)
			return status{kind: running}
		}
		return e.swing(a, me, skill, targets)
	}

	// A player picks up what lies close before going after the next mob, and the rest once nothing is left to hit.
	oid, drop, dropped := e.drop(a, me)
	if dropped && absDiff(drop.X, me.X) <= lootDetour && absDiff(drop.Y, me.Y) <= 30 {
		return e.pickUp(a, me, oid, drop)
	}

	if oid, mob, ok := e.nearest(a, me); ok {
		if e.chasing != oid {
			e.chasing, e.chaseFrom = oid, a.now
		} else if a.now.Sub(e.chaseFrom) > unreachable {
			a.fail(mobKey(oid), "UNREACHABLE")
			e.chasing = 0
		}
		e.goTo(a, e.standFor(a, me, mob))
		return status{kind: running}
	}
	e.chasing = 0

	if dropped {
		return e.pickUp(a, me, oid, drop)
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
	e.goTo(a, e.waypoints[e.way])
	return status{kind: running}
}

// limits ends the hunt when one of the brain's thresholds is crossed: HP or MP ratio, projectiles, free slots.
func (e *huntExec) limits(a *BotActor) (status, bool) {
	b := a.b
	if b.MaxHP > 0 && float64(b.HP)/float64(b.MaxHP) < e.act.Until["hp"] {
		return status{kind: done}, true
	}
	if b.MaxMP > 0 && float64(b.MP)/float64(b.MaxMP) < e.act.Until["mp"] {
		return status{kind: done}, true
	}
	if v, ok := e.act.Until["projectiles"]; ok && float64(a.projectiles()) < v {
		return status{kind: done}, true
	}
	if v, ok := e.act.Until["free_slots"]; ok && float64(min(a.freeSlots(constant.InventoryTypeEquipment), a.freeSlots(constant.InventoryTypeETC))) < v {
		return status{kind: done}, true
	}
	return status{}, false
}

// goTo walks toward p unless the walk under way already ends close to it.
func (e *huntExec) goTo(a *BotActor, p types.Point[int16]) {
	if e.walk != nil && e.walk.moving(a) {
		if absDiff(e.walkGoal.X, p.X) < 60 && absDiff(e.walkGoal.Y, p.Y) < 30 {
			return
		}
		e.walk.stop(a)
		return
	}
	e.walk, e.walkGoal = newMoveExec(a, p), p
	if st := e.walk.tick(a); st.kind == failed {
		e.walk = nil
	}
}

// area is the box an attack covers from where the bot stands facing the given way: the skill's lt/rb, the
// same box the server checks; a shot of a skill with no box, or a basic one, flies the weapon's shooting range in
// front, a basic one from past the swing it would make up close; a basic swing reaches the weapon's length.
func (e *huntExec) area(a *BotActor, skill uint32, me types.Point[int16], left bool) types.Rect[int32] {
	d := a.skill(skill)
	shot := a.needsProjectile(skill) && (d == nil || d.LT == (types.Vector2[int32]{}) && d.RB == (types.Vector2[int32]{}))
	if d != nil && !shot {
		return d.Area(int32(me.X), int32(me.Y), left)
	}
	near, far := int32(-10), int32(100)
	if shot {
		near, far = 0, int32(a.stats().shootRange)
	}
	if shot && skill == 0 {
		near = a.swingReach()
	}
	x, y := int32(me.X), int32(me.Y)
	if left {
		return types.Rect[int32]{Left: x - far, Top: y - 60, Right: x - near, Bottom: y + 20}
	}
	return types.Rect[int32]{Left: x + near, Top: y - 60, Right: x + far, Bottom: y + 20}
}

// swingActions are the swings the client rolls for a ranged weapon's basic attack before it shoots (0x63A97F,
// table 0x96FF38).
var swingActions = map[int][]string{
	45: {"swingT1", "swingT3"},
	46: {"swingT1", "stabT1"},
	47: {"stabO1", "stabO2"},
	49: {"swingT1", "swingT2", "swingT2"},
}

// swingReach is how far in front a basic shot starts. The client first rolls the swing the weapon would make up
// close and, as this client never swings a ranged weapon, shoots from the front of that swing's box on: its
// afterimage box at the first level, at most 65 px in (UserLocal_TryNormalAttack 0x7A8111, 0x7A836F).
func (a *BotActor) swingReach() int32 {
	s := a.stats()
	actions := swingActions[s.weaponType]
	weapon, ok := a.wz.Items[s.weaponID].(*wz.Weapon)
	if len(actions) == 0 || !ok {
		return 0
	}
	levels := a.wz.AfterImages[weapon.AfterImage]
	if len(levels) == 0 {
		return 0
	}
	box, ok := levels[0][actions[a.rng.IntN(len(actions))]]
	if !ok {
		return 0
	}
	return -min(max(box.Left, -65), box.Right-1)
}

// pick chooses the attack of the brain's list the bot can use now that is worth most on the mobs it would hit, and
// those mobs. A crowd attack on one mob is worth what one hit of it is, so a strike on one mob wins there. On a tie
// the way the bot faces and the brain's order go first.
func (e *huntExec) pick(a *BotActor, me types.Point[int16]) (uint32, []uint32) {
	skills := e.act.Skills
	if len(skills) == 0 {
		skills = []attackChoice{{Power: 100}}
	}
	var best uint32
	var targets []uint32
	worth := 0.0
	for _, choice := range skills {
		skill := choice.ID
		d := a.skill(skill)
		if skill != 0 && (d == nil || int(a.b.MP) < d.MPCon) {
			continue
		}
		if a.needsProjectile(skill) && a.projectileSlot() == 0 && !a.soulArrow() {
			continue
		}
		limit := 1
		if d != nil && d.MobCount > 0 {
			limit = d.MobCount
		}
		for _, left := range []bool{a.b.Stance%2 != 0, a.b.Stance%2 == 0} {
			area := e.area(a, skill, me, left)
			var hits []uint32
			for oid, mob := range a.b.Mobs {
				model := a.wz.Monsters[mob.MobId]
				if model == nil || model.Invincible || !e.inZone(mob.Position.X) {
					continue
				}
				if skill == healSkill && !model.Undead {
					continue
				}
				if area.ContainsPoint(types.Point[int32]{X: int32(mob.Position.X), Y: int32(mob.Position.Y)}) {
					hits = append(hits, oid)
				}
			}
			slices.SortFunc(hits, func(p, q uint32) int {
				return int(absDiff(a.b.Mobs[p].Position.X, me.X)) - int(absDiff(a.b.Mobs[q].Position.X, me.X))
			})
			hits = hits[:min(len(hits), limit)]
			w := 0.0
			for i := range hits {
				w += choice.Power * a.targetFactor(skill, i)
			}
			if w > worth {
				best, worth = skill, w
				targets = hits
			}
		}
	}
	return best, targets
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

// uncountedShots are the shots UserLocal_TryShootAttack does not count in place. It counts every other shot and
// UserLocal_TryMagicAttack every spell; UserLocal_TryNormalAttack counts only a swing that hits nothing.
var uncountedShots = []constant.SkillID{constant.SkillStormArrow, constant.SkillRapidFire, constant.SkillStormArrowCygnus}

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

// swing sends one attack the way the client builds it and holds the character for the action's delay. When the
// first target is behind, the client turns first; the server checks the area from the way the bot faces.
func (e *huntExec) swing(a *BotActor, me types.Point[int16], skill uint32, targets []uint32) status {
	left := a.b.Mobs[targets[0]].Position.X < me.X
	if left != (a.b.Stance%2 != 0) {
		if err := a.b.Send(a.b.Face(a.wz, left)); err != nil {
			return failWith("SEND")
		}
		a.metrics.add(&a.metrics.Moves, 1)
		e.nextSwing = a.now.Add(tickInterval)
		return status{kind: running}
	}

	magic := a.magicSkill(skill)
	if (magic || a.needsProjectile(skill)) && !slices.Contains(uncountedShots, constant.SkillID(skill)) && !a.inPlace.attack(me) {
		step := types.Point[int16]{X: me.X + inPlaceStep, Y: me.Y}
		if left {
			step.X = me.X - inPlaceStep
		}
		e.goTo(a, step)
		return status{kind: running}
	}

	s := a.stats()
	data := a.skill(skill)
	hits := 1
	if data != nil && data.AttackCount > 0 {
		hits = data.AttackCount
	}
	pairs := make([]dto.AttackPair, 0, len(targets))
	for i, oid := range targets {
		model := a.wz.Monsters[a.b.Mobs[oid].MobId]
		lo, hi := s.physicalAim(model)
		if magic {
			lo, hi = s.magicAim(model)
		}
		damages := make([]dto.DamagePair, hits)
		for j := range damages {
			switch {
			case skill == healSkill:
				damages[j].Damage = s.heal(a, model, data, a.wz.Skills[skill].ElemAttr, len(targets))
			case a.roll(lo, hi) < avoid(model):
			case magic:
				damages[j].Damage = uint32(s.magic(model, data, a.wz.Skills[skill].ElemAttr, a.roll))
			default:
				damages[j].Damage = uint32(s.physical(a, model, skill, a.roll))
			}
		}
		stop := a.scale(skill, i, damages)
		pairs = append(pairs, dto.AttackPair{OID: oid, DamagePairs: damages})
		if stop {
			break
		}
	}
	var display uint8
	if left {
		display = 0x80
	}
	header := dto.AttackHeader{Targets: uint8(len(pairs)), Hits: uint8(hits), Skill: skill, Speed: uint8(s.attackSpeed), Display: display, LastTick: a.tick32()}
	var pkt bot.Outbound
	switch {
	case magic:
		pkt = &request.MagicAttack{MagicAttackInfo: dto.MagicAttackInfo{AttackHeader: header, Damages: pairs, Position: me}}
	case a.needsProjectile(skill):
		var slot int16
		if !a.soulArrow() {
			slot = a.projectileSlot()
		}
		pkt = &request.RangedAttack{RangedAttackInfo: dto.RangedAttackInfo{AttackHeader: header, Slot: uint16(slot), Damages: pairs, Position: me}}
	default:
		pkt = &request.Attack{CloseAttackInfo: dto.CloseAttackInfo{AttackHeader: header, Damages: pairs, Position: me}}
	}
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	a.metrics.add(&a.metrics.Attacks, 1)
	a.struck(targets)
	a.mobs.hit(pairs)
	e.nextSwing = a.now.Add(a.actionDelay(skill, s))
	return status{kind: running}
}

// pickUp walks onto the drop and picks it up from where it lies, as the server checks the distance to it.
func (e *huntExec) pickUp(a *BotActor, me types.Point[int16], oid uint32, drop types.Point[int16]) status {
	if absDiff(drop.X, me.X) > 40 || absDiff(drop.Y, me.Y) > 30 {
		e.goTo(a, drop)
		return status{kind: running}
	}
	if e.walk != nil && e.walk.moving(a) {
		return status{kind: running}
	}
	if at, ok := e.looted[oid]; ok && a.now.Sub(at) > lootWait {
		a.fail(dropKey(oid), "NOT_LOOTED")
		return status{kind: running}
	}
	e.loot(a, me, oid)
	return status{kind: running}
}

func (e *huntExec) loot(a *BotActor, me types.Point[int16], oid uint32) {
	if !a.lockExclusive(lootGap) {
		return
	}
	if err := a.b.Send(&request.ItemLoot{Tick: a.tick32(), Position: me, OID: oid}); err != nil {
		return
	}
	if _, ok := e.looted[oid]; !ok {
		e.looted[oid] = a.now
	}
	a.metrics.add(&a.metrics.Loots, 1)
}

// actionDelay is how long the client holds the character in the attack's action: the WZ frame delays scaled
// by attack speed, delay × (speed + 10) / 16 (0x7a91ce).
func (a *BotActor) actionDelay(skill uint32, s charStats) time.Duration {
	action := ""
	if d := a.skill(skill); d != nil {
		action = d.Action
	}
	if action == "" {
		list := weaponActions[s.weaponType]
		if len(list) == 0 {
			list = []string{"swingO1"}
		}
		action = list[a.rng.IntN(len(list))]
	}
	delay := a.wz.ActionDelays[action]
	if delay == 0 {
		delay = 600
	}
	return time.Duration(delay*(s.attackSpeed+10)/16) * time.Millisecond
}

// magicSkill reports whether the attack goes out as a spell: a magician's attack skill, Heal on the undead included.
func (a *BotActor) magicSkill(skill uint32) bool {
	if skill == 0 {
		return false
	}
	sk := a.wz.Skills[skill]
	return sk != nil && a.isClass(2) && (sk.Attack || skill == healSkill)
}

// ranged reports whether the weapon throws or shoots: bows, crossbows, claws, guns.
func (a *BotActor) ranged() bool {
	switch a.stats().weaponType {
	case 45, 46, 47, 49:
		return true
	}
	return false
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
	wt := a.stats().weaponType
	return ok && (wt == 45 || wt == 46)
}

// projectileSlot is the first use-tab slot holding what the weapon fires, 0 when there is none.
func (a *BotActor) projectileSlot() int16 {
	wt := a.stats().weaponType
	var slots []int16
	for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
		if slot > 0 && item.Count > 0 && projectileFor(wt, item.ItemID) {
			slots = append(slots, slot)
		}
	}
	if len(slots) == 0 {
		return 0
	}
	return slices.Min(slots)
}

// projectiles counts what the weapon fires; a weapon that fires nothing, or a bow under Soul Arrow, never runs out.
func (a *BotActor) projectiles() int {
	if !a.ranged() || a.soulArrow() {
		return math.MaxInt32
	}
	wt := a.stats().weaponType
	total := 0
	for _, item := range a.b.Items[constant.InventoryTypeConsume] {
		if projectileFor(wt, item.ItemID) {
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

// rechargeTo is the count a shop's recharge fills a slot of the kind to: the WZ capacity, or more once the bot has
// seen it hold more.
func (a *BotActor) rechargeTo(itemID uint32) int {
	model := a.wz.Items[itemID]
	if model == nil {
		return 0
	}
	return max(int(model.GetCapacity()), a.fullest[itemID])
}

func projectileFor(weaponType int, itemID uint32) bool {
	switch weaponType {
	case 45:
		return itemID/1000 == 2060
	case 46:
		return itemID/1000 == 2061
	case 47:
		return itemID/10000 == 207
	case 49:
		return itemID/10000 == 233
	}
	return false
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
		if model == nil || model.Invincible || !e.inZone(mob.Position.X) || a.blocked(mobKey(oid)) {
			continue
		}
		cost := math.Abs(float64(mob.Position.X-me.X)) + 3*math.Abs(float64(mob.Position.Y-me.Y))
		if cost < bestCost {
			best, pos, bestCost, found = oid, mob.Position, cost, true
		}
	}
	return best, pos, found
}

// standFor is where to stand to hit the mob: on its floor, in front of it inside the first attack's reach.
func (e *huntExec) standFor(a *BotActor, me, mob types.Point[int16]) types.Point[int16] {
	skill := uint32(0)
	if len(e.act.Skills) > 0 {
		skill = e.act.Skills[0].ID
	}
	area := e.area(a, skill, types.Point[int16]{}, false)
	gap := int16(float64(area.Right) * 0.6)
	if me.X < mob.X {
		return types.Point[int16]{X: mob.X - gap, Y: mob.Y}
	}
	return types.Point[int16]{X: mob.X + gap, Y: mob.Y}
}

// drop is the closest drop the bot may pick up: its own, in the zone.
func (e *huntExec) drop(a *BotActor, me types.Point[int16]) (uint32, types.Point[int16], bool) {
	var best uint32
	var pos types.Point[int16]
	bestCost, found := math.MaxFloat64, false
	for oid, d := range a.b.Drops {
		if d.Owner != a.b.CharID || !e.inZone(d.Position.X) || a.blocked(dropKey(oid)) {
			continue
		}
		cost := math.Abs(float64(d.Position.X-me.X)) + 3*math.Abs(float64(d.Position.Y-me.Y))
		if cost < bestCost {
			best, pos, bestCost, found = oid, d.Position, cost, true
		}
	}
	return best, pos, found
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
}

func absDiff(p, q int16) int16 {
	if p > q {
		return p - q
	}
	return q - p
}

func mobKey(oid uint32) string  { return "mob:" + strconv.FormatUint(uint64(oid), 10) }
func dropKey(oid uint32) string { return "drop:" + strconv.FormatUint(uint64(oid), 10) }
