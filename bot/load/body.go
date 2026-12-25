package load

import (
	"iter"
	"math"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// The client gives a hit this long before the next one lands (sub_7ADF5D sets +0x16D4 to 1500).
const invincibleAfterHit = 1500 * time.Millisecond

// An attack with knockback pushes the character straight out, harder from the floor than in the air
// (UserLocal_SetDamaged 0x7ADF5D); another hit pushes it as bot.HitPush does.
const (
	knockbackPush    = 1900.0
	knockbackAirPush = 900.0
)

const regenInterval = 10 * time.Second

type body struct {
	a          *BotActor
	fall       *moveExec
	blows      []*blow
	braced     []braced
	invincible time.Time
	hp         uint16
	hpRegenAt  time.Time
	mpRegenAt  time.Time
	dead       bool
}

func newBody(a *BotActor) *body {
	return &body{a: a}
}

func (bd *body) placed() {
	bd.invincible = time.Time{}
	bd.blows, bd.braced = nil, nil
	a := bd.a
	bd.fall = &moveExec{route: func(time.Time) ([]bot.Outbound, types.Point[int16], bool) { return a.b.Land(a.wz) }, mapID: a.b.Map}
}

func (bd *body) footing() bot.Footing {
	b := bd.a.b
	switch {
	case b.Foothold > 0:
		return bot.OnFloor
	case b.Foothold == 0:
		return bot.InAir
	case b.Rising && (bd.a.now.Before(bd.a.played) || b.Playing()):
		return bot.ClimbingUp
	}
	return bot.OnRope
}

func (bd *body) push(left bool, attack *wz.MobAttack, on bot.Footing) (float64, float64) {
	if attack == nil && on == bot.ClimbingUp {
		return 0, 0
	}
	vx, vy := bot.HitPush, -bot.HitPush
	if attack != nil && attack.Knockback {
		vx, vy = knockbackAirPush, 0
		if on == bot.OnFloor {
			vx = knockbackPush
		}
	}
	if left {
		vx = -vx
	}
	return vx, vy
}

func (bd *body) knocked(left bool, attack *wz.MobAttack) {
	a := bd.a
	if stance, ok := a.b.Buff(constant.BuffFlagStance); ok && a.rng.IntN(100) < min(int(stance), 100) {
		return
	}
	vx, vy := bd.push(left, attack, bd.footing())
	if vx == 0 && vy == 0 {
		return
	}
	if a.b.Playing() {
		_ = a.b.Cut(a.now)
	}
	if !a.b.Keeps(a.wz, vx, vy) {
		a.metrics.add(&a.metrics.KnockFalls, 1)
	}
	var choose strikeChoice
	if r := a.orders.running; r != nil {
		if aimer, ok := r.exec.(interface {
			aim(a *BotActor) strikeChoice
		}); ok {
			choose = aimer.aim(a)
		}
	}
	bd.fall = newKnock(a, vx, vy, choose)
}

func (bd *body) slid() {
	bd.fall = newSlide(bd.a)
}

func (bd *body) holds(at types.Point[int16], left bool) bool {
	vx, vy := bd.push(left, nil, bot.OnFloor)
	return bd.a.b.KeepsAt(bd.a.wz, at, vx, vy)
}

func (bd *body) falling() bool {
	return bd.fall != nil
}

func (bd *body) struckBy(oid uint32, attack *wz.MobAttack, left bool, aim uint32) {
	mob, ok := bd.a.b.Mobs[oid]
	if !ok {
		return
	}
	model := bd.a.wz.Monsters[mob.MobId]
	if model == nil {
		return
	}
	bl := &blow{oid: oid, attack: attack, pos: mob.Position, left: left, lands: bd.a.now.Add(time.Duration(attack.AttackAfter) * time.Millisecond)}
	switch attack.Form {
	case wz.MobAttackTargeted:
		me, ok := bd.a.place()
		if !ok || aim != bd.target() || !attack.Targeted(bl.pos, left, bd.a.figure().at(me)) {
			return
		}
	case wz.MobAttackBall:
		bl.throw(types.Point[int32]{X: int32(int16(aim)), Y: int32(int16(aim >> 16))})
	default:
		bl.boxes = attack.Boxes(bd.a.wz.Maps[bd.a.b.Map], bl.pos, left, aim)
	}
	bl.damage = bd.a.stats().mobHit(bd.a, model, attack)
	bd.blows = append(bd.blows, bl)
}

func (bd *body) target() uint32 {
	return bd.a.b.CharID << 2
}

func (bd *body) receive(pkt any) {
	switch p := pkt.(type) {
	case *response.MoveMob:
		mob, ok := bd.a.b.Mobs[p.OID]
		if !ok || p.CenterSplit < 0 {
			return
		}
		model := bd.a.wz.Monsters[mob.MobId]
		if model == nil {
			return
		}
		if at := model.Attack(int(p.CenterSplit>>1) - mobAttackAction); at != nil {
			bd.struckBy(p.OID, at, p.CenterSplit&1 == 1, p.Aim())
		}
	case *response.UpdateStats:
		if _, ok := p.Stats[constant.StatHP]; !ok {
			return
		}
		if bd.a.b.HP < bd.hp {
			bd.a.event("hit")
		}
		bd.hp = bd.a.b.HP
		if bd.a.b.HP == 0 && !bd.dead {
			bd.dead = true
			bd.fall, bd.blows, bd.braced = nil, nil, nil
			clear(bd.a.buffs)
			bd.a.metrics.add(&bd.a.metrics.Deaths, 1)
			bd.a.event("dead")
			bd.a.ledger.died = bd.a.b.Map
		} else if bd.a.b.HP > 0 {
			bd.dead = false
		}
	}
}

func (bd *body) tick() {
	if bd.dead || bd.a.b.HP == 0 {
		return
	}
	bd.report()
	bd.land()
	bd.touch()
	bd.brace()
	bd.regenerate()
}

func (bd *body) fly() {
	if bd.dead || bd.a.b.HP == 0 {
		return
	}
	if bd.fall != nil && bd.fall.tick(bd.a).kind != running {
		bd.fall = nil
	}
}

func (bd *body) touch() {
	a := bd.a
	if a.now.Before(bd.invincible) {
		return
	}
	me, ok := a.place()
	if !ok {
		return
	}
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.BodyAttack == 0 {
			continue
		}
		seen := a.mobs.sees(oid, mob)
		if a.now.Before(seen.appears) || !model.TouchAt(seen.pos, seen.left).Overlaps(a.figure().at(me)) {
			continue
		}
		damage := a.stats().mobHit(a, model, nil)
		left := me.X < seen.pos.X
		bd.collide(oid, left, damage)
		if damage > 0 {
			bd.knocked(left, nil)
		}
		return
	}
}

