package load

import (
	"math"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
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
	blows      []blow
	braced     []braced
	invincible time.Time
	// hp is the HP the server last gave the character.
	hp        uint16
	hpRegenAt time.Time
	mpRegenAt time.Time
	dead      bool
}

// blow is a mob attack under way that lands at a moment, on the character if it still stands in its range, with
// the damage it does then.
type blow struct {
	oid    uint32
	attack *wz.MobAttack
	lands  time.Time
	damage int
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

// struckBy remembers a mob attack that started, to judge when it lands as the client does on its hit frame. Its
// damage is rolled once, so a player who moves for it meets the same hit.
func (bd *body) struckBy(oid uint32, attack *wz.MobAttack, lands time.Time) {
	mob, ok := bd.a.b.Mobs[oid]
	if !ok {
		return
	}
	model := bd.a.wz.Monsters[mob.MobId]
	if model == nil {
		return
	}
	bd.blows = append(bd.blows, blow{oid: oid, attack: attack, lands: lands, damage: bd.a.stats().mobHit(bd.a, model, attack)})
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
			bd.struckBy(p.OID, at, bd.a.now.Add(time.Duration(at.AttackAfter)*time.Millisecond))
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
	me, ok := a.b.Position(a.wz)
	if !ok {
		return
	}
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.BodyAttack == 0 {
			continue
		}
		dx, dy := int(me.X)-int(mob.Position.X), int(me.Y)-int(mob.Position.Y)
		if dx < -30 || dx > 30 || dy < -60 || dy > 20 {
			continue
		}
		damage := a.stats().mobHit(a, model, nil)
		bd.collide(oid, me, damage)
		if damage > 0 {
			bd.knocked(dx < 0, nil)
		}
		return
	}
}

