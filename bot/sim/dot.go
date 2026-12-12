package sim

import (
	"math"
	"strings"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

// dotCap is the most a tick of poison, venom or Ninja Ambush takes (script/lib/combat.lua).
const dotCap = 30000

// dotEvery is how often the server lets the poisons of the mobs tick (MobPoisonTickTimer).
const dotEvery = time.Second

// dotFlags are the mob buffs that take HP every tick, as their values say.
var dotFlags = []constant.MobBuffFlag{constant.MobBuffPoison, constant.MobBuffVenom, constant.MobBuffNinjaAmbush}

// poisoners are the attacks that poison the mobs they hit on their prop: the element the script leaves the mob weak to
// first, if any, and the skill that raises the poison by its x percent, if any (script/skill 2101005, 2121003, 2221003,
// 5211004).
var poisoners = map[constant.SkillID]struct {
	weakens string
	boost   constant.SkillID
}{
	constant.SkillPoisonBrace:  {},
	constant.SkillFireDemon:    {weakens: "f"},
	constant.SkillIceDemon:     {weakens: "i"},
	constant.SkillFlamethrower: {boost: constant.SkillElementBoost},
}

// venoms are the attacks that may put the thief's venom on the mobs they hit, and the venom skill they use (script/skill
// 4001334, 4001344, 4111005, 4121007, 4201005, 4211002, 4221001, 4221007).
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

// ambushes are the skills that set Ninja Ambush on the mobs in their area when cast (script/skill 4121004, 4221004).
var ambushes = map[constant.SkillID]bool{constant.SkillNinjaAmbush: true, constant.SkillNinjaAmbush4221004: true}

// tickDots takes from each living mob of the bot's field what its poisons tick for, leaving it 1 HP at least
// (MobPoisonTickTimer.Handle).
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

// poisonAfter poisons the mobs an attack damaged as the skill's script does: on the skill's prop (all with none), a
// tick of the mob's max HP over 70 less the skill level, more on a mob weak to the skill's element, with the caster's
// Element Amplification and with the poisoner's boost (combat.lua apply_prob_status, compute_poison_tick_damage).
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

// venomAfter puts the thief's venom on the mobs an attack damaged, on the venom's prop: a stack adds a roll of
// matk·(DEX + 5·v)/49 to the tick, v about 0.8 to 1.8 times STR + LUK, three stacks at most (combat.lua apply_venom).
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

// ambushAt sets Ninja Ambush on the mobs in the skill's area around the caster, on its prop, as many as its mob count:
// a tick of (level + 30)·damage·(STR + LUK)/2000 (combat.lua apply_ninja_ambush_skill).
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

// takesDot reports whether the mob takes a poison of the skill: no boss, none a mob that resists the skill's element
// unless the skill left it weak first (Mob.canReceiveMobBuff).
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

// amplifier is what the caster's Element Amplification multiplies a poison by, 1 without it (combat.lua
// element_amp_from_class).
func (w *World) amplifier() float64 {
	for _, id := range []constant.SkillID{constant.SkillElementAmplification, constant.SkillElementAmplification2210001} {
		if d := w.levelData(uint32(id)); d != nil && d.Y > 0 {
			return float64(d.Y) / 100
		}
	}
	return 1
}

// level is the character's level of the skill.
func (w *World) level(skill uint32) int {
	return int(w.me.Skills[skill])
}

// totalStats is the character's STR, DEX and LUK with what its equipment adds (Character.totalStats).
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