func (bd *body) collide(oid uint32, left bool, damage int) {
	a := bd.a
	mob, ok := a.b.Mobs[oid]
	if !ok {
		return
	}
	bd.invincible = a.now.Add(invincibleAfterHit)
	var dir uint8
	if left {
		dir = 1
	}
	var reflect uint8
	if damage > 0 {
		guard, _ := a.b.Buff(constant.BuffFlagPowerguard)
		reflect = uint8(max(guard, 0))
	}
	_ = a.b.Send(&request.Damaged{
		UpdateTick: uint32(a.now.UnixMilli()),
		Type:       constant.IncomingHitCollide,
		Damage:     int32(damage),
		MobID:      mob.MobId,
		OID:        oid,
		Direction:  dir,
		Reflect:    reflect,
	})
	a.metrics.add(&a.metrics.Hits, 1)
}

func (bd *body) land() {
	a := bd.a
	me, ok := a.place()
	if !ok {
		return
	}
	left := bd.blows[:0]
	for _, bl := range bd.blows {
		if a.now.Before(bl.lands) {
			left = append(left, bl)
			continue
		}
		if _, ok := a.b.Mobs[bl.oid]; !ok {
			continue
		}
		if a.now.Before(bd.invincible) || !bl.hits(a.figure().at(me), a.b.Foothold > 0, a.now) {
			if a.now.Before(bl.ends()) {
				left = append(left, bl)
			}
			continue
		}
		bd.strike(bl)
		if bl.damage > 0 {
			bd.knocked(bl.left, bl.attack)
		}
	}
	bd.blows = left
}

