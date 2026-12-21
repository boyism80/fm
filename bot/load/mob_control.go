package load

import (
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/boyism80/fm/bot"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// The client sends a controlled mob's path once it holds this much movement (sub_5C7864).
const mobFlush = 500 * time.Millisecond

const mobWalkSpeed = 125.0

// walkPace is how fast a mob walks in px/s.
func walkPace(m *wz.Mob) float64 {
	return mobWalkSpeed * float64(min(max(100+int(m.Speed), 10), 140)) / 100
}

// flyPace is how fast a flying mob flies along each axis in px/s.
func flyPace(m *wz.Mob) float64 {
	return mobWalkSpeed * float64(min(max(100+int(m.FlySpeed), 10), 140)) / 100
}

// A flying mob steers on an axis while its point is this far, has arrived within flyArrive, hovers up to flyHover
// over a foothold, and aims anew when the character it chases is flyFollow from its point (MobVecFly_PickTarget).
const (
	flyNear   = 10
	flyArrive = 11
	flyHover  = 50
	flyFollow = 150
)

// A mob's attack action is its attack number (from 0) plus this, and a granted skill's is its motion plus 21
// (Mob_CanUseSkill 0x5AEA31, Mob_UseGrantedSkill 0x5B1992).
const mobAttackAction = 12

// mobMotion is the ms a mob's action holds it at least.
const mobMotion = 100

// A hit of the bot pushes a mob it controls: plainly when the damage reaches the mob's pushed, or hard on the
// weapon's knockback roll (UserLocal_TryNormalAttack 0x7A8B43, Mob_QueueHit 0x5AEC9A). The mob slides away the way
// the attacker faces from a speed that its mass of 100 brakes by a force, in 30 ms steps for the time of its hit
// action, unless that time is under 90 ms (Mob_SendMovement 0x5AF44C, MobVec_SimulatePush 0x7FCACF). Each hit of an
// attack lands 120 ms after the one before (Mob_QueueHit 0x5AEB26).
const (
	pushPlain = 1
	pushHard  = 2
)

var mobPushes = map[int]struct{ speed, force float64 }{pushPlain: {130, 40000}, pushHard: {300, 20000}}

const (
	mobMass       = 100.0
	mobHitAction  = 6
	pushStep      = 30
	pushLeast     = 90
	mobHitGap     = 120 * time.Millisecond
	knockPercents = 100
)

// pushOdds is the chance in percent of an attack to push hard, and the part of it that Power Knock-Back adds.
type pushOdds struct {
	chance int
	skill  int
}

// Some swings push a mob by kinds of their own, whatever the damage, toward a point past their box
// (UserLocal_TryNormalAttack 0x7A8B3E): the rushes (5) and Corkscrew Blow (8) past its front, Backspin Blow (7) past
// its back. The mob runs there at a speed that does not brake, slower when it starts within shoveSlow of the point;
// within shoveSlow it is put on the point, and it stops within shoveStop or once past it (Mob_SendMovement 0x5AF4CC,
// MobVec_SimulatePush 0x7FCE6E).
const (
	shoveRush = 5
	shoveBack = 7
	shoveCork = 8
	shoveSlow = 100
	shoveStop = 10
)

var mobShoves = map[int]struct{ far, near float64 }{shoveRush: {700, 300}, shoveBack: {-700, -300}, shoveCork: {700, 700}}

// shove is the push of a swing from x whose box reaches front ahead of the attacker and back behind it (both as WZ
// lt.x and rb.x give them, facing left).
type shove struct {
	kind  int
	x     float64
	front int32
	back  int32
}

// to is where the shove sends a mob whose frame's origin is at origin, the attacker facing right or not: past the box
// by that origin's x and a roll under 20, 35 px further ahead or 15 px further behind (UserLocal_TryNormalAttack
// 0x7A8DEB).
func (s shove) to(origin float64, roll int, right bool) float64 {
	off := float64(-s.front+35+int32(roll)) + origin
	if mobShoves[s.kind].far < 0 {
		off = float64(-s.back-15-int32(roll)) - origin
	}
	if !right {
		off = -off
	}
	return s.x + off
}

// mobHit is a hit of the bot that pushes a mob it controls when it lands; a shove sends it to x.
type mobHit struct {
	at    time.Time
	kind  int
	right bool
	to    float64
}

// A mob chases the character it targets for 180 s plus up to 60 s at random, then forgets it (sub_7FCA5A).
const (
	chaseBase   = 180 * time.Second
	chaseRandom = 60 * time.Second
)

// controlled is a mob the server gave this bot to move: the bot walks it on its foothold chain like the client's
// mob AI and reports the path.
type controlled struct {
	oid     uint32
	wz      *wz.Mob
	lane    *lane
	x       float64
	y       float64
	sky     *sky
	group   *skyGroup
	tx      float64
	ty      float64
	flying  bool
	flights int
	fh      int16
	left    bool
	walking bool
	until   time.Time
	aggro   bool
	chase   time.Time
	busy    time.Time
	mp      uint16
	skill   uint8
	skillLv uint8
	moveID  uint16
	start   types.Point[int16]
	frags   []dto.MoveFragment
	held    time.Duration
	hits    []mobHit
	still   time.Time
}

type mobControl struct {
	a    *BotActor
	mobs map[uint32]*controlled
	// provoked are the mobs of the map some attack struck or seen attacking: each chases someone, and its attacks
	// find whatever character stands in their range, the bot as well (body.receive).
	provoked map[uint32]bool
	// floors are the lanes under the mobs of the map where each last stood (floor).
	floors map[uint32]mobFloor
	// ticked is when the mobs last moved: a tick comes sooner where the bot's action ends (nextTick).
	ticked time.Time
}

// mobFloor is the lane under a mob standing at pos.
type mobFloor struct {
	pos  types.Point[int16]
	lane *lane
}

func newMobControl(a *BotActor) *mobControl {
	return &mobControl{a: a, mobs: make(map[uint32]*controlled), provoked: make(map[uint32]bool), floors: make(map[uint32]mobFloor)}
}

func (mc *mobControl) clear() {
	clear(mc.mobs)
	clear(mc.provoked)
	clear(mc.floors)
}

// floor is the lane under mob oid of the bot's map standing at pos (laneCache.find), found again only once it moved:
// a spot weighs every mob of the map from each place it might strike from.
func (mc *mobControl) floor(oid uint32, pos types.Point[int16]) *lane {
	if f, ok := mc.floors[oid]; ok && f.pos == pos {
		return f.lane
	}
	l := lanes.find(mc.a.wz.Maps[mc.a.b.Map], pos)
	mc.floors[oid] = mobFloor{pos: pos, lane: l}
	return l
}

func (mc *mobControl) receive(pkt any) {
	switch p := pkt.(type) {
	case *response.StartControlMob:
		if p.Mob == nil {
			return
		}
		model := mc.a.wz.Monsters[p.Mob.MobId]
		if model == nil {
			return
		}
		m := mc.a.wz.Maps[mc.a.b.Map]
		pos := p.Mob.Position
		c := &controlled{oid: p.Mob.OID, wz: model, x: float64(pos.X), y: float64(pos.Y), fh: p.Mob.Foothold, start: pos, mp: uint16(model.MaxMP)}
		if p.Aggro {
			mc.provoke(c)
		}
		if model.Fly {
			c.sky = skies.find(m)
		} else {
			c.lane = lanes.find(m, pos)
		}
		mc.mobs[p.Mob.OID] = c
	case *response.ControlMoveMob:
		if c, ok := mc.mobs[p.OID]; ok {
			c.mp = p.MP
			if c.skill == 0 || p.SkillId != 0 {
				c.skill, c.skillLv = p.SkillId, p.SkillLevel
			}
		}
	case *response.StopControlMob:
		delete(mc.mobs, p.OID)
	case *response.DieMob:
		delete(mc.mobs, p.OID)
		delete(mc.provoked, p.OID)
	case *response.MoveMob:
		// A mob seen attacking chases someone: its controller provoked it, whoever struck it or came at it.
		if mob, ok := mc.a.b.Mobs[p.OID]; ok && p.CenterSplit >= 0 {
			if model := mc.a.wz.Monsters[mob.MobId]; model != nil && model.Attack(int(p.CenterSplit>>1)-mobAttackAction) != nil {
				mc.provoked[p.OID] = true
			}
		}
	case *response.DamageMob:
		mc.provoked[p.OID] = true
		if c, ok := mc.mobs[p.OID]; ok {
			mc.provoke(c)
		}
	case *response.Attack:
		mc.hit(p.Damages)
	case *response.EnergyAttack:
		mc.hit(p.Damages)
	case *response.RangedAttack:
		mc.hit(p.Damages)
	case *response.MagicAttack:
		mc.hit(p.Damages)
	}
}

// hit makes every controlled mob an attack struck chase the bot, whoever attacked: the server sends no aggro when
// the controller stays the same, and the client starts the chase itself on each hit it shows (Mob_OnHit 0x5AC922).
func (mc *mobControl) hit(pairs []dto.AttackPair) {
	for _, p := range pairs {
		mc.provoked[p.OID] = true
		if c, ok := mc.mobs[p.OID]; ok {
			mc.provoke(c)
		}
	}
}

// strike pushes the controlled mobs the bot's own attack hit, facing right or not. Only the attacker's client pushes
// a mob, and only one it controls (Mob_OnHit 0x5AC922).
func (mc *mobControl) strike(pairs []dto.AttackPair, right bool, odds pushOdds, sh shove) {
	a := mc.a
	for _, p := range pairs {
		mc.provoked[p.OID] = true
		c, ok := mc.mobs[p.OID]
		if !ok {
			continue
		}
		mc.provoke(c)
		for i, d := range p.DamagePairs {
			at := a.now.Add(time.Duration(i) * mobHitGap)
			if sh.kind != 0 {
				to := sh.to(float64(c.wz.OriginX), a.rng.IntN(20), right)
				c.hits = append(c.hits, mobHit{at: at, kind: sh.kind, right: right, to: to})
				continue
			}
			roll := a.rng.IntN(knockPercents)
			hard := roll < min(max(odds.chance, 0), knockPercents)
			kind := 0
			switch {
			case int(d.Damage) >= c.wz.Pushed && hard:
				kind = pushHard
			case int(d.Damage) >= c.wz.Pushed:
				kind = pushPlain
			case hard && !c.wz.Boss && roll < odds.skill:
				kind = pushHard
			}
			if kind != 0 {
				c.hits = append(c.hits, mobHit{at: at, kind: kind, right: right})
			}
		}
	}
}

// push plays a hit that landed: the mob turns to the attacker in one of its hit actions and slides along its floor,
// and the path goes out with the action at once, as the client sends it.
func (mc *mobControl) push(c *controlled, h mobHit) {
	a := mc.a
	if len(c.wz.Hits) == 0 || !c.wz.Mobile || c.wz.Speed <= -100 {
		return
	}
	i := a.rng.IntN(len(c.wz.Hits))
	action, duration := mobHitAction+i, c.wz.Hits[i]
	c.left = h.right
	if duration >= pushLeast {
		push := mobPushes[h.kind]
		v := push.speed
		shove, shoves := mobShoves[h.kind]
		if shoves {
			v = shove.far
			if math.Abs(h.to-c.x) < shoveSlow {
				v = shove.near
			}
		}
		if !h.right {
			v = -v
		}
		from := c.x - h.to
		for t := 0; t < duration; t += pushStep {
			dt := float64(min(pushStep, duration-t)) / 1000
			var x, next float64
			switch d := c.x - h.to; {
			case !shoves:
				next = v - math.Copysign(min(math.Abs(v), push.force/mobMass*dt), v)
				x = c.x + (v+next)*dt/2
			case math.Abs(d) < shoveStop || d*from <= 0:
				x = c.x
			case math.Abs(d) < shoveSlow:
				x, next = h.to, v/3
			default:
				x, next = c.x+v*dt, v
			}
			if c.lane != nil && (x < c.lane.left || x > c.lane.right) {
				x, next = math.Min(math.Max(x, c.lane.left), c.lane.right), 0
			}
			c.x, v = x, next
			if c.lane != nil {
				c.fh, c.y = c.lane.at(c.x)
			}
			stance := uint8(constant.StanceStandingRight)
			if int16(v) != 0 {
				stance = constant.StanceWalkRight
			}
			if c.left {
				stance++
			}
			c.frags = append(c.frags, &dto.AbsoluteLifeMovement{
				BasicMovement: &dto.BasicMovement{Stance: stance},
				Position:      types.Vector2[int16]{X: int16(c.x), Y: int16(c.y)},
				Velocity:      types.Vector2[int16]{X: int16(v)},
				Foothold:      c.fh,
				Duration:      int16(min(pushStep, duration-t)),
			})
		}
	}
	mc.perform(c, action, 0, 0, duration)
	c.still = c.busy
}

func (mc *mobControl) tick() {
	a := mc.a
	me, _ := a.b.Position(a.wz)
	dt := tickInterval
	if !mc.ticked.IsZero() {
		dt = a.now.Sub(mc.ticked)
	}
	mc.ticked = a.now
	for _, c := range mc.mobs {
		if c.aggro && !a.now.Before(c.chase) {
			c.aggro = false
		}
		for len(c.hits) > 0 && !a.now.Before(c.hits[0].at) {
			h := c.hits[0]
			c.hits = c.hits[1:]
			mc.push(c, h)
		}
		if a.now.Before(c.still) {
			continue
		}
		held, silenced := mc.bound(c.oid)
		if held {
			continue
		}
		if !silenced && mc.act(c, me) {
			continue
		}
		switch {
		case !c.wz.Mobile:
		case c.wz.Fly:
			mc.fly(c, me, dt)
		case c.lane != nil && c.wz.Speed > -100:
			mc.step(c, me, dt)
		}
	}
}

// Stun, freeze and shadow web stop a mob's AI: it neither walks (MobVec_UpdateAIInput 0x7FD609) nor attacks nor casts.
// Seal leaves it walking but keeps it from attacking and casting as well (Mob_CanUseSkill 0x5AE125, Mob_StartAttack
// 0x5B0B7A).
var (
	mobHolds   = []constant.MobBuffFlag{constant.MobBuffStun, constant.MobBuffFreeze, constant.MobBuffShadowWeb}
	mobSilence = constant.MobBuffSeal
)

// bound reports what the buffs on a mob keep it from: held, it neither moves nor acts; silenced, it does not act.
func (mc *mobControl) bound(oid uint32) (held, silenced bool) {
	buffs := mc.a.b.MobBuffs[oid]
	for _, flag := range mobHolds {
		if _, ok := buffs[flag]; ok {
			return true, true
		}
	}
	_, silenced = buffs[mobSilence]
	return false, silenced
}

// act starts what a chasing mob does instead of moving while it is free: the skill the server granted, or else an
// attack whose range covers the bot, picked at random among those it has the MP for (Mob_Update 0x5AB641). No attack
// starts on a bot that climbs a rope or ladder (Mob_CanUseSkill 0x5AE3FD): the user's recording started 264 attacks,
// none of them while the user held a rope.
func (mc *mobControl) act(c *controlled, me types.Point[int16]) bool {
	a := mc.a
	if !c.aggro || a.now.Before(c.busy) {
		return false
	}
	if c.skill != 0 {
		skill, level := c.skill, c.skillLv
		c.skill, c.skillLv = 0, 0
		for _, slot := range c.wz.Skills {
			if slot.SkillID != uint32(skill) || slot.Level != level || slot.Action < 0 {
				continue
			}
			mc.perform(c, constant.MobSkillCastActionMin+slot.Action, skill, level, slot.Duration)
			return true
		}
		return false
	}
	if a.b.OnRope() {
		return false
	}
	var picks []*wz.MobAttack
	for i := range c.wz.Attacks {
		at := &c.wz.Attacks[i]
		if at.MpCon <= int(c.mp) && covers(at, c.position(), me, c.left) {
			picks = append(picks, at)
		}
	}
	if len(picks) == 0 {
		return false
	}
	at := picks[a.rng.IntN(len(picks))]
	mc.perform(c, mobAttackAction+at.Index-1, 0, 0, at.Duration)
	a.body.struckBy(c.oid, at, a.now.Add(time.Duration(at.AttackAfter)*time.Millisecond))
	return true
}

// perform sends the mob's action with the path it walked so far, and keeps it from acting again until the motion
// ends.
func (mc *mobControl) perform(c *controlled, action int, skill, level uint8, duration int) {
	a := mc.a
	split := int8(action * 2)
	if c.left {
		split |= 1
	}
	mc.post(c, split, skill, level)
	a.metrics.add(&a.metrics.MobActions, 1)
	c.busy = a.now.Add(time.Duration(max(duration, mobMotion)) * time.Millisecond)
}

// chases reports whether the bot controls mob oid and the mob chases it.
func (mc *mobControl) chases(oid uint32) bool {
	c, ok := mc.mobs[oid]
	return ok && c.aggro
}

// asks is the flag that asks the server for a skill to use next: a chasing mob sets it when it faces left or on
// 70 of 100 rolls (Mob_SendMovement 0x5AF17E).
func (mc *mobControl) asks(c *controlled) bool {
	return c.aggro && (c.left || mc.a.rng.IntN(100) < 70)
}

func (c *controlled) position() types.Point[int16] {
	return types.Point[int16]{X: int16(c.x), Y: int16(c.y)}
}

// fireAhead is how long after a move is sent the character can stand where it goes: the bot sends it up to moveLead
// before it plays, and it plays up to a flush (MovePath_ShouldFlush 0x5C7864).
const fireAhead = offFloorLead + 500*time.Millisecond

// pursuer is a mob chasing a character: where it stands, the floor it walks along after it (nil for one that keeps its
// place or flies), and how fast.
type pursuer struct {
	pos  types.Point[int16]
	lane *lane
	pace float64
}

// pursuer is how the provoked mob the bot sees as mob comes on.
func (mc *mobControl) pursuer(oid uint32, mob dto.Mob) pursuer {
	p := pursuer{pos: mob.Position}
	if c, ok := mc.mobs[oid]; ok {
		p.pos = c.position()
	}
	model := mc.a.wz.Monsters[mob.MobId]
	if held, _ := mc.bound(oid); !held && model != nil && model.Mobile && !model.Fly && model.Speed > -100 {
		p.lane, p.pace = mc.floor(oid, p.pos), walkPace(model)
	}
	return p
}

// herd is the mobs of the map that chase the bot. One another client controls chases that client's character.
type herd map[uint32]pursuer

// herd is the mobs that chase the bot now.
func (mc *mobControl) herd() herd {
	h := make(herd)
	for oid, c := range mc.mobs {
		if mob, ok := mc.a.b.Mobs[oid]; ok && c.aggro {
			h[oid] = mc.pursuer(oid, mob)
		}
	}
	return h
}

// arrival is the mobs as the bot finds them once a walk of after gets it there: those that chase it came on along
// their floors meanwhile. With no herd it is the mobs as they stand now.
type arrival struct {
	herd  herd
	after time.Duration
	// hp and mp are what the blows on the way there take (bot.Way.Toll).
	hp, mp float64
}

// finds is where the bot at at finds the mob it sees as mob now.
func (r arrival) finds(oid uint32, mob dto.Mob, at types.Point[int16]) types.Point[int16] {
	if p, ok := r.herd[oid]; ok && p.lane != nil {
		return p.closing(at, r.after)
	}
	return mob.Position
}

// assailant is a provoked mob free to act as a search starts, the attacks it has the MP for, and what each takes.
type assailant struct {
	pursuer
	attacks []*wz.MobAttack
	hurts   []hurt
}

// fire is how often the provoked mobs free to act strike now, for a whole search: one the bot controls as it chases the
// bot and has the MP for (act), another as its controller's client attacks with it. A mob strikes the character at
// at, after ms, from where it walked meanwhile toward at along its floor (closing), till the character gets there and
// stands there, whichever way it faces as it turns to the one it chases. It strikes again each time the motion of an
// attack that reaches the character ends, of those it picks from at random (act), and takes what that attack does (hurt).
func (mc *mobControl) fire() bot.Fire {
	var assailants []assailant
	harms := mc.a.stats().harms(mc.a)
	for oid, mob := range mc.a.b.Mobs {
		model := mc.a.wz.Monsters[mob.MobId]
		if model == nil {
			continue
		}
		if _, silenced := mc.bound(oid); silenced {
			continue
		}
		mp := model.MaxMP
		if c, ok := mc.mobs[oid]; ok {
			if !c.aggro {
				continue
			}
			mp = int(c.mp)
		} else if !mc.provoked[oid] {
			continue
		}
		t := assailant{pursuer: mc.pursuer(oid, mob)}
		harm := harms(model)
		for i := range model.Attacks {
			if model.Attacks[i].MpCon <= mp {
				t.attacks, t.hurts = append(t.attacks, &model.Attacks[i]), append(t.hurts, harm.attacks[i])
			}
		}
		if len(t.attacks) == 0 {
			continue
		}
		assailants = append(assailants, t)
	}
	return func(at types.Point[int16], after float64) bot.Shots {
		walk := fireAhead + time.Duration(after*float64(time.Millisecond))
		var shots bot.Shots
		for _, t := range assailants {
			pos := t.closing(at, walk)
			picks, motion, lead := 0, 0, 0
			hp, mp := 0.0, 0.0
			for i, attack := range t.attacks {
				if covers(attack, pos, at, true) || covers(attack, pos, at, false) {
					picks, motion, lead = picks+1, motion+max(attack.Duration, mobMotion), lead+attack.AttackAfter
					hp, mp = hp+t.hurts[i].hp, mp+t.hurts[i].mp
				}
			}
			if picks > 0 {
				shots.Rate += float64(picks) / float64(motion)
				shots.Aloft += float64(lead) / float64(motion)
				shots.HP += hp / float64(motion)
				shots.MP += mp / float64(motion)
			}
		}
		return shots
	}
}

// closing is where the mob gets on walking its floor toward at for the time given.
func (t pursuer) closing(at types.Point[int16], walk time.Duration) types.Point[int16] {
	if t.lane == nil {
		return t.pos
	}
	x, step := float64(t.pos.X), t.pace*walk.Seconds()
	if dx := float64(at.X) - x; math.Abs(dx) > step {
		x += math.Copysign(step, dx)
	} else {
		x += dx
	}
	x = min(max(x, t.lane.left), t.lane.right)
	_, y := t.lane.at(x)
	return types.Point[int16]{X: int16(x), Y: int16(y)}
}

// covers reports whether an attack of a mob at pos facing one way reaches a character standing at me: its range
// box mirrored to the side the mob faces, or its radius.
func covers(at *wz.MobAttack, pos, me types.Point[int16], left bool) bool {
	if !at.HasRange {
		return false
	}
	dx, dy := int32(me.X)-int32(pos.X), int32(me.Y)-int32(pos.Y)
	if at.RangeR > 0 {
		return dx*dx+dy*dy <= int32(at.RangeR*at.RangeR)
	}
	r := at.RangeBounds
	if !left {
		r.Left, r.Right = -r.Right, -r.Left
	}
	return dx >= r.Left-20 && dx <= r.Right+20 && dy >= r.Top && dy <= r.Bottom+60
}

// reachAcross is how far across a mob facing the character its attack reaches it standing dy below the mob (covers),
// false where the attack reaches nothing that far up or down.
func reachAcross(at *wz.MobAttack, dy int32) (float64, bool) {
	if !at.HasRange {
		return 0, false
	}
	if at.RangeR > 0 {
		r := int32(at.RangeR)
		if dy*dy > r*r {
			return 0, false
		}
		return math.Sqrt(float64(r*r - dy*dy)), true
	}
	r := at.RangeBounds
	if dy < r.Top || dy > r.Bottom+60 {
		return 0, false
	}
	return float64(20 - r.Left), true
}

func (mc *mobControl) provoke(c *controlled) {
	c.aggro = true
	c.chase = mc.a.now.Add(chaseBase + time.Duration(mc.a.rng.Int64N(int64(chaseRandom))))
}

// fly moves a flying mob by one tick toward the point it flies to, and picks the next point on arrival like the
// client (MobVecFly_PickTarget 0x7FE15D). It stands on no foothold, and its path goes out every flush however it
// moved, as the client sends a flying mob's path without waiting for a landing (MovePath_ShouldFlush 0x5C7864).
func (mc *mobControl) fly(c *controlled, me types.Point[int16], dt time.Duration) {
	if c.flying && c.aggro && (math.Abs(float64(me.X)-c.tx) > flyFollow || math.Abs(float64(me.Y)-c.ty) > flyFollow) {
		c.flying = false
	}
	if !c.flying {
		mc.pickFlight(c, me)
	}
	speed := flyPace(c.wz)
	var vx, vy float64
	if dx := c.tx - c.x; math.Abs(dx) >= flyNear {
		vx = math.Copysign(speed, dx)
		c.left = dx < 0
	}
	if dy := c.ty - c.y; math.Abs(dy) >= flyNear {
		vy = math.Copysign(speed, dy)
	}
	c.x, c.y = c.x+vx*dt.Seconds(), c.y+vy*dt.Seconds()
	if math.Abs(c.tx-c.x) <= flyArrive && math.Abs(c.ty-c.y) <= flyArrive {
		c.flying = false
	}
	stance := uint8(constant.StanceStandingRight)
	if vx != 0 || vy != 0 {
		stance = constant.StanceWalkRight
	}
	if c.left {
		stance++
	}
	pos := types.Vector2[int16]{X: int16(c.x), Y: int16(c.y)}
	vel := types.Vector2[int16]{X: int16(vx), Y: int16(vy)}
	if last, ok := lastAbsolute(c.frags); ok && last.Stance == stance && last.Velocity == vel {
		last.Position = pos
		last.Duration += int16(dt.Milliseconds())
	} else {
		c.frags = append(c.frags, &dto.AbsoluteLifeMovement{
			BasicMovement: &dto.BasicMovement{Stance: stance},
			Position:      pos,
			Velocity:      vel,
			Duration:      int16(dt.Milliseconds()),
		})
	}
	c.held += dt
	if c.held < mobFlush {
		return
	}
	mc.send(c)
}

// pickFlight picks the next point a flying mob flies to. A chase aims around the character and ends after a number
// of points; a wander picks a zmass group, then a point just above one of its footholds, and keeps to the group for
// a number of points that grows with its width. Chase and wander count down the same number.
func (mc *mobControl) pickFlight(c *controlled, me types.Point[int16]) {
	a := mc.a
	c.flying = true
	if c.aggro {
		if c.flights <= 0 {
			c.flights = 60 + a.rng.IntN(60)
		}
		c.tx = float64(int(me.X) + a.rng.IntN(240) - 120)
		c.ty = float64(int(me.Y) + a.rng.IntN(80) - 40)
		if c.flights--; c.flights <= 0 {
			c.aggro = false
		}
		return
	}
	if c.sky == nil || len(c.sky.groups) == 0 {
		c.tx, c.ty = c.x, c.y
		return
	}
	if c.flights <= 0 || c.group == nil {
		c.group = c.sky.groups[a.rng.IntN(len(c.sky.groups))]
		c.flights = (c.group.width + a.rng.IntN(200) + 40) >> 3
	}
	fh := c.group.footholds[a.rng.IntN(len(c.group.footholds))]
	dx, dy := float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1)
	length := math.Hypot(dx, dy)
	r := 0.0
	if length >= 1 {
		r = float64(a.rng.IntN(int(length))) / length
	}
	c.tx = float64(fh.X1) + dx*r
	c.ty = float64(fh.Y1) + dy*r + float64(a.rng.IntN(60)) - flyHover
	c.flights--
}

