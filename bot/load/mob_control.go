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

const mobFlush = 500 * time.Millisecond

const mobWalkSpeed = 125.0

func walkPace(m *wz.Mob) float64 {
	return mobWalkSpeed * float64(min(max(100+int(m.Speed), 10), 140)) / 100
}

func flyPace(m *wz.Mob) float64 {
	return mobWalkSpeed * float64(min(max(100+int(m.FlySpeed), 10), 140)) / 100
}

const (
	flyNear   = 10
	flyArrive = 11
	flyHover  = 50
	flyFollow = 150
)

// A mob's attack action is its attack number (from 0) plus this, and a granted skill's is its motion plus 21
// (Mob_CanUseSkill 0x5AEA31, Mob_UseGrantedSkill 0x5B1992).
const mobAttackAction = 12

// mobAreaRest is how long after an attack on spots of the ground a mob starts no other (Mob_CanUseSkill 0x5AE125).
const mobAreaRest = 2500 * time.Millisecond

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

type shove struct {
	kind  int
	x     float64
	front int32
	back  int32
}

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

type mobHit struct {
	at    time.Time
	kind  int
	right bool
	to    float64
}

const (
	chaseBase   = 180 * time.Second
	chaseRandom = 60 * time.Second
)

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
	spots   time.Time
}

type mobControl struct {
	a        *BotActor
	mobs     map[uint32]*controlled
	provoked map[uint32]bool
	floors   map[uint32]mobFloor
	appears  map[uint32]time.Time
	ticked   time.Time
}

type mobFloor struct {
	pos  types.Point[int16]
	lane *lane
}

func newMobControl(a *BotActor) *mobControl {
	return &mobControl{a: a, mobs: make(map[uint32]*controlled), provoked: make(map[uint32]bool), appears: make(map[uint32]time.Time), floors: make(map[uint32]mobFloor)}
}

func (mc *mobControl) clear() {
	clear(mc.mobs)
	clear(mc.provoked)
	clear(mc.appears)
	clear(mc.floors)
}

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
	case *response.SpawnMob:
		if p.SpawnType == constant.MobSpawnTypeAnimate {
			mc.appears[p.Mob.OID] = mc.a.now.Add(mobAppearing)
		}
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
		delete(mc.appears, p.OID)
	case *response.MoveMob:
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

func (mc *mobControl) hit(pairs []dto.AttackPair) {
	for _, p := range pairs {
		mc.provoked[p.OID] = true
		if c, ok := mc.mobs[p.OID]; ok {
			mc.provoke(c)
		}
	}
}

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
	mc.perform(c, action, 0, duration)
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

var (
	mobHolds   = []constant.MobBuffFlag{constant.MobBuffStun, constant.MobBuffFreeze, constant.MobBuffShadowWeb}
	mobSilence = constant.MobBuffSeal
)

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
			mc.perform(c, constant.MobSkillCastActionMin+slot.Action, uint32(skill)|uint32(level)<<8|uint32(uint16(slot.Duration))<<16, slot.Duration)
			return true
		}
		return false
	}
	type pick struct {
		at   *wz.MobAttack
		left bool
	}
	var picks []pick
	pos, body := c.position(), a.figure().at(me)
	facing := c.left || c.wz.NoFlip
	for i := range c.wz.Attacks {
		at := &c.wz.Attacks[i]
		switch {
		case at.MpCon > int(c.mp) || at.Area() && a.now.Sub(c.spots) < mobAreaRest:
		case at.Reaches(pos, facing, body):
			picks = append(picks, pick{at, facing})
		case !c.wz.NoFlip && !at.Area() && at.Reaches(pos, !facing, body):
			picks = append(picks, pick{at, !facing})
		}
	}
	if len(picks) == 0 {
		return false
	}
	p := picks[a.rng.IntN(len(picks))]
	c.left = p.left
	aim := uint32(0)
	switch {
	case p.at.Form == wz.MobAttackTargeted:
		aim = a.body.target()
	case p.at.Form == wz.MobAttackBall:
		to := p.at.Aim(pos, p.left, body)
		aim = uint32(uint16(to.X)) | uint32(uint16(to.Y))<<16
	case p.at.Area():
		c.spots = a.now
		for _, spot := range a.rng.Perm(p.at.AreaCount)[:min(p.at.AreaPicks, p.at.AreaCount)] {
			aim |= 1 << spot
		}
	}
	mc.perform(c, mobAttackAction+p.at.Index-1, aim, p.at.Duration)
	a.body.struckBy(c.oid, p.at, p.left, aim)
	return true
}

