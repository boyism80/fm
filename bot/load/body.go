package load

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// The client gives a hit this long before the next one lands (sub_7ADF5D sets +0x16D4 to 1500).
const invincibleAfterHit = 1500 * time.Millisecond

// The client regenerates HP and MP each on its own every 10 s while standing (sub_8371C9).
const regenInterval = 10 * time.Second

// body keeps what the client does for the character without the player: reporting touches by mobs and
// regenerating while it stands.
type body struct {
	a          *BotActor
	invincible time.Time
	hpRegenAt  time.Time
	mpRegenAt  time.Time
	dead       bool
}

func newBody(a *BotActor) *body {
	return &body{a: a}
}

func (bd *body) warped() {
	bd.invincible = time.Time{}
}

func (bd *body) receive(pkt any) {
	switch p := pkt.(type) {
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
		damage := a.stats().touchDamage(a, model)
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
	switch e := a.exec.(type) {
	case *moveExec:
		return !e.moving(a)
	case *huntExec:
		return e.idle(a)
	case *portalExec:
		return false
	}
	return true
}