// step moves one mob by one tick: walk or rest for a random while, toward the bot it chases when aggressive,
// turning at the ends of its chain.
func (mc *mobControl) step(c *controlled, me types.Point[int16], dt time.Duration) {
	a := mc.a
	if !a.now.Before(c.until) {
		c.walking = !c.walking || c.aggro
		c.until = a.now.Add(time.Duration(1000+a.rng.IntN(2000)) * time.Millisecond)
		if c.walking {
			c.left = a.rng.IntN(2) == 0
		}
	}
	if c.aggro {
		c.walking = true
		if dx := float64(me.X) - c.x; math.Abs(dx) > 20 {
			c.left = dx < 0
		} else {
			c.walking = false
		}
	}

	speed := walkPace(c.wz)
	stance := uint8(constant.StanceStandingRight)
	var vx float64
	if c.walking {
		vx = speed
		if c.left {
			vx = -speed
		}
		x := c.x + vx*dt.Seconds()
		if x < c.lane.left || x > c.lane.right {
			x = math.Min(math.Max(x, c.lane.left), c.lane.right)
			c.left = !c.left
		}
		c.x = x
		stance = constant.StanceWalkRight
	}
	if c.left {
		stance++
	}
	fh, y := c.lane.at(c.x)
	c.fh, c.y = fh, y
	pos := types.Vector2[int16]{X: int16(c.x), Y: int16(y)}

	if last, ok := lastAbsolute(c.frags); ok && last.Stance == stance && last.Foothold == fh && (last.Velocity.X == 0) == (vx == 0) {
		last.Position = pos
		last.Duration += int16(dt.Milliseconds())
	} else {
		c.frags = append(c.frags, &dto.AbsoluteLifeMovement{
			BasicMovement: &dto.BasicMovement{Stance: stance},
			Position:      pos,
			Velocity:      types.Vector2[int16]{X: int16(vx)},
			Foothold:      fh,
			Duration:      int16(dt.Milliseconds()),
		})
	}
	c.held += dt
	if c.held < mobFlush {
		return
	}
	if !anyWalk(c.frags) {
		c.frags, c.held = c.frags[:0], 0
		return
	}
	mc.send(c)
}