func (bd *body) strike(bl *blow) {
	a := bd.a
	bd.invincible = a.now.Add(invincibleAfterHit)
	var dir uint8
	if bl.left {
		dir = 1
	}
	mobID := uint32(0)
	if mob, ok := a.b.Mobs[bl.oid]; ok {
		mobID = mob.MobId
	}
	_ = a.b.Send(&request.Damaged{
		UpdateTick: uint32(a.now.UnixMilli()),
		Type:       constant.IncomingHitType(bl.attack.Index - 1),
		Damage:     int32(bl.damage),
		MobID:      mobID,
		OID:        bl.oid,
		Direction:  dir,
	})
	a.metrics.add(&a.metrics.AttackHits, 1)
}

const dodgeLead = 300 * time.Millisecond

type threat struct {
	blow *blow

	oid   uint32
	mob   sighting
	model *wz.Mob
	hurt  hurt
	dies  int
}

func (th threat) left(at types.Point[int16], after int) bool {
	if th.blow != nil {
		return th.blow.left
	}
	return at.X < th.mob.after(at, after).X
}

func (bd *body) finds(th threat, at types.Point[int16], on bot.Footing, from time.Time, after int) (float64, float64, bool) {
	if th.dies > 0 && after+int(from.Sub(bd.a.now)/time.Millisecond) >= th.dies {
		return 0, 0, false
	}
	if bl := th.blow; bl != nil {
		when := from.Add(time.Duration(after) * time.Millisecond)
		past := when.Sub(bl.lands)
		if past < 0 || past >= max(bl.flies, bot.MoveTick*time.Millisecond) || !bl.hits(bd.a.figure().at(at), on == bot.OnFloor, when) {
			return 0, 0, false
		}
		vx, vy := bd.push(bl.left, bl.attack, on)
		return vx, vy, true
	}
	if from.Add(time.Duration(after) * time.Millisecond).Before(th.mob.appears) {
		return 0, 0, false
	}
	pos := th.mob.after(at, after+int(from.Sub(bd.a.now)/time.Millisecond))
	left := th.mob.left
	if th.mob.chases {
		left = at.X < pos.X
	}
	if !th.model.TouchAt(pos, left).Overlaps(bd.a.figure().at(at)) {
		return 0, 0, false
	}
	vx, vy := bd.push(at.X < pos.X, nil, on)
	return vx, vy, true
}

func (bd *body) threats(me types.Point[int16], from time.Time, within time.Duration, span float64) []threat {
	a := bd.a
	var list []threat
	for _, bl := range bd.blows {
		if _, ok := a.b.Mobs[bl.oid]; !ok || bl.damage == 0 || bl.lands.Sub(from) > within || bl.ends().Before(from) || bl.ends().Before(bd.invincible) {
			continue
		}
		hp, mp := a.guarded(float64(bl.damage))
		list = append(list, threat{blow: bl, oid: bl.oid, hurt: hurt{lands: 1, hp: hp, mp: mp}})
	}
	harms := a.stats().harms(a)
	up := int32(span)
	across := up + int32(mobWalkSpeed*1.4*within.Seconds())
	near := a.figure().at(me)
	near.Left, near.Top, near.Right, near.Bottom = near.Left-across, near.Top-across, near.Right+across, near.Bottom+across
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.BodyAttack == 0 {
			continue
		}
		seen := a.mobs.sees(oid, mob)
		if seen.appears.Sub(from) > within || !model.TouchAt(seen.pos, seen.left).Overlaps(near) {
			continue
		}
		if touch := harms(model).touch; touch.lands > 0 {
			list = append(list, threat{oid: oid, mob: seen, model: model, hurt: touch})
		}
	}
	return list
}

