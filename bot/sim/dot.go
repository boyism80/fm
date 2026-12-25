package sim

import (
	"math"
	"strings"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

const dotCap = 30000

const dotEvery = time.Second

var dotFlags = []constant.MobBuffFlag{constant.MobBuffPoison, constant.MobBuffVenom, constant.MobBuffNinjaAmbush}

var poisoners = map[constant.SkillID]struct {
	weakens string
	boost   constant.SkillID
}{
	constant.SkillPoisonBrace:  {},
	constant.SkillFireDemon:    {weakens: "f"},
	constant.SkillIceDemon:     {weakens: "i"},
	constant.SkillFlamethrower: {boost: constant.SkillElementBoost},
}

var venoms = map[constant.SkillID]constant.SkillID{
	constant.SkillLuckySeven:    constant.SkillVenom,
	constant.SkillAvenger:       constant.SkillVenom,
	constant.SkillTripleThrow:   constant.SkillVenom,
	constant.SkillDoubleStab:    constant.SkillVenom4220005,
	constant.SkillSavageBlow:    constant.SkillVenom4220005,
	constant.SkillAssaulter:     constant.SkillVenom4220005,
	constant.SkillAssassinate:   constant.SkillVenom4220005,
	constant.SkillBoomerangStep: constant.SkillVenom4220005,
}

var ambushes = map[constant.SkillID]bool{constant.SkillNinjaAmbush: true, constant.SkillNinjaAmbush4221004: true}

func (w *World) tickDots() {
	if w.here == nil {
		return
	}
	for _, m := range w.here.mobs {
		for _, flag := range dotFlags {
			b, ok := m.buffs[flag]
			if !ok || b.x <= 0 || m.hp <= 1 {
				continue
			}
			w.here.hit(m, uint64(min(uint32(b.x), m.hp-1)))
		}
	}
}

func (w *World) poisonAfter(skill uint32, data *wz.SkillLevelData, damaged []*mob) {
	poison, ok := poisoners[constant.SkillID(skill)]
	sk := w.wz.Skills[skill]
	if !ok || data == nil || data.Time <= 0 || sk == nil {
		return
	}
	prop := data.Prop
	if prop <= 0 {
		prop = 100
	}
	amp := w.amplifier()
	if d := w.levelData(uint32(poison.boost)); d != nil && d.X > 0 {
		amp *= 1 + float64(d.X)/100
	}
	for _, m := range damaged {
		if m.hp == 0 || w.rng.IntN(100)+1 > prop {
			continue
		}
		weak := 1.0
		if poison.weakens != "" {
			weak = 1.5
		} else if attr := sk.ElemAttr; attr != "" {
			switch m.model.ElemResist[strings.ToLower(attr[:1])] {
			case 1, 2:
				weak = 0.5
			case 3:
				weak = 1.5
			}
		}
		if !w.takesDot(m, sk, poison.weakens != "") {
			continue
		}
		base := float64(int(m.model.MaxHP)/max(70-w.level(skill), 1)) + 0.999
		tick := int16(math.Floor(min(max(base*weak*amp, 1), dotCap)))
		w.here.buffMob(m, constant.MobBuffPoison, tick, skill, data.Time)
	}
}

func (w *World) venomAfter(skill uint32, damaged []*mob) {
	venom, ok := venoms[constant.SkillID(skill)]
	if !ok {
		return
	}
	data := w.levelData(uint32(venom))
	sk := w.wz.Skills[uint32(venom)]
	if data == nil || sk == nil || data.Prop <= 0 || data.Time <= 0 {
		return
	}
	str, dex, luk := w.totalStats()
	matk := max(data.MAD, 1)
	for _, m := range damaged {
		if m.hp == 0 || w.rng.IntN(100)+1 > data.Prop || !w.takesDot(m, sk, false) {
			continue
		}
		b := m.buffs[constant.MobBuffVenom]
		if b != nil && b.stack >= 3 {
			continue
		}
		v55 := max(str+luk, 1)
		v43 := int(float64(w.rng.IntN(v55)) + float64(v55)*0.8)
		roll := min(max(matk*(dex+5*v43)/49, 1), dotCap)
		tick, stack := roll, 1
		if b != nil {
			tick, stack = min(int(b.x)+roll, dotCap), b.stack+1
		}
		w.here.buffMob(m, constant.MobBuffVenom, int16(max(tick, 1)), uint32(venom), data.Time)
		m.buffs[constant.MobBuffVenom].stack = stack
	}
}

func (w *World) ambushAt(skill uint32, data *wz.SkillLevelData) {
	sk := w.wz.Skills[skill]
	if !ambushes[constant.SkillID(skill)] || data == nil || data.Time <= 0 || sk == nil {
		return
	}
	at, ok := w.me.Position(w.wz)
	if !ok {
		return
	}
	area := data.Area(int32(at.X), int32(at.Y), w.me.Stance%2 != 0)
	prop := data.Prop
	if prop <= 0 {
		prop = 100
	}
	str, _, luk := w.totalStats()
	tick := int16(min(max((w.level(skill)+30)*data.Damage*(str+luk)/2000, 1), dotCap))
	n := 0
	for _, m := range w.here.mobs {
		if data.MobCount > 0 && n >= data.MobCount {
			break
		}
		if m.hp == 0 || !area.ContainsPoint(types.Point[int32]{X: int32(m.pos.X), Y: int32(m.pos.Y)}) {
			continue
		}
		n++
		if w.rng.IntN(100)+1 <= prop && w.takesDot(m, sk, false) {
			w.here.buffMob(m, constant.MobBuffNinjaAmbush, tick, skill, data.Time)
		}
	}
}

func (w *World) takesDot(m *mob, sk *wz.Skill, weakened bool) bool {
	if m.model.Boss || m.model.DamagedByMob {
		return false
	}
	if weakened {
		return true
	}
	for _, e := range []string{sk.ElemAttr, sk.ExtraElement} {
		if e == "" {
			continue
		}
		switch m.model.ElemResist[strings.ToLower(e[:1])] {
		case 1, 2:
			return false
		}
	}
	return true
}

func (w *World) amplifier() float64 {
	for _, id := range []constant.SkillID{constant.SkillElementAmplification, constant.SkillElementAmplification2210001} {
		if d := w.levelData(uint32(id)); d != nil && d.Y > 0 {
			return float64(d.Y) / 100
		}
	}
	return 1
}

func (w *World) level(skill uint32) int {
	return int(w.me.Skills[skill])
}

func (w *World) totalStats() (str, dex, luk int) {
	str, dex, luk = int(w.me.Str), int(w.me.Dex), int(w.me.Luk)
	for slot, item := range w.me.Items[constant.InventoryTypeEquipment] {
		if slot >= 0 || slot <= -100 || item.Equip == nil {
			continue
		}
		str, dex, luk = str+int(item.Equip.Str), dex+int(item.Equip.Dex), luk+int(item.Equip.Luk)
	}
	return str, dex, luk
}