func (mc *mobControl) send(c *controlled) {
	mc.post(c, -1, 0, 0)
	mc.a.metrics.add(&mc.a.metrics.MobMoves, 1)
}

// post sends the path the mob took since its last move, with the action it starts. The path ends where the mob
// stands now: the client records its mob's state every update before it encodes the path, and the encoder and
// another client's decoder both copy the last fragment (MovePath_Encode 0x5C78C9, MovePath_Decode 0x5C8396), so an
// empty path crashes the clients that see it.
func (mc *mobControl) post(c *controlled, split int8, skill, level uint8) {
	if len(c.frags) == 0 {
		stance := uint8(constant.StanceStandingRight)
		if c.left {
			stance++
		}
		c.frags = append(c.frags, &dto.AbsoluteLifeMovement{
			BasicMovement: &dto.BasicMovement{Stance: stance},
			Position:      types.Vector2[int16]{X: int16(c.x), Y: int16(c.y)},
			Foothold:      c.fh,
		})
	}
	c.moveID++
	_ = mc.a.b.Send(&request.MoveMob{OID: c.oid, MovementId: c.moveID, ActiveSkill: mc.asks(c), CenterSplit: split, SkillId: skill, SkillLevel: level, Movements: c.frags})
	mc.land(c)
	c.frags, c.held = nil, 0
}