func (bd *body) endures(me types.Point[int16], lock time.Duration) bool {
	a := bd.a
	from := a.now
	within := lock
	if left := bd.invincible.Sub(from); left > 0 {
		within = max(lock, left+lock)
	}
	first := math.MaxInt
	var push [2]float64
	for _, th := range bd.threats(me, from, within, 0) {
		for after := 0; after <= int(within/time.Millisecond) && after < first; after += bot.MoveTick {
			if from.Add(time.Duration(after) * time.Millisecond).Before(bd.invincible) {
				continue
			}
			if vx, vy, found := bd.finds(th, me, bot.OnFloor, from, after); found {
				first, push = after, [2]float64{vx, vy}
				break
			}
		}
	}
	return first == math.MaxInt || a.b.KeepsAt(a.wz, me, push[0], push[1])
}

type stay struct {
	at       types.Point[int16]
	on       bot.Footing
	from, to int
}

type strikeFound struct {
	th     threat
	at     types.Point[int16]
	on     bot.Footing
	after  int
	vx, vy float64
}

func (bd *body) coming(me types.Point[int16], stays []stay) []threat {
	until, span := 0, 0.0
	for _, st := range stays {
		until = max(until, st.to)
		span = max(span, math.Abs(float64(st.at.X)-float64(me.X)), math.Abs(float64(st.at.Y)-float64(me.Y)))
	}
	return bd.threats(me, bd.a.now, time.Duration(until)*time.Millisecond, span)
}

func (bd *body) due(within time.Duration) (hurt, bool) {
	a := bd.a
	me, ok := a.place()
	if !ok {
		return hurt{}, false
	}
	on := bot.OnFloor
	switch {
	case a.b.OnRope():
		on = bot.OnRope
	case a.b.Aloft():
		on = bot.InAir
	}
	stays := []stay{{at: me, on: on, to: int(within/time.Millisecond) + 1}}
	if a.walk.moving(a) {
		if course := a.walk.course(a, within); len(course) > 0 {
			stays = course[:min(len(course), int(within/time.Millisecond)/bot.MoveTick+1)]
		}
	}
	for f := range bd.finding(bd.coming(me, stays), stays) {
		return f.th.hurt, true
	}
	return hurt{}, false
}

func (bd *body) finding(threats []threat, stays []stay) iter.Seq[strikeFound] {
	a := bd.a
	return func(yield func(strikeFound) bool) {
		for _, st := range stays {
			for after := st.from; after < st.to; after += bot.MoveTick {
				if a.now.Add(time.Duration(after) * time.Millisecond).Before(bd.invincible) {
					continue
				}
				for _, th := range threats {
					if vx, vy, found := bd.finds(th, st.at, st.on, a.now, after); found && !yield(strikeFound{th, st.at, st.on, after, vx, vy}) {
						return
					}
				}
			}
		}
	}
}

func (bd *body) clears(move *moveExec) bool {
	me, ok := bd.a.b.Position(bd.a.wz)
	if !ok {
		return false
	}
	way, _ := move.whole(bd.a)
	for f := range bd.finding(bd.coming(me, way), way) {
		if !bd.a.b.KeepsAt(bd.a.wz, f.at, f.vx, f.vy) {
			return false
		}
	}
	return true
}

