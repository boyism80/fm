package load

import (
	"math"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
)

// C_magic, the constant the client multiplies magic damage by (docs/analysis/client-damage §6.1).
const magicConstant = 0.011672973633297692

// charStats is what the client computes for the character from its base stats, worn equipment, and buffs
// (docs/analysis/client-damage §4).
type charStats struct {
	level, class           int
	str, dex, intl, luk    int
	pad, mad, pdd, acc     int
	mdd, eva               int
	weaponID               uint32
	weaponType             int
	attackSpeed            int
	mastery                int
	hpRecovery, mpRecovery int
	shootRange             int
}

// Mastery passives by weapon type; the client picks the one the weapon uses (0x6392AF).
var weaponMastery = map[int][]uint32{
	30: {1100000, 1200000}, 40: {1100000, 1200000},
	31: {1100001}, 41: {1100001},
	32: {1200001}, 42: {1200001},
	43: {1300000}, 44: {1300001},
	45: {3100000}, 46: {3200000},
	47: {4100000}, 33: {4200000},
	48: {5100001}, 49: {5200000},
}

// Passives whose x the client adds to accuracy and y to avoid (0x64ADD0).
var accuracyPassives = []uint32{3000000, 4000000, 5000000, 14000000, 15000000}

// How far a shot flies by weapon type, and the passives that lengthen it (UserLocal_TryShootAttack 0x7A9C77): the
// client shoots along a line in front of the character this long, for a basic shot and a skill with no box alike.
var shootRanges = map[int]struct {
	base     int
	passives []uint32
}{
	45: {300, []uint32{3000002, 13000001}}, 46: {300, []uint32{3000002, 13000001}},
	47: {200, []uint32{4000001, 14000001}}, 49: {200, nil},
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
		s.pad, s.mad, s.pdd, s.mdd = s.pad+int(e.PAD), s.mad+int(e.MAD), s.pdd+int(e.PDD), s.mdd+int(e.MDD)
		s.acc, s.eva = s.acc+int(e.ACC), s.eva+int(e.Avoid)
		if slot == -11 {
			s.weaponID = item.ItemID
			s.weaponType = int(item.ItemID/10000) % 100
			if w, ok := a.wz.Items[item.ItemID].(*wz.Weapon); ok && w.AttackSpeed > 0 {
				s.attackSpeed = w.AttackSpeed
			}
		}
	}
	// The thrown star, arrow, or bullet of the first slot adds its attack to the weapon's; a bow under Soul Arrow
	// shoots none (docs/analysis/client-damage §5.1).
	_, soul := b.Buff(constant.BuffFlagSoulArrow)
	if !soul || (s.weaponType != 45 && s.weaponType != 46) {
		var thrown int16
		var thrownID uint32
		for slot, item := range b.Items[constant.InventoryTypeConsume] {
			if slot > 0 && item.Count > 0 && projectileFor(s.weaponType, item.ItemID) && (thrown == 0 || slot < thrown) {
				thrown, thrownID = slot, item.ItemID
			}
		}
		if c, ok := a.wz.Items[thrownID].(*wz.Consume); ok {
			s.pad += int(c.ScrollIncPAD)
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
	if v, ok := b.Buff(constant.BuffFlagMagicDef); ok {
		s.mdd += int(v)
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
	for _, id := range weaponMastery[s.weaponType] {
		if d := a.skill(id); d != nil && d.Mastery > 0 {
			s.mastery = d.Mastery
			s.acc += d.X
		}
	}
	for _, id := range accuracyPassives {
		if d := a.skill(id); d != nil {
			s.acc, s.eva = s.acc+d.X, s.eva+d.Y
		}
	}
	s.acc, s.eva = min(max(s.acc, 0), 999), min(max(s.eva, 0), 999)
	shoot := shootRanges[s.weaponType]
	s.shootRange = shoot.base
	for _, id := range shoot.passives {
		if d := a.skill(id); d != nil {
			s.shootRange += d.Range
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

// strikes reports whether skill `id` is an attack the bot can make with the weapon it holds. One that flies a
// projectile goes out as a shot unless it is a spell, and only bows, crossbows, claws and guns have shot actions
// (0x63ABB5).
func (a *BotActor) strikes(id uint32) bool {
	sk := a.wz.Skills[id]
	if sk == nil || !sk.Attack || !sk.FitsWeapon(a.stats().weaponType) {
		return false
	}
	return !sk.Projectile || a.ranged() || a.isClass(2)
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

// mobHit is the damage the client reports when a mob touches the character or one of its attacks lands, 0 on a
// dodge: a magic attack takes CalcMobMagicDamage (0x658B98), a touch or a weapon attack CalcMobPhysicalDamage
// (0x6587B5) with the attack's own PAD when it has one.
func (s charStats) mobHit(a *BotActor, mob *wz.Mob, attack *wz.MobAttack) int {
	if attack != nil && attack.Magic {
		return s.magicHit(a, mob)
	}
	pad := mob.PADamage
	if attack != nil && attack.PADamage > 0 {
		pad = attack.PADamage
	}
	return s.physicalHit(a, mob, pad)
}

// dodge is the avoid the client weighs against the mob's accuracy: less by half the levels the mob is above.
func (s charStats) dodge(mob *wz.Mob) int {
	e := s.eva
	if gap := int(mob.Level) - s.level; gap > 0 {
		e = max(e-gap/2, 0)
	}
	return e
}

// physicalHit follows CalcMobPhysicalDamage: the dodge odds of CalcMobPhysicalMiss (0x657F84), the mob's PAD, and a
// cut from the character's defense measured against the standard defense of its class branch and level
// (Base.wz/StandardPDD, GetStandardPDD 0x65868B).
func (s charStats) physicalHit(a *BotActor, mob *wz.Mob, pad int) int {
	branch := s.class % 1000 / 100
	acc := float64(min(max(mob.ACC, 0), 999))
	odds := math.Inf(1)
	if acc > 0 {
		odds = float64(s.dodge(mob)) / (acc * 4.5) * 100
	}
	lo, hi := 2.0, 80.0
	if branch == 4 {
		lo, hi = 5, 95
	}
	if math.Min(math.Max(odds, lo), hi) > a.rng.Float64()*100 {
		return 0
	}
	p := float64(min(max(pad, 0), 1999))
	raw := a.roll(0.8*p, 0.85*p) * p * 0.01
	pdd := float64(min(max(s.pdd, 0), 1999))
	std := 0.0
	if branch < len(a.wz.StandardPDD) {
		std = float64(a.wz.StandardPDD[branch][min(s.level, 200)])
	}
	var stat float64
	if branch == 1 {
		stat = float64(s.luk+s.dex)*0.25 + float64(s.intl)/9 + float64(s.str)/3.5
	} else {
		stat = float64(s.luk)*0.25 + float64(s.dex)/3.5 + float64(s.str)*0.4 + float64(s.intl)/9
	}
	lv := float64(s.level)
	base := (stat*0.00125 + 0.28) * pdd
	var cut float64
	switch {
	case pdd >= std:
		cut = (lv/1300+stat/900+0.28)*(pdd-std)*0.7 + base
	case s.level < int(mob.Level):
		cut = (lv/550+stat*0.00125+0.28)*(pdd-std)*1.3 + base
	default:
		cut = (lv/550+stat*0.00125+0.28)*(pdd-std)*13/(float64(s.level-int(mob.Level))+13) + base
	}
	return int(math.Max(raw-cut, 1))
}

// magicHit follows CalcMobMagicDamage: a dodge when a roll in [0.1, 1] of the avoid reaches the mob's accuracy
// (CalcMobMagicMiss 0x6580E0), then the mob's MAD cut by the character's magic defense and stats.
func (s charStats) magicHit(a *BotActor, mob *wz.Mob) int {
	e := float64(s.dodge(mob))
	if e > 0 && a.roll(0.1*e, e) >= float64(min(max(mob.ACC, 0), 999)) {
		return 0
	}
	m := float64(min(max(mob.MADamage, 0), 1999))
	raw := a.roll(0.75*m, 0.8*m) * m * 0.01
	mdd := float64(min(max(s.mdd, 0), 1999))
	cut := 0.25
	if a.isClass(2) {
		cut = 0.3
	}
	dmg := raw - (float64(s.luk)*0.2+float64(s.str)/7+float64(s.dex)/6+mdd)*cut
	return int(math.Max(dmg, 1))
}

// physicalAim is the range of the roll that decides whether a weapon attack lands: it lands when the roll reaches the
// mob's avoid (0x6548E4: accuracy*100/(255+10*levels the mob is above), times 0.7 to 1.3).
func (s charStats) physicalAim(mob *wz.Mob) (lo, hi float64) {
	gap := max(int(mob.Level)-s.level, 0)
	h := 100 * float64(s.acc) / float64(255+10*gap)
	return 0.7 * h, 1.3 * h
}

// magicAim is the range of the roll that decides whether an attack spell lands (docs/analysis/client-damage §6.1).
func (s charStats) magicAim(mob *wz.Mob) (lo, hi float64) {
	gap := max(int(mob.Level)-s.level, 0)
	acc := 5 * (s.intl/10 + s.luk/10)
	h := 100 * float64(acc) / float64(255+10*gap)
	return 0.5 * h, 1.2 * h
}

func avoid(mob *wz.Mob) float64 {
	return float64(min(max(mob.EVA, 0), 999))
}

// landing is the chance that an aim roll in [lo, hi] reaches the mob's avoid.
func landing(lo, hi float64, mob *wz.Mob) float64 {
	if hi <= lo {
		if lo >= avoid(mob) {
			return 1
		}
		return 0
	}
	return min(max((hi-avoid(mob))/(hi-lo), 0), 1)
}

// mean stands for a roll when the brain weighs what an attack does on average.
func mean(lo, hi float64) float64 {
	return (lo + hi) / 2
}

// shootActions are the actions the client fires a ranged weapon with (Action_IsShoot 0x448B69), by the names of
// the client's action table (Action_InitNames 0x483DF3).
var shootActions = map[string]bool{
	"shoot1": true, "shoot2": true, "shootF": true, "avenger": true, "handgun": true, "doublefire": true,
	"triplefire": true, "fake": true, "backstep": true, "shot": true, "rapidfire": true, "homing": true,
	"stormbreath": true, "magnumshot": true, "windshot": true,
}

// physical is one landed hit of a weapon attack (docs/analysis/client-damage §5), with roll drawing each random
// factor.
func (s charStats) physical(a *BotActor, mob *wz.Mob, skill uint32, roll func(lo, hi float64) float64) float64 {
	data := a.skill(skill)
	gap := max(int(mob.Level)-s.level, 0)
	w := float64(min(max(s.pad, 0), 5000))
	m := float64(s.mastery) / 100
	main := func(stat int) float64 { return roll(0.9*m*float64(stat), float64(stat)) }
	// A ranged weapon hits as a shot only when the client fires it: a skill it swings on its melee path does so by its
	// own action.
	action := ""
	if sk := a.wz.Skills[skill]; sk != nil {
		action = sk.Action
	}
	shot := a.needsProjectile(skill) || shootActions[action]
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
	case 45, 46:
		c := 3.4
		if s.weaponType == 46 {
			c = 3.6
		}
		switch {
		case skill == uint32(constant.SkillPowerKnockBack), skill == uint32(constant.SkillPowerKnockBack3201003):
			base = (3.4*main(s.dex) + float64(s.str)) * w / 150
		case !shot:
			base = (main(s.dex) + float64(s.str)) * w / 200
		default:
			base = (c*main(s.dex) + float64(s.str)) * w / 100
		}
	case 47:
		switch constant.SkillID(skill) {
		case constant.SkillLuckySeven, constant.SkillTripleThrow, constant.SkillLuckySevenCygnus, constant.SkillTripleThrowCygnus:
			base = 5 * roll(0.5*float64(s.luk), float64(s.luk)) * w / 100
		default:
			base = (main(s.luk) + float64(s.str+s.dex)) * w / 150
		}
	case 48:
		base = (4.8*main(s.str) + float64(s.dex)) * w / 100
	case 49:
		switch {
		case shot:
			base = (3.6*main(s.dex) + float64(s.str)) * w / 100
		case action == "somersault" || action == "straight":
			base = (1.8*main(s.dex) + float64(s.str)) * w / 100
		default:
			base = (main(s.dex) + float64(s.str)) * w / 200
		}
	default:
		base = 4.2 * main(s.str) * w / 100
	}
	if gap > 0 {
		base = base * float64(100-gap) / 100
	}
	base -= roll(0.5, 0.6) * float64(min(max(mob.PDDamage, 0), 1999))
	if data != nil && data.Damage > 0 {
		base = base * float64(data.Damage) / 100
	}
	return math.Max(base, 1)
}

// targetFactors are what the client multiplies each hit on the i-th target of these attacks by (0x632A1C: 0x970358,
// 0x9703D0, 0x970448); a target past the table takes nothing.
var targetFactors = map[constant.SkillID][]float64{
	constant.SkillIronArrowCrossbow: {1, .9, .81, .729, .6561, .59049, .531441, .478296, .430467, .38741, .348678, .31381, .282429, .254186, .228767},
	constant.SkillChainLightning:    {1, .5, .25, .125, .0625, .03125},
	constant.SkillBarrage:           {1, .5, .25, .125, .0625, .03125},
	constant.SkillPiercing:          {1, 1.2, 1.44, 1.728, 2.0736, 2.48832},
}

// targetFactor is what the client multiplies each rolled hit on the i-th target of an attack by. Arrow Bomb's first
// target takes half and the rest its x percent.
func (a *BotActor) targetFactor(skill uint32, i int) float64 {
	if constant.SkillID(skill) == constant.SkillArrowBombBow {
		if i == 0 {
			return .5
		}
		return float64(a.skill(skill).X) / 100
	}
	factors, ok := targetFactors[constant.SkillID(skill)]
	if !ok {
		return 1
	}
	if i >= len(factors) {
		return 0
	}
	return factors[i]
}

// scale multiplies the rolled hits on the i-th target of an attack the way the client does after rolling them, and
// reports whether the attack ends at this target: an Arrow Bomb whose first hit on its first target missed bursts on
// nothing, so the client sends that target alone (UserLocal_TryShootAttack 0x7AB2DF).
func (a *BotActor) scale(skill uint32, i int, damages []dto.DamagePair) bool {
	stop := constant.SkillID(skill) == constant.SkillArrowBombBow && i == 0 && damages[0].Damage == 0
	f := a.targetFactor(skill, i)
	for j := range damages {
		damages[j].Damage = uint32(float64(damages[j].Damage) * f)
	}
	return stop
}

// magic is one landed hit of an attack spell (docs/analysis/client-damage §6.1), with roll drawing each random factor.
func (s charStats) magic(mob *wz.Mob, data *wz.SkillLevelData, element string, roll func(lo, hi float64) float64) float64 {
	m := float64(min(max(s.mad, 0), 96830))
	q := (5*float64(data.Mastery) + 10) * 0.009
	x := roll(q*m, m)
	b := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*x
	d := b * float64(data.MAD) * 100 * magicConstant * magicConstant
	d = elementFactor(mob, element) * d
	d -= roll(0.5, 0.6) * float64(min(max(mob.MDDamage, 0), 1999))
	return math.Max(d, 1)
}

// yield is the exp one swing of an attack earns on average against a mob: the chance it lands, times the share of
// the mob's HP its hits take, times the mob's exp. The brain weighs hunting grounds by it.
func (s charStats) yield(a *BotActor, mob *wz.Mob, skill uint32) float64 {
	data := a.skill(skill)
	hits := 1
	if data != nil && data.AttackCount > 0 {
		hits = data.AttackCount
	}
	lo, hi := s.physicalAim(mob)
	var dmg float64
	if a.magicSkill(skill) && data != nil {
		lo, hi = s.magicAim(mob)
		dmg = s.magic(mob, data, a.wz.Skills[skill].ElemAttr, mean)
	} else {
		dmg = s.physical(a, mob, skill, mean)
	}
	share := min(dmg*a.targetFactor(skill, 0)*float64(hits)/math.Max(float64(mob.MaxHP), 1), 1)
	return landing(lo, hi, mob) * share * float64(mob.EXP)
}

// strongest is the attack skill the bot owns that hits hardest by its data, 0 for the plain attack.
func (a *BotActor) strongest() uint32 {
	var best uint32
	power := 0
	for id := range a.b.Skills {
		if !a.strikes(id) || id == healSkill {
			continue
		}
		d := a.skill(id)
		if d == nil {
			continue
		}
		if p := max(d.Damage, d.MAD) * max(d.AttackCount, 1); p > power {
			best, power = id, p
		}
	}
	return best
}

// heal is the damage Heal does to an undead mob, split over the n targets it hit (docs/analysis/client-damage §6.3).
func (s charStats) heal(a *BotActor, mob *wz.Mob, data *wz.SkillLevelData, element string, n int) uint32 {
	m := float64(min(max(s.mad, 0), 96830))
	j := a.roll(0.2*float64(s.intl), 0.8*float64(s.intl))
	d := (1.5*j + float64(s.luk)) * (1 + 0.3*float64(n)) * float64(data.HP) / 100 * m * 0.005 / float64(n)
	d = d * 100 * magicConstant
	d = elementFactor(mob, element) * d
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