// land puts the mob where the path just sent left it in the bot's view of the map, as the server sends a controller
// no move of its own mobs.
func (mc *mobControl) land(c *controlled) {
	last, ok := lastAbsolute(c.frags)
	if !ok {
		return
	}
	if mob, ok := mc.a.b.Mobs[c.oid]; ok {
		mob.Position, mob.Foothold, mob.Stance = last.Position, last.Foothold, last.Stance
		mc.a.b.Mobs[c.oid] = mob
	}
	c.start = last.Position
}

func lastAbsolute(frags []dto.MoveFragment) (*dto.AbsoluteLifeMovement, bool) {
	if len(frags) == 0 {
		return nil, false
	}
	f, ok := frags[len(frags)-1].(*dto.AbsoluteLifeMovement)
	return f, ok
}

func anyWalk(frags []dto.MoveFragment) bool {
	for _, frag := range frags {
		if f, ok := frag.(*dto.AbsoluteLifeMovement); ok && f.Velocity.X != 0 {
			return true
		}
	}
	return false
}

// lane is the walkable run of footholds a mob stands on, joined end to end without walls.
type lane struct {
	footholds []wz.Foothold
	left      float64
	right     float64
}

func (l *lane) at(x float64) (int16, float64) {
	for _, fh := range l.footholds {
		if float64(fh.X1) <= x && x <= float64(fh.X2) {
			return fh.ID, float64(fh.SurfaceY(int16(x)))
		}
	}
	last := l.footholds[len(l.footholds)-1]
	return last.ID, float64(last.Y2)
}