// collide reports the touch of a mob on the character at me and keeps it invincible for a while.
func (bd *body) collide(oid uint32, me types.Point[int16], damage int) {
	a := bd.a
	mob, ok := a.b.Mobs[oid]
	if !ok {
		return
	}
	bd.invincible = a.now.Add(invincibleAfterHit)
	var dir uint8
	if me.X < mob.Position.X {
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
	me, ok := a.b.Position(a.wz)
	if !ok {
		return
	}
	left := bd.blows[:0]
	for _, bl := range bd.blows {
		if a.now.Before(bl.lands) {
			left = append(left, bl)
			continue
		}
		mob, ok := a.b.Mobs[bl.oid]
		if !ok || a.now.Before(bd.invincible) {
			continue
		}
		pos := types.Point[int16]{X: mob.Position.X, Y: mob.Position.Y}
		if !covers(bl.attack, pos, me, mob.Stance%2 == 1) {
			continue
		}
		bd.strike(bl, pos, me)
		if bl.damage > 0 {
			bd.knocked(me.X < pos.X, bl.attack)
		}
	}
	bd.blows = left
}

// strike reports the hit of a mob attack that found the character at me, standing off the mob at pos, and keeps it
// invincible for a while.
func (bd *body) strike(bl blow, pos, me types.Point[int16]) {
	a := bd.a
	bd.invincible = a.now.Add(invincibleAfterHit)
	var dir uint8
	if me.X < pos.X {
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
	oid    uint32
	attack *wz.MobAttack
	due    int
	pos    types.Point[int16]
	facing bool
	pace   float64
	damage int
}

// finds reports the push of the threat on the character at at, held as on tells, after ms from now.
func (bd *body) finds(th threat, at types.Point[int16], on bot.Footing, after int) (float64, float64, bool) {
	if th.attack != nil {
		if after < th.due || after >= th.due+bot.MoveTick || !covers(th.attack, th.pos, at, th.facing) {
			return 0, 0, false
		}
		vx, vy := bd.push(at.X < th.pos.X, th.attack, on)
		return vx, vy, true
	}
	x := int(th.pos.X) + int(th.pace*float64(after)/1000)
	dx, dy := int(at.X)-x, int(at.Y)-int(th.pos.Y)
	if dx < -30 || dx > 30 || dy < -60 || dy > 20 {
		return 0, 0, false
	}
	vx, vy := bd.push(dx < 0, nil, on)
	return vx, vy, true
}

func (bd *body) threats(me types.Point[int16], from time.Time, within time.Duration, span float64) []threat {
	a := bd.a
	var list []threat
	for _, bl := range bd.blows {
		ahead := bl.lands.Sub(from)
		mob, ok := a.b.Mobs[bl.oid]
		if ahead < 0 || ahead > within || !ok || bl.damage == 0 || bl.lands.Before(bd.invincible) {
			continue
		}
		list = append(list, threat{oid: bl.oid, attack: bl.attack, due: int(ahead / time.Millisecond), pos: types.Point[int16]{X: mob.Position.X, Y: mob.Position.Y}, facing: mob.Stance%2 == 1, damage: bl.damage})
	}
	reach := 30 + span + mobWalkSpeed*1.4*within.Seconds()
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		dy := float64(me.Y - mob.Position.Y)
		if model == nil || model.BodyAttack == 0 || math.Abs(float64(me.X-mob.Position.X)) > reach || dy < -60-span || dy > 20+span {
			continue
		}
		pace := 0.0
		if mob.Stance>>1 == constant.StanceWalkRight>>1 {
			pace = walkPace(model)
			if mob.Stance%2 == 1 {
				pace = -pace
			}
		}
		if damage := a.stats().mobHit(a, model, nil); damage > 0 {
			list = append(list, threat{oid: oid, pos: types.Point[int16]{X: mob.Position.X, Y: mob.Position.Y}, pace: pace, damage: damage})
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
			if vx, vy, found := bd.finds(th, me, bot.OnFloor, after); found {
				first, push = after, [2]float64{vx, vy}
				break
			}
		}
	}
	return first == math.MaxInt || a.b.KeepsAt(a.wz, me, push[0], push[1])
}

// clears reports whether the move the packets play, sent now, meets no hit the character sees coming while it flies
// that knocks it off the floor it comes down on. A hit finds the character where the last move it sent leaves it
// (touch, land), from when it sends the move, moveLead before it plays (moveExec), until it sends the next.
func (bd *body) clears(packets []bot.Outbound) bool {
	a := bd.a
	me, ok := a.b.Position(a.wz)
	if !ok {
		return false
	}
	type stay struct {
		at       types.Point[int16]
		from, to int
	}
	var flight []stay
	plays, on := 0, a.b.Foothold
	if a.played.After(a.now) {
		plays = int(a.played.Sub(a.now) / time.Millisecond)
	}
	span := 0.0
	for _, pkt := range packets {
		move, ok := pkt.(*request.MovePlayer)
		if !ok {
			continue
		}
		sent := max(0, plays-int(moveLead(on, move)/time.Millisecond))
		if n := len(flight); n > 0 && flight[n-1].to < 0 {
			flight[n-1].to = sent
		}
		var end *dto.AbsoluteLifeMovement
		for _, frag := range move.Fragments {
			switch f := frag.(type) {
			case *dto.AbsoluteLifeMovement:
				plays += int(f.Duration)
				end, on = f, f.Foothold
				span = max(span, math.Abs(float64(f.Position.X-me.X)), math.Abs(float64(f.Position.Y-me.Y)))
			case *dto.JumpDownMovement:
				plays += int(f.Duration)
				end, on = nil, 0
			}
		}
		if end != nil && end.Foothold == 0 {
			flight = append(flight, stay{at: types.Point[int16]{X: end.Position.X, Y: end.Position.Y}, from: sent, to: -1})
		}
	}
	if n := len(flight); n > 0 && flight[n-1].to < 0 {
		flight[n-1].to = plays
	}
	list := bd.threats(me, a.now, time.Duration(plays)*time.Millisecond, span)
	for _, st := range flight {
		for after := st.from; after < st.to; after += bot.MoveTick {
			if a.now.Add(time.Duration(after) * time.Millisecond).Before(bd.invincible) {
				continue
			}
			for _, th := range list {
				if vx, vy, found := bd.finds(th, st.at, bot.InAir, after); found && !a.b.KeepsAt(a.wz, st.at, vx, vy) {
					return false
				}
			}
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
				if vx, vy, found := bd.finds(th, at, on, after); found {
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
	if list[by].pos.X < me.X {
		toward = -1
	}
	jumped := false
	for _, dir := range []int{toward, -toward} {
		for _, keys := range [][2]int{{0, -1}, {dir, 0}} {
			for wait := 0; wait < horizon; wait += bot.MoveTick {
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
		if bl.lands.Sub(from) > dodgeLead {
			left = append(left, bl)
		}
	}
	bd.blows = left
	bd.fall = &moveExec{route: func(time.Time) ([]bot.Outbound, types.Point[int16], bool) { return best.Packets, best.End, true }, mapID: a.b.Map}
	if best.Struck {
		th := list[by]
		bd.braced = append(bd.braced, braced{threat: th, at: best.At, when: from.Add(time.Duration(best.After) * time.Millisecond)})
	}
	a.metrics.add(&a.metrics.Dodges, 1)
	if !best.Kept && best.End.Y > me.Y {
		a.metrics.add(&a.metrics.KnockFalls, 1)
	}
}

type braced struct {
	threat threat
	at     types.Point[int16]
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
		if th.attack != nil {
			bd.strike(blow{oid: th.oid, attack: th.attack, damage: th.damage}, th.pos, br.at)
			continue
		}
		bd.collide(th.oid, br.at, th.damage)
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
		_ = a.b.Send(&request.HealOverTime{Tick: 0x1400, HealHP: uint16(float64(10+a.stats().hpRecovery) * rate)})
	}
	if a.b.MP < a.b.MaxMP && !a.now.Before(bd.mpRegenAt) {
		bd.mpRegenAt = a.now.Add(regenInterval)
		_ = a.b.Send(&request.HealOverTime{Tick: 0x1400, HealMP: uint16(float64(3+a.stats().mpRecovery) * rate)})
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
