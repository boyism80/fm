package sim

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

const summonOIDs = 1 << 24

func (w *World) soulArrow() bool {
	_, ok := w.me.Buff(constant.BuffFlagSoulArrow)
	weapon, held := w.me.Items[constant.InventoryTypeEquipment][-11]
	if !ok || !held {
		return false
	}
	kind := weapon.ItemID / 10000 % 100
	return kind == 45 || kind == 46
}

// call puts out the summon of a skill as the recorded run showed it, in place of the one out, for d
// (services/game Summons.Add).
func (w *World) call(s response.SpawnSummon, d time.Duration) {
	w.dismiss(uint32(s.SkillID))
	w.summoned++
	s.OwnerID, s.OID = w.me.CharID, summonOIDs+w.summoned
	w.summons[uint32(s.SkillID)] = &s
	w.show(&s)
	w.At(w.now.Add(d), func() {
		if out := w.summons[uint32(s.SkillID)]; out != nil && out.OID == s.OID {
			w.dismiss(uint32(s.SkillID))
		}
	})
}

func (w *World) show(s *response.SpawnSummon) {
	if at, ok := w.me.Position(w.wz); ok {
		s.Position = types.Vector2[int16]{X: at.X, Y: at.Y}
	}
	w.send(s)
}

func (w *World) dismiss(skill uint32) {
	if s := w.summons[skill]; s != nil {
		delete(w.summons, skill)
		w.send(&response.RemoveSummon{OwnerID: s.OwnerID, OID: s.OID})
	}
}

func (w *World) follow() {
	for skill, s := range w.summons {
		if s.MovementType == constant.SummonMoveFollow || s.MovementType == constant.SummonMoveCircleFollow {
			w.show(s)
		} else {
			delete(w.summons, skill)
		}
	}
}

func (w *World) summonAttack(p *request.SummonAttack) {
	for _, pair := range p.Damages {
		m, ok := w.here.mobs[pair.OID]
		if !ok {
			continue
		}
		for _, d := range pair.DamagePairs {
			w.here.hit(m, uint64(d.Damage))
		}
	}
}