type laneKey struct {
	mapID uint32
	fh    int16
}

type laneCache struct {
	mu    sync.Mutex
	built map[uint32]bool
	lanes map[laneKey]*lane
}

var lanes = &laneCache{built: make(map[uint32]bool), lanes: make(map[laneKey]*lane)}

// find returns the lane under pos, shared by every bot since maps do not change.
func (lc *laneCache) find(m *wz.Map, pos types.Point[int16]) *lane {
	if m == nil {
		return nil
	}
	fh, _, ok := m.FootholdBelow(types.Point[int16]{X: pos.X, Y: pos.Y - 10})
	if !ok {
		return nil
	}
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if !lc.built[m.ID] {
		lc.build(m)
	}
	return lc.lanes[laneKey{mapID: m.ID, fh: fh.ID}]
}

// build makes every lane of m at once. Two footholds join where either names the other as its neighbour and they meet
// end to end, as the data does not always name it from both sides: a lane is the same whichever of its footholds it is
// found from.
func (lc *laneCache) build(m *wz.Map) {
	var list []wz.Foothold
	m.Footholds.QueryRange(m.Footholds.Bounds, &list)
	all := make(map[int16]wz.Foothold, len(list))
	for _, f := range list {
		if !f.Wall {
			all[f.ID] = f
		}
	}
	joined := make(map[int16][]int16)
	for _, f := range all {
		if next, ok := all[f.Next]; ok && next.X1 == f.X2 {
			joined[f.ID] = append(joined[f.ID], next.ID)
			joined[next.ID] = append(joined[next.ID], f.ID)
		}
		if prev, ok := all[f.Prev]; ok && prev.X2 == f.X1 {
			joined[f.ID] = append(joined[f.ID], prev.ID)
			joined[prev.ID] = append(joined[prev.ID], f.ID)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(all)) {
		if _, ok := lc.lanes[laneKey{mapID: m.ID, fh: id}]; ok {
			continue
		}
		l := &lane{}
		seen := map[int16]bool{id: true}
		for queue := []int16{id}; len(queue) > 0; queue = queue[1:] {
			l.footholds = append(l.footholds, all[queue[0]])
			for _, n := range joined[queue[0]] {
				if !seen[n] {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
		slices.SortFunc(l.footholds, func(p, q wz.Foothold) int { return int(p.X1) - int(q.X1) })
		l.left, l.right = float64(l.footholds[0].X1)+10, float64(l.footholds[len(l.footholds)-1].X2)-10
		for _, f := range l.footholds {
			lc.lanes[laneKey{mapID: m.ID, fh: f.ID}] = l
		}
	}
	lc.built[m.ID] = true
}

// sky is the zmass groups of a map's footholds a flying mob wanders over.
type sky struct {
	groups []*skyGroup
}

type skyGroup struct {
	footholds []wz.Foothold
	width     int
}

type skyCache struct {
	mu   sync.Mutex
	maps map[uint32]*sky
}

var skies = &skyCache{maps: make(map[uint32]*sky)}

// find returns the sky of a map, shared by every bot since maps do not change.
func (sc *skyCache) find(m *wz.Map) *sky {
	if m == nil || m.Footholds == nil {
		return nil
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if s, ok := sc.maps[m.ID]; ok {
		return s
	}
	var all []wz.Foothold
	m.Footholds.QueryRange(m.Footholds.Bounds, &all)
	byMass := make(map[int16]*skyGroup)
	lo, hi := make(map[int16]int16), make(map[int16]int16)
	s := &sky{}
	for _, f := range all {
		if f.Wall {
			continue
		}
		g, ok := byMass[f.ZMass]
		if !ok {
			g = &skyGroup{}
			byMass[f.ZMass] = g
			s.groups = append(s.groups, g)
			lo[f.ZMass], hi[f.ZMass] = f.X1, f.X2
		}
		g.footholds = append(g.footholds, f)
		lo[f.ZMass], hi[f.ZMass] = min(lo[f.ZMass], f.X1, f.X2), max(hi[f.ZMass], f.X1, f.X2)
	}
	for mass, g := range byMass {
		g.width = int(hi[mass]) - int(lo[mass])
	}
	sc.maps[m.ID] = s
	return s
}
