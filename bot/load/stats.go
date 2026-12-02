package load

import (
	"math"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// C_magic, the constant the client multiplies magic damage by (docs/analysis/client-damage §6.1).
const magicConstant = 0.011672973633297692

// charStats is what the client computes for the character from its base stats, worn equipment, and buffs
// (docs/analysis/client-damage §4).
type charStats struct {
	level, class           int
	str, dex, intl, luk    int
	pad, mad, pdd, acc     int
	eva                    int
	weaponID               uint32
	weaponType             int
	attackSpeed            int
	mastery                int
	hpRecovery, mpRecovery int
}

// Mastery passives by weapon type; the client picks the one the weapon uses (0x6392AF).
var weaponMastery = map[int][]uint32{
	30: {1100000}, 40: {1100000},
	31: {1100001}, 41: {1100001},
	32: {1200001}, 42: {1200001},
	43: {1300000}, 44: {1300001},
	45: {3100000}, 46: {3200000},
	47: {4100000}, 33: {4200000},
}

func (a *BotActor) stats() charStats {
	b := a.b
	s := charStats{
		level: int(b.Level), class: int(b.Class),
		str: int(b.Str), dex: int(b.Dex), intl: int(b.Int), luk: int(b.Luk),
		attackSpeed: 6, mastery: 10,
	}
	for slot, item := range b.Items[constant.InventoryTypeEquipment] {
		if slot >= 0 || item.Equip == nil {
			continue
		}
		e := item.Equip
		s.str, s.dex, s.intl, s.luk = s.str+int(e.Str), s.dex+int(e.Dex), s.intl+int(e.Int), s.luk+int(e.Luk)
		s.pad, s.mad, s.pdd = s.pad+int(e.PAD), s.mad+int(e.MAD), s.pdd+int(e.PDD)
		s.acc, s.eva = s.acc+int(e.ACC), s.eva+int(e.Avoid)
		if slot == -11 {
			s.weaponID = item.ItemID
			s.weaponType = int(item.ItemID/10000) % 100
			if w, ok := a.wz.Items[item.ItemID].(*wz.Weapon); ok && w.AttackSpeed > 0 {
				s.attackSpeed = w.AttackSpeed
			}
		}
	}
	s.mad += s.intl
	if a.isClass(3) || a.isClass(4) {
		s.acc += int(0.6*float64(s.dex) + 0.3*float64(s.luk))
	} else {
		s.acc += int(0.8*float64(s.dex) + 0.5*float64(s.luk))
	}
	s.eva += s.dex/4 + s.luk/2
	if v, ok := b.Buff(constant.BuffFlagWeaponAtk); ok {
		s.pad += int(v)
	}
	if v, ok := b.Buff(constant.BuffFlagMagicAtk); ok {
		s.mad += int(v)
	}
	if v, ok := b.Buff(constant.BuffFlagWeaponDef); ok {
		s.pdd += int(v)
	}
	if v, ok := b.Buff(constant.BuffFlagAcc); ok {
		s.acc += int(v)
	}
	if v, ok := b.Buff(constant.BuffFlagAvoid); ok {
		s.eva += int(v)
	}
	if v, ok := b.Buff(constant.BuffFlagBooster); ok {
		s.attackSpeed += int(v)
	}
	s.acc, s.eva = min(max(s.acc, 0), 999), min(max(s.eva, 0), 999)
	for _, id := range weaponMastery[s.weaponType] {
		if d := a.skill(id); d != nil && d.Mastery > 0 {
			s.mastery = d.Mastery
		}
	}
	switch {
	case a.isClass(1):
		if d := a.skill(1000000); d != nil {
			s.hpRecovery = d.HP
		}
	case a.isClass(2):
		s.mpRecovery = int(float64(a.b.Skills[2000000]) * float64(s.level) * 0.1)
	}
	return s
}

// isClass reports the branch of the class the way the client reads it: the hundreds digit.
func (a *BotActor) isClass(branch int) bool {
	return int(a.b.Class)%1000/100 == branch
}

// skill is the level data of a skill the bot has learned, nil when it has not.
func (a *BotActor) skill(id uint32) *wz.SkillLevelData {
	level := a.b.Skills[id]
	if level <= 0 {
		return nil
	}
	sk := a.wz.Skills[id]
	if sk == nil {
		return nil
	}
	return sk.LevelData[int(level)]
}

func (a *BotActor) roll(lo, hi float64) float64 {
	if hi <= lo {
		return lo
	}
	return lo + (hi-lo)*a.rng.Float64()
}

// touchDamage is the damage the client reports when a mob walks into the character (sub_658B98), 0 on a dodge
// (sub_6580E0).
func (s charStats) touchDamage(a *BotActor, mob *wz.Mob) int {
	avoid := s.eva
	if gap := int(mob.Level) - s.level; gap > 0 {
		avoid -= gap / 2
	}
	if avoid > 0 && a.roll(0.1*float64(avoid), float64(avoid)) >= float64(min(max(mob.ACC, 0), 999)) {
		return 0
	}
	p := float64(min(max(mob.PADamage, 0), 1999))
	raw := a.roll(0.75*p, 0.8*p) * p * 0.01
	d := float64(min(max(s.pdd, 0), 1999))
	cut := 0.25
	if a.isClass(2) {
		cut = 0.3
	}
	dmg := raw - (float64(s.luk)*0.2+float64(s.str)/7+float64(s.dex)/6+d)*cut
	return int(math.Max(dmg, 1))
}

// physical is one hit of a weapon attack (docs/analysis/client-damage §5), 0 on a miss.
func (s charStats) physical(a *BotActor, mob *wz.Mob, data *wz.SkillLevelData) uint32 {
	gap := max(int(mob.Level)-s.level, 0)
	h := 100 * float64(s.acc) / float64(255+10*gap)
	if a.roll(0.7*h, 1.3*h) < float64(min(max(mob.EVA, 0), 999)) {
		return 0
	}
	w := float64(min(max(s.pad, 0), 5000))
	m := float64(s.mastery) / 100
	main := func(stat int) float64 { return a.roll(0.9*m*float64(stat), float64(stat)) }
	var base float64
	switch s.weaponType {
	case 30, 31, 32, 37, 38:
		base = (4*main(s.str) + float64(s.dex)) * w / 100
	case 33:
		if a.isClass(4) {
			base = (3.6*main(s.luk) + float64(s.str+s.dex)) * w / 100
		} else {
			base = (4*main(s.str) + float64(s.dex)) * w / 100
		}
	case 40:
		base = (4.6*main(s.str) + float64(s.dex)) * w / 100
	case 41, 42:
		base = (3.4*main(s.str) + float64(s.dex)) * w / 100
	case 43, 44:
		base = (3*main(s.str) + float64(s.dex)) * w / 100
	case 45:
		base = (3.4*main(s.dex) + float64(s.str)) * w / 100
	case 46:
		base = (3.6*main(s.dex) + float64(s.str)) * w / 100
	case 47:
		base = (main(s.luk) + float64(s.str+s.dex)) * w / 150
	default:
		base = 4.2 * main(s.str) * w / 100
	}
	if gap > 0 {
		base = base * float64(100-gap) / 100
	}
	base -= a.roll(0.5, 0.6) * float64(min(max(mob.PDDamage, 0), 1999))
	if data != nil && data.Damage > 0 {
		base = base * float64(data.Damage) / 100
	}
	return uint32(math.Max(base, 1))
}

// magic is one hit of an attack spell (docs/analysis/client-damage §6.1), 0 on a miss.
func (s charStats) magic(a *BotActor, mob *wz.Mob, data *wz.SkillLevelData, element string) uint32 {
	gap := max(int(mob.Level)-s.level, 0)
	acc := 5 * (s.intl/10 + s.luk/10)
	h := 100 * float64(acc) / float64(255+10*gap)
	if a.roll(0.5*h, 1.2*h) < float64(min(max(mob.EVA, 0), 999)) {
		return 0
	}
	m := float64(min(max(s.mad, 0), 96830))
	q := (5*float64(data.Mastery) + 10) * 0.009
	x := a.roll(q*m, m)
	b := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*x
	d := b * float64(data.MAD) * 100 * magicConstant * magicConstant
	d = elementFactor(mob, element) * d
	d -= a.roll(0.5, 0.6) * float64(min(max(mob.MDDamage, 0), 1999))
	return uint32(math.Max(d, 1))
}

// heal is the damage Heal does to an undead mob, split over the n targets it hit (docs/analysis/client-damage §6.3).
func (s charStats) heal(a *BotActor, mob *wz.Mob, data *wz.SkillLevelData, n int) uint32 {
	m := float64(min(max(s.mad, 0), 96830))
	j := a.roll(0.2*float64(s.intl), 0.8*float64(s.intl))
	d := (1.5*j + float64(s.luk)) * (1 + 0.3*float64(n)) * float64(data.HP) / 100 * m * 0.005 / float64(n)
	d = d * 100 * magicConstant
	d = elementFactor(mob, "h") * d
	d -= a.roll(0.5, 0.6) * float64(min(max(mob.MDDamage, 0), 1999))
	return uint32(math.Max(d, 1))
}

// elementFactor is how a mob takes an element: immune, strong, or weak, from its WZ elemAttr.
func elementFactor(mob *wz.Mob, element string) float64 {
	if element == "" {
		return 1
	}
	switch mob.ElemResist[element] {
	case 1:
		return 0
	case 2:
		return 0.5
	case 3:
		return 1.5
	}
	return 1
}
