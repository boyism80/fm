package load

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// The client gives a hit this long before the next one lands (sub_7ADF5D sets +0x16D4 to 1500).
const invincibleAfterHit = 1500 * time.Millisecond

// The client regenerates HP and MP each on its own every 10 s while standing (sub_8371C9).
const regenInterval = 10 * time.Second

// body keeps what the client does for the character without the player: reporting touches by mobs and
// regenerating while it stands.
type body struct {
	a          *BotActor
	blows      []blow
	invincible time.Time
	hpRegenAt  time.Time
	mpRegenAt  time.Time
	dead       bool
}

// blow is a mob attack under way that lands at a moment, on the character if it still stands in its range.
type blow struct {
	oid    uint32
	attack *wz.MobAttack
	lands  time.Time
}

func newBody(a *BotActor) *body {
	return &body{a: a}
}

func (bd *body) warped() {
	bd.invincible = time.Time{}
	bd.blows = nil
}

// struckBy remembers a mob attack that started, to judge when it lands as the client does on its hit frame.
func (bd *body) struckBy(oid uint32, attack *wz.MobAttack, lands time.Time) {
	bd.blows = append(bd.blows, blow{oid: oid, attack: attack, lands: lands})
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
		if bd.a.b.HP == 0 && !bd.dead {
			bd.dead = true
			clear(bd.a.buffs)
			bd.a.metrics.add(&bd.a.metrics.Deaths, 1)
			bd.a.event("dead")
		} else if bd.a.b.HP > 0 {
			bd.dead = false
		}
	}
}

func (bd *body) tick() {
	if bd.dead || bd.a.b.HP == 0 {
		return
	}
	bd.land()
	bd.touch()
	bd.regenerate()
}

// touch reports the first mob the character overlaps once its invincibility is over, with the client's damage.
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
		bd.invincible = a.now.Add(invincibleAfterHit)
		damage := a.stats().mobHit(a, model, nil)
		var dir uint8
		if dx < 0 {
			dir = 1
		}
		_ = a.b.Send(&request.Damaged{
			UpdateTick: uint32(a.now.UnixMilli()),
			Type:       constant.IncomingHitCollide,
			Damage:     int32(damage),
			MobID:      mob.MobId,
			OID:        oid,
			Direction:  dir,
		})
		a.metrics.add(&a.metrics.Hits, 1)
		if damage > 0 {
			a.event("hit")
		}
		return
	}
}

// land reports the mob attacks whose moment came while the character stands in their range and is not
// invincible from the last hit; the others missed it.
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
		model := a.wz.Monsters[mob.MobId]
		if model == nil {
			continue
		}
		bd.invincible = a.now.Add(invincibleAfterHit)
		damage := a.stats().mobHit(a, model, bl.attack)
		var dir uint8
		if me.X < pos.X {
			dir = 1
		}
		_ = a.b.Send(&request.Damaged{
			UpdateTick: uint32(a.now.UnixMilli()),
			Type:       constant.IncomingHitType(bl.attack.Index - 1),
			Damage:     int32(damage),
			MobID:      mob.MobId,
			OID:        bl.oid,
			Direction:  dir,
		})
		a.metrics.add(&a.metrics.AttackHits, 1)
		if damage > 0 {
			a.event("hit")
		}
	}
	bd.blows = left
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

// standing reports whether the character is still on its feet with nothing playing, as the client regenerates.
func (a *BotActor) standing() bool {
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