func (mc *mobControl) perform(c *controlled, action int, aim uint32, duration int) {
	a := mc.a
	split := int8(action * 2)
	if c.left {
		split |= 1
	}
	mc.post(c, split, aim)
	a.metrics.add(&a.metrics.MobActions, 1)
	c.busy = a.now.Add(time.Duration(max(duration, mobMotion)) * time.Millisecond)
}

func (mc *mobControl) chases(oid uint32) bool {
	c, ok := mc.mobs[oid]
	return ok && c.aggro
}

func (mc *mobControl) asks(c *controlled) bool {
	return c.aggro && (c.left || mc.a.rng.IntN(100) < 70)
}

func (c *controlled) position() types.Point[int16] {
	return types.Point[int16]{X: int16(c.x), Y: int16(c.y)}
}

// fireAhead is how long after a move is sent the character can stand where it goes: the bot sends it up to moveLead
// before it plays, and it plays up to a flush (MovePath_ShouldFlush 0x5C7864).
const fireAhead = offFloorLead + 500*time.Millisecond

const chaseStop = 20

type pursuer struct {
	pos  types.Point[int16]
	lane *lane
	pace float64
}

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

type sighting struct {
	pursuer
	chases, left bool
	vx, vy       float64
	appears      time.Time
	rests        int
	flinches     []flinch
}

type flinch struct {
	at, lasts int
	by        float64
}

// mobAppearing is how long a new mob takes to fade in (0x5A6CF9).
const mobAppearing = 800 * time.Millisecond

func (mc *mobControl) sees(oid uint32, mob dto.Mob) sighting {
	s := sighting{pursuer: mc.pursuer(oid, mob), left: mob.Stance%2 == 1, appears: mc.appears[oid]}
	if c, ok := mc.mobs[oid]; ok {
		s.chases, s.left = c.aggro, c.left
		s.rests = max(0, int(c.still.Sub(mc.a.now)/time.Millisecond))
		if last, ok := lastAbsolute(c.frags); ok {
			s.vx, s.vy = float64(last.Velocity.X), float64(last.Velocity.Y)
		}
		return s
	}
	if s.lane != nil && mob.Stance>>1 == constant.StanceWalkRight>>1 {
		s.vx = s.pace
		if s.left {
			s.vx = -s.pace
		}
	}
	return s
}

func (s sighting) flinched(model *wz.Mob, at, hits int, left bool) sighting {
	if len(model.Hits) == 0 || !model.Mobile || model.Speed <= -100 || s.lane == nil {
		return s
	}
	action := 0
	for _, ms := range model.Hits {
		action += ms
	}
	action /= len(model.Hits)
	f := flinch{at: at, lasts: action + (hits-1)*int(mobHitGap/time.Millisecond)}
	if action >= pushLeast {
		push := mobPushes[pushPlain]
		f.by = push.speed * push.speed / (2 * push.force / mobMass)
	}
	if left {
		f.by = -f.by
	}
	s.flinches = append(slices.Clone(s.flinches), f)
	return s
}

func (s sighting) after(at types.Point[int16], ms int) types.Point[int16] {
	gone := 0
	hits := s.flinches
	s.flinches = nil
	for _, f := range hits {
		if ms <= f.at {
			break
		}
		x := min(max(float64(s.after(at, f.at-gone).X)+f.by, s.lane.left), s.lane.right)
		_, y := s.lane.at(x)
		s.pos = types.Point[int16]{X: int16(x), Y: int16(y)}
		s.chases, s.rests, gone = true, f.lasts, f.at
	}
	ms -= gone
	ms = max(0, ms-s.rests)
	span := time.Duration(ms) * time.Millisecond
	switch {
	case s.lane == nil:
		return types.Point[int16]{X: int16(float64(s.pos.X) + s.vx*span.Seconds()), Y: int16(float64(s.pos.Y) + s.vy*span.Seconds())}
	case s.chases:
		return s.closing(at, span)
	}
	x := min(max(float64(s.pos.X)+s.vx*span.Seconds(), s.lane.left), s.lane.right)
	_, y := s.lane.at(x)
	return types.Point[int16]{X: int16(x), Y: int16(y)}
}