func (bd *body) brace() {
	a := bd.a
	if bd.fall != nil || a.b.Foothold == 0 || a.now.Add(dodgeLead).Before(bd.invincible) {
		return
	}
	me, ok := a.b.Position(a.wz)
	if !ok {
		return
	}
	from := a.now
	if a.played.After(from) {
		from = a.played
	}
	list := bd.threats(me, from, dodgeLead, 0)
	if len(list) == 0 {
		return
	}
	horizon := int(dodgeLead / time.Millisecond)
	now := bd.footing()
	plan := func(wait, dir, x, y int) (bot.Dodge, int, bool) {
		by := -1
		d, ok := a.b.Dodge(a.wz, wait, horizon, dir, x, y, func(at types.Point[int16], on bot.Footing, after int) (float64, float64, bool) {
			if dir == 0 {
				on = now
			}
			if from.Add(time.Duration(after) * time.Millisecond).Before(bd.invincible) {
				return 0, 0, false
			}
			for i, th := range list {
				if vx, vy, found := bd.finds(th, at, on, from, after); found {
					by = i
					return vx, vy, true
				}
			}
			return 0, 0, false
		})
		return d, by, ok
	}
	best, by, ok := plan(0, 0, 0, 0)
	if !ok || !best.Struck || best.Kept {
		return
	}
	toward := 1
	if !list[by].left(me, best.After) {
		toward = -1
	}
	jumped := false
	held := max(int(a.acting.Sub(from)/time.Millisecond), 0)
	held = (held + bot.MoveTick - 1) / bot.MoveTick * bot.MoveTick
	for _, dir := range []int{toward, -toward} {
		for _, keys := range [][2]int{{0, -1}, {dir, 0}} {
			for wait := held; wait < horizon; wait += bot.MoveTick {
				d, i, ok := plan(wait, dir, keys[0], keys[1])
				if !ok || !d.Beats(best) {
					continue
				}
				best, by, jumped = d, i, true
			}
		}
	}
	if !jumped {
		return
	}
	left := bd.blows[:0]
	for _, bl := range bd.blows {
		if bl.ends().Sub(from) > dodgeLead {
			left = append(left, bl)
		}
	}
	bd.blows = left
	bd.fall = &moveExec{route: func(time.Time) ([]bot.Outbound, types.Point[int16], bool) { return best.Packets, best.End, true }, mapID: a.b.Map}
	if best.Struck {
		th := list[by]
		bd.braced = append(bd.braced, braced{threat: th, left: th.left(best.At, best.After), when: from.Add(time.Duration(best.After) * time.Millisecond)})
	}
	a.metrics.add(&a.metrics.Dodges, 1)
	if !best.Kept && best.End.Y > me.Y {
		a.metrics.add(&a.metrics.KnockFalls, 1)
	}
}

type braced struct {
	threat threat
	left   bool
	when   time.Time
}

func (bd *body) report() {
	left := bd.braced[:0]
	for _, br := range bd.braced {
		if bd.a.now.Before(br.when) {
			left = append(left, br)
			continue
		}
		if bd.a.now.Before(bd.invincible) {
			continue
		}
		th := br.threat
		if th.blow != nil {
			bd.strike(th.blow)
			continue
		}
		bd.collide(th.oid, br.left, bd.a.stats().mobHit(bd.a, th.model, nil))
	}
	bd.braced = left
}

func (bd *body) regenerate() {
	a := bd.a
	if !a.standing() {
		return
	}
	rate := 1.0
	if m := a.wz.Maps[a.b.Map]; m != nil && m.RecoveryRate > 0 {
		rate = float64(m.RecoveryRate)
	}
	if a.b.HP < a.b.MaxHP && !a.now.Before(bd.hpRegenAt) {
		bd.hpRegenAt = a.now.Add(regenInterval)
		_ = a.b.Send(&request.HealOverTime{HealHP: uint16(float64(10+a.stats().hpRecovery) * rate)})
	}
	if a.b.MP < a.b.MaxMP && !a.now.Before(bd.mpRegenAt) {
		bd.mpRegenAt = a.now.Add(regenInterval)
		_ = a.b.Send(&request.HealOverTime{HealMP: uint16(float64(3+a.stats().mpRecovery) * rate)})
	}
}

func (a *BotActor) standing() bool {
	if a.body.falling() {
		return false
	}
	if r := a.orders.running; r != nil {
		return a.still(r.exec)
	}
	return true
}

func (a *BotActor) still(exec executor) bool {
	switch e := exec.(type) {
	case *moveExec:
		return !e.moving(a)
	case *huntExec:
		return e.idle(a)
	case *portalExec:
		return false
	case *travelExec:
		return e.exec == nil || a.still(e.exec)
	}
	return true
}