type herd map[uint32]pursuer

func (mc *mobControl) herd() herd {
	h := make(herd)
	for oid, c := range mc.mobs {
		if mob, ok := mc.a.b.Mobs[oid]; ok && c.aggro {
			h[oid] = mc.pursuer(oid, mob)
		}
	}
	return h
}

type arrival struct {
	herd  herd
	after time.Duration
	toll  bot.Toll
}

func (r arrival) finds(oid uint32, mob dto.Mob, at types.Point[int16]) types.Point[int16] {
	if p, ok := r.herd[oid]; ok && p.lane != nil {
		return p.closing(at, r.after)
	}
	return mob.Position
}

type assailant struct {
	pursuer
	attacks []*wz.MobAttack
	hurts   []hurt
}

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
		body := mc.a.figure().at(at)
		var shots bot.Shots
		for _, t := range assailants {
			pos := t.closing(at, walk)
			picks, motion, lead := 0, 0, 0
			hp, mp := 0.0, 0.0
			for i, attack := range t.attacks {
				if attack.Reaches(pos, true, body) || attack.Reaches(pos, false, body) {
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

func (mc *mobControl) bodies() bot.Bodies {
	type body struct {
		pursuer
		model *wz.Mob
		touch hurt
	}
	var list []body
	a := mc.a
	harms, herd := a.stats().harms(a), mc.herd()
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.BodyAttack == 0 {
			continue
		}
		p, ok := herd[oid]
		if !ok {
			p = pursuer{pos: mob.Position}
		}
		list = append(list, body{pursuer: p, model: model, touch: harms(model).touch})
	}
	return bot.Bodies{
		Safe:  float64(a.body.invincible.Sub(a.now).Milliseconds()),
		Every: float64(invincibleAfterHit.Milliseconds()),
		Touch: func(at types.Point[int16], after float64) (bot.Touch, bool) {
			for _, b := range list {
				pos := b.closing(at, time.Duration(after*float64(time.Millisecond)))
				if b.model.TouchAt(pos, at.X < pos.X).Overlaps(a.figure().at(at)) {
					return bot.Touch{HP: b.touch.hp, MP: b.touch.mp, Throws: b.touch.lands, Left: at.X < pos.X}, true
				}
			}
			return bot.Touch{}, false
		},
	}
}

func (t pursuer) closing(at types.Point[int16], walk time.Duration) types.Point[int16] {
	if t.lane == nil {
		return t.pos
	}
	x := float64(t.pos.X)
	if dx := float64(at.X) - x; math.Abs(dx) > chaseStop {
		x += math.Copysign(min(t.pace*walk.Seconds(), math.Abs(dx)-chaseStop), dx)
	}
	x = min(max(x, t.lane.left), t.lane.right)
	_, y := t.lane.at(x)
	return types.Point[int16]{X: int16(x), Y: int16(y)}
}

func (mc *mobControl) provoke(c *controlled) {
	c.aggro = true
	c.chase = mc.a.now.Add(chaseBase + time.Duration(mc.a.rng.Int64N(int64(chaseRandom))))
}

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
		if dx := float64(me.X) - c.x; math.Abs(dx) > chaseStop {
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
	mc.post(c, -1, 0)
	mc.a.metrics.add(&mc.a.metrics.MobMoves, 1)
}

func (mc *mobControl) post(c *controlled, split int8, aim uint32) {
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
	move := &request.MoveMob{OID: c.oid, MovementId: c.moveID, ActiveSkill: mc.asks(c), CenterSplit: split, Movements: c.frags}
	move.SetAim(aim)
	_ = mc.a.b.Send(move)
	mc.land(c)
	c.frags, c.held = nil, 0
}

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
