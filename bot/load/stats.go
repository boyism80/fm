package load

import (
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
)

// C_magic, the constant the client multiplies magic damage by (docs/analysis/client-damage §6.1).
const magicConstant = 0.011672973633297692

// clientPercent is the client's float32 0.01, which scales an element's strength (docs/analysis/client-damage §7).
const clientPercent = 0.009999999776482582

// charStats is what the client computes for the character from its base stats, worn equipment, and buffs
// (docs/analysis/client-damage §4).
type charStats struct {
	level, class           int
	str, dex, intl, luk    int
	pad, mad, pdd, acc     int
	mdd, eva               int
	weaponID               uint32
	weaponType             int
	weaponAttack           int
	attackSpeed            int
	mastery                int
	hpRecovery, mpRecovery int
	shootRange             int
	// critChance and critPercent are the share of weapon hits that crit, in percent, and what a crit does of the
	// hit before the mob's defense came off.
	critChance, critPercent float64
	// partner is the level data of the Shadow Partner out beside the character, nil when none is.
	partner *wz.SkillLevelData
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

// Weapon experts by weapon type: one the character learned takes the place of the mastery, and its x adds to the
// weapon attack where the mastery's adds to the accuracy (Skill_WeaponMastery 0x6392AF, BasicStat_Calc 0x64BB01).
var weaponExperts = map[int]uint32{45: 3120005, 46: 3220004}

// Skills whose mastery the client adds to a weapon's, learned and not cast: Beholder's to the spear's and the
// polearm's (Skill_WeaponMastery 0x6393AF, 0x6395BD).
var masteryBoosts = map[int]uint32{43: 1321007, 44: 1321007}

// Critical passives by weapon type, their prop the chance and damage the percent of a crit (the server's
// criticalLevelData).
var criticalPassives = map[int][]uint32{
	45: {3000001, 13000000}, 46: {3000001, 13000000},
	47: {4100001, 14100001},
	48: {15110000},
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

// ownRangeShots are the shots that fly as far as the skill's own range rather than the weapon's
// (UserLocal_TryShootAttack 0x7AA19F).
var ownRangeShots = []uint32{3121003, 3221003, 5121002, 5221007, 5001003, 5201006, 5210000, 5221004, 5211006, 5220011, 5221009, 15111007, 15111006, 11101004}

// stats are the character's stats, worked out once between two packets: only the server changes what they come from.
func (a *BotActor) stats() charStats {
	if a.measured == nil {
		s := a.measure()
		a.measured = &s
	}
	return *a.measured
}

// measure works the stats out from what the character is, wears and has on.
func (a *BotActor) measure() charStats {
	b := a.b
	s := charStats{
		level: int(b.Level), class: int(b.Class),
		str: int(b.Str), dex: int(b.Dex), intl: int(b.Int), luk: int(b.Luk),
		attackSpeed: 6,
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
			if w, ok := a.wz.Items[item.ItemID].(*wz.Weapon); ok {
				s.weaponAttack = min(max(w.Attack, 0), 9)
				if w.AttackSpeed > 0 {
					s.attackSpeed = w.AttackSpeed
				}
			}
		}
	}
	// The thrown star, arrow, or bullet the client fires adds its attack to the weapon's; a bow under Soul Arrow
	// shoots none (docs/analysis/client-damage §5.1). A capsule fired in its place is weighed by its skill.
	_, soul := b.Buff(constant.BuffFlagSoulArrow)
	if !soul || (s.weaponType != 45 && s.weaponType != 46) {
		_, thrownID := a.projectile(s.weaponType, 0)
		if c, ok := a.wz.Items[thrownID].(*wz.Consume); ok {
			s.pad += int(c.ScrollIncPAD)
		}
	}
	s.mad += s.intl
	// The base accuracy and avoid by class branch, brawlers and gunslingers apart (0x64ADD0).
	switch {
	case s.class/10 == 51:
		s.acc += int(0.9*float64(s.dex) + 0.3*float64(s.luk))
		s.eva += int(1.5*float64(s.dex) + float64(s.luk/2))
	case s.class/10 == 52:
		s.acc += int(0.6*float64(s.dex) + 0.3*float64(s.luk))
		s.eva += s.luk/2 + s.dex/8
	case a.isClass(3) || a.isClass(4) || a.isClass(5):
		s.acc += int(0.6*float64(s.dex) + 0.3*float64(s.luk))
		s.eva += s.dex/4 + s.luk/2
	default:
		s.acc += int(0.8*float64(s.dex) + 0.5*float64(s.luk))
		s.eva += s.dex/4 + s.luk/2
	}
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
	s.partner = a.shadowPartner()
	s.critPercent = 100
	for _, id := range criticalPassives[s.weaponType] {
		if d := a.skill(id); d != nil {
			s.critChance, s.critPercent = float64(d.Prop), float64(d.Damage)
		}
	}
	// Sharp Eyes holds its chance in the high byte and its percent in the low one.
	if v, ok := b.Buff(constant.BuffFlagSharpEyes); ok {
		s.critChance += float64(v >> 8)
		s.critPercent += float64(v & 0xFF)
	}
	for _, id := range weaponMastery[s.weaponType] {
		if d := a.skill(id); d != nil && d.Mastery > 0 {
			s.mastery = d.Mastery
			s.acc += d.X
		}
	}
	if d := a.skill(weaponExperts[s.weaponType]); d != nil && d.Mastery > 0 {
		s.mastery = d.Mastery
		s.pad += d.X
	}
	if d := a.skill(masteryBoosts[s.weaponType]); d != nil {
		s.mastery += d.Mastery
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
// (0x63ABB5). A summon's damage is the summon's, which the skill only casts. The bot leaves Meso Explosion alone: it
// strikes only around the mesos on the ground, for little at this data's x.
func (a *BotActor) strikes(id uint32) bool {
	sk := a.wz.Skills[id]
	if sk == nil || !sk.Attack || sk.Meso || sk.SummonMobCount > 0 || !sk.FitsWeapon(a.stats().weaponType) {
		return false
	}
	return !sk.Projectile || a.ranged() || a.isClass(2)
}

// swings reports whether the client swings the skill now, with mp left and in the air or not: it would use the skill,
// the client makes it in the air, and the bot has what the skill throws.
func (a *BotActor) swings(skill uint32, mp int, air bool) bool {
	if skill != 0 && a.refusal(skill, mp) != "" {
		return false
	}
	if air && !a.airStrike(skill) {
		return false
	}
	return !a.needsProjectile(skill) || a.projectileSlot(skill) != 0 || a.soulArrow()
}

// refusal is why the client would not use the skill now with mp left, "" when it would: the bot has the skill, the MP
// and the HP (Skill_CheckUseCost 0x638F48), a morph lets it use the skill (Skill_Dispatch 0x7BACB9), it carries the
// items the skill uses, and it is in the state the skill asks (Skill_DoMeleeAttack 0x7BC530).
func (a *BotActor) refusal(skill uint32, mp int) string {
	d := a.skill(skill)
	if d == nil {
		return "NOT_LEARNED"
	}
	if mp < a.mpCost(skill) {
		return "NO_MP"
	}
	if hp := int(a.b.HP); hp <= a.hpCost(skill) || slices.Contains(roars, skill) && hp < int(a.b.MaxHP)/2 {
		return "NO_HP"
	}
	if a.b.Cooling(skill, a.now) {
		return "COOLING"
	}
	sk := a.wz.Skills[skill]
	if sk == nil {
		return ""
	}
	morph, _ := a.b.Buff(constant.BuffFlagMorph)
	if morph != 0 && !sk.Morphable() {
		return "MORPHED"
	}
	vehicle, _ := a.b.Buff(constant.BuffFlagMonsterRiding)
	if vehicle != 0 && !sk.Rideable() {
		return "RIDING"
	}
	hidden, _ := a.b.Buff(constant.BuffFlagDarksight)
	if hidden != 0 && !sk.Hideable() && a.b.Skills[uint32(constant.SkillVanish)] <= 0 {
		return "HIDDEN"
	}
	if d.ItemCon > 0 && a.itemCount(uint32(d.ItemCon)) < max(d.ItemConNo, 1) {
		return "NO_ITEM"
	}
	ready := true
	switch sk.State() {
	case wz.SkillStateMorph:
		ready = morph != 0
	case wz.SkillStateSuperMorph:
		ready = morph == constant.MorphSuperTransform || morph == constant.MorphSuperTransformFemale
	case wz.SkillStateCombo:
		combo, _ := a.b.Buff(constant.BuffFlagCombo)
		ready = combo > 1
	case wz.SkillStateCharge:
		charge, _ := a.b.Buff(constant.BuffFlagWkCharge)
		ready = charge != 0
	case wz.SkillStateBattleship:
		ready = vehicle/10000 == 193
	case wz.SkillStateFullEnergy:
		energy, _ := a.b.Buff(constant.BuffFlagEnergyCharge)
		ready = energy >= 10000
	case wz.SkillStateDarkSight:
		ready = hidden != 0
	}
	if !ready {
		return "NOT_READY"
	}
	return ""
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

// mobCount is how many mobs one attack of the skill hits at most: its mobCount, one for a skill without and for the
// basic attack.
func (a *BotActor) mobCount(skill uint32) int {
	if d := a.skill(skill); d != nil && d.MobCount > 0 {
		return d.MobCount
	}
	return 1
}

// amplifiedSpells are the spells whose MP the learned Element Amplification multiplies by its x
// (Skill_ElementAmplification 0x63A248).
var amplifiedSpells = []uint32{2001004, 2001005, 2101004, 2101005, 2111002, 2111003, 2111006, 2121001, 2121003, 2121006,
	2121007, 2201004, 2201005, 2211002, 2211003, 2211006, 2221001, 2221003, 2221006, 2221007, 12001003, 12101002, 12101006,
	12111003, 12111005, 12111006}

// roars are the attacks that take x percent of the user's max HP in place of an hpCon, refused under half of it
// (Skill_CheckUseCost 0x638F6C), and stun the user y seconds (the server's skill script).
var roars = []uint32{1311006}

// hpCost is the HP the client takes for the skill (Skill_CheckUseCost 0x638F69): its hpCon, or a roar's share of max
// HP. The client refuses the skill unless more HP than that is left.
func (a *BotActor) hpCost(skill uint32) int {
	d := a.skill(skill)
	if d == nil {
		return 0
	}
	if slices.Contains(roars, skill) {
		return int(a.b.MaxHP) * d.X / 100
	}
	return d.HPCon
}

// selfStun is how long the skill stuns its user.
func (a *BotActor) selfStun(skill uint32) time.Duration {
	if d := a.skill(skill); d != nil && slices.Contains(roars, skill) {
		return time.Duration(d.Y) * time.Second
	}
	return 0
}

// mpCost is the MP the client takes for the skill (Skill_CheckUseCost 0x638F48): its mpCon, times the amplifier's x for
// an amplified spell, none under Infinity, and Concentrate's percent off, rounded up.
func (a *BotActor) mpCost(skill uint32) int {
	d := a.skill(skill)
	if d == nil {
		return 0
	}
	cost := d.MPCon
	if amp := a.amplifier(); amp != nil && slices.Contains(amplifiedSpells, skill) {
		cost = cost * amp.X / 100
	}
	if infinity, _ := a.b.Buff(constant.BuffFlagInfinity); infinity != 0 {
		return 0
	}
	if cut, _ := a.b.Buff(constant.BuffFlagConcentrate); cut != 0 {
		cost = int(float64(100-int(cut))*float64(cost)*0.01 + 0.99)
	}
	return cost
}

// amplifier is the level data of the Element Amplification the bot learned, nil when it learned none.
func (a *BotActor) amplifier() *wz.SkillLevelData {
	for _, id := range spellAmplifiers {
		if amp := a.skill(uint32(id)); amp != nil {
			return amp
		}
	}
	return nil
}

// amplified is the percent the learned Element Amplification puts on the damage of every spell, its y (0x63A248 as
// ComputeMagicDamagePerHitRoll 0x656F22 asks it), 100 with none.
func (a *BotActor) amplified() float64 {
	if amp := a.amplifier(); amp != nil {
		return float64(amp.Y)
	}
	return 100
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
	if s.physicalMiss(mob) > a.rng.Float64()*100 {
		return 0
	}
	return int(s.physicalDamage(a, mob, pad, a.roll))
}

// physicalMiss is the chance in percent that a mob's physical hit misses the character (CalcMobPhysicalMiss
// 0x657F84).
func (s charStats) physicalMiss(mob *wz.Mob) float64 {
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
	return math.Min(math.Max(odds, lo), hi)
}

// physicalDamage is the damage of a physical hit that lands: the mob's PAD rolled and cut by the character's defense.
func (s charStats) physicalDamage(a *BotActor, mob *wz.Mob, pad int, roll func(lo, hi float64) float64) float64 {
	branch := s.class % 1000 / 100
	p := float64(min(max(pad, 0), 1999))
	raw := roll(0.8*p, 0.85*p) * p * 0.01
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
	return math.Max(raw-cut, 1)
}

// hardestHit is the HP and the MP the character loses on average to the mob's strongest blow that lands: its touch
// or any of its attacks, a magic one by its MAD. Magic Guard, which the bot keeps up, takes its share from MP instead
// (absorb_magic_guard in the game's skill script), so a guarding bot must keep that much MP as well.
func (s charStats) hardestHit(a *BotActor, mob *wz.Mob) (hp, mp float64) {
	d := s.physicalDamage(a, mob, mob.PADamage, mean)
	for _, at := range mob.Attacks {
		switch {
		case at.Magic:
			d = math.Max(d, s.magicDamage(mob, mean))
		case at.PADamage > 0:
			d = math.Max(d, s.physicalDamage(a, mob, at.PADamage, mean))
		}
	}
	for _, id := range []constant.SkillID{constant.SkillMagicGuard, constant.SkillMagicGuardCygnus} {
		if data := a.skill(uint32(id)); data != nil {
			mp = math.Floor(d * float64(data.X) / 100)
		}
	}
	return d - mp, mp
}

// danger is the HP and the MP the hardest blow takes of the mobs in the bot's map and of those of the ground it chose
// (strikers): it keeps above the ground's blow before it sets out there, as the ground may strike it as it enters,
// before it sees the mobs there. A map on the way strikes it as it walks through, where it sees them.
func (a *BotActor) danger() (hp, mp float64) {
	s := a.stats()
	seen := make(map[uint32]bool)
	meet := func(id uint32) {
		model := a.wz.Monsters[id]
		if model == nil || seen[id] {
			return
		}
		seen[id] = true
		h, m := s.hardestHit(a, model)
		hp, mp = max(hp, h), max(mp, m)
	}
	for _, mob := range a.b.Mobs {
		meet(mob.MobId)
	}
	for _, id := range a.strikers {
		meet(id)
	}
	return hp, mp
}

// spare is the MP the bot may spend on an attack or a teleport it chooses: what it has above the share of the hardest
// blow around that Magic Guard takes from MP (danger). A blow that finds less MP than that takes the rest from HP,
// and the bot's drink line keeps that share for the same reason.
func (a *BotActor) spare() int {
	_, keep := a.danger()
	return max(int(a.b.MP)-int(math.Ceil(keep)), 0)
}

// magicHit follows CalcMobMagicDamage: a dodge when a roll in [0.1, 1] of the avoid reaches the mob's accuracy
// (CalcMobMagicMiss 0x6580E0), then the mob's magic damage.
func (s charStats) magicHit(a *BotActor, mob *wz.Mob) int {
	e := float64(s.dodge(mob))
	if e > 0 && a.roll(0.1*e, e) >= float64(min(max(mob.ACC, 0), 999)) {
		return 0
	}
	return int(s.magicDamage(mob, a.roll))
}

// magicDamage is the mob's MAD cut by the character's magic defense and stats (CalcMobMagicDamage).
func (s charStats) magicDamage(mob *wz.Mob, roll func(lo, hi float64) float64) float64 {
	m := float64(min(max(mob.MADamage, 0), 1999))
	raw := roll(0.75*m, 0.8*m) * m * 0.01
	mdd := float64(min(max(s.mdd, 0), 1999))
	cut := 0.25
	if s.class%1000/100 == 2 {
		cut = 0.3
	}
	dmg := raw - (float64(s.luk)*0.2+float64(s.str)/7+float64(s.dex)/6+mdd)*cut
	return math.Max(dmg, 1)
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

// actionNames is the client's action table by index (Action_InitNames 0x483DF3). Some swings are in it more than
// once: a swing picks the first (Weapon_PickSwingAction 0x63A97F), a claw shoots with the second swingO1 to swingO3
// (Skill_ShootAction 0x63ABB5).
var actionNames = [...]string{
	"walk1", "walk2", "stand1", "stand2", "alert", "swingO1", "swingO2", "swingO3", "swingOF", "swingT1",
	"swingT2", "swingT3", "swingTF", "swingP1", "swingP2", "swingPF", "stabO1", "stabO2", "stabOF", "stabT1",
	"stabT2", "stabTF", "shoot1", "shoot2", "swingO1", "swingO2", "swingO3", "shootF", "swingO1", "swingO3",
	"stabO1", "heal", "proneStab", "prone", "fly", "jump", "ladder", "rope", "dead", "sit", "tired", "alert2",
	"alert3", "alert4", "alert5", "ladder2", "rope2", "shoot6", "magic1", "magic2", "magic3", "magic5",
	"burster1", "burster2", "savage", "avenger", "assaulter", "prone2", "assassination", "assassinationS", "rush",
	"rush2", "brandish1", "brandish2", "sanctuary", "meteor", "paralyze", "blizzard", "genesis", "ninjastorm",
	"blast", "holyshield", "showdown", "resurrection", "chainlightning", "smokeshell", "handgun", "somersault",
	"straight", "eburster", "backspin", "eorb", "screw", "doubleupper", "dragonstrike", "doublefire",
	"triplefire", "fake", "airstrike", "edrain", "octopus", "backstep", "shot", "recovery", "fireburner",
	"coolingeffect", "fist", "timeleap", "rapidfire", "homing", "ghostwalk", "ghoststand", "ghostjump",
	"ghostproneStab", "ghostfly", "ghostladder", "ghostrope", "ghostsit", "cannon", "torpedo", "darksight",
	"bamboo", "wave", "blade", "soulblow", "firestrike", "firecurtain", "stormbreath", "vampire", "shockwave",
	"demolition", "snatch", "magnumshot", "windshot",
}

// actionCodes is the index of each action name of a skill, the first where a name is in the table twice.
var actionCodes = func() map[string]uint8 {
	codes := make(map[string]uint8, len(actionNames))
	for i, name := range actionNames {
		if _, ok := codes[name]; !ok {
			codes[name] = uint8(i)
		}
	}
	return codes
}()

// shootActions are the actions the client fires a ranged weapon with (Action_IsShoot 0x448B69), by the names of
// the client's action table (Action_InitNames 0x483DF3).
var shootActions = map[string]bool{
	"shoot1": true, "shoot2": true, "shootF": true, "avenger": true, "handgun": true, "doublefire": true,
	"triplefire": true, "fake": true, "backstep": true, "shot": true, "rapidfire": true, "homing": true,
	"stormbreath": true, "magnumshot": true, "windshot": true,
}

// gunShots are the gun skills and actions the client figures as a shot though the action is not one (0x6548E4):
// Grenade, Aerial Strike and the Battleship's guns, and the actions of Flamethrower and Ice Splitter.
var (
	gunShots       = []constant.SkillID{constant.SkillGrenade, constant.SkillAerialStrike, constant.SkillBattleshipCannon, constant.SkillBattleshipTorpedo}
	gunShotActions = []string{"fireburner", "coolingeffect"}
)

// clawThrows are the claw skills the client figures as a throw though their action is not a shot (0x6548E4).
var clawThrows = []constant.SkillID{constant.SkillAssassinate, constant.SkillNinjaStorm, constant.SkillVampire, constant.SkillPoisonBomb}

// foe is a mob as an attack meets it: its model and the buffs the server showed on it, none on a mob the bot only
// pictures.
type foe struct {
	*wz.Mob
	buffs map[constant.MobBuffFlag]int16
}

// foe is mob oid as the bot's attacks meet it.
func (a *BotActor) foe(oid uint32) foe {
	return foe{a.wz.Monsters[a.b.Mobs[oid].MobId], a.b.MobBuffs[oid]}
}

// pdd is the mob's weapon defense with what Weapon Defense adds, at most 1999 (0x6548E4).
func (f foe) pdd() float64 {
	return float64(min(max(f.PDDamage+int(f.buffs[constant.MobBuffWdef]), 0), 1999))
}

// mdd is the mob's magic defense with what Magic Defense adds, at most 1999 (0x656F22).
func (f foe) mdd() float64 {
	return float64(min(max(f.MDDamage+int(f.buffs[constant.MobBuffMdef]), 0), 1999))
}

// kept is the percent of a landed weapon or magic hit that Weapon Defense Up or Magic Defense Up leaves, 100 with
// neither (the server's attack.physical and attack.magic).
func (f foe) kept(magic bool) float64 {
	guard := f.buffs[constant.MobBuffWeaponDefenseUp]
	if magic {
		guard = f.buffs[constant.MobBuffMagicDefenseUp]
	}
	if guard == 0 {
		return 100
	}
	return float64(guard)
}

// physical is one landed hit of a weapon attack (docs/analysis/client-damage §5), with roll drawing each random
// factor.
func (s charStats) physical(a *BotActor, mob foe, skill uint32, roll func(lo, hi float64) float64) float64 {
	// The client figures a sparing attack's hit as 1 before anything else (0x6548E4); the game's script sets the
	// damage it does.
	if slices.Contains(sparing, constant.SkillID(skill)) {
		return 1
	}
	data := a.skill(skill)
	gap := max(int(mob.Level)-s.level, 0)
	w := float64(min(max(s.pad, 0), 5000))
	q := (5*float64(s.mastery) + 10) * 0.009
	main := func(stat int) float64 { return roll(q*float64(stat), float64(stat)) }
	// A ranged weapon hits as a shot only when the client fires it: a skill it swings on its melee path does so by its
	// own action.
	action := ""
	if sk := a.wz.Skills[skill]; sk != nil && len(sk.Actions) > 0 {
		action = sk.Actions[0]
	}
	shot := a.needsProjectile(skill) || shootActions[action]
	// Flamethrower and Ice Splitter fire their capsule, whose attack stands in for the bullet's, and hit half as hard
	// with any other bullet (0x6548E4).
	half := false
	if group, ok := capsules[constant.SkillID(skill)]; ok {
		incPAD := func(itemID uint32) int {
			if c, ok := a.wz.Items[itemID].(*wz.Consume); ok {
				return int(c.ScrollIncPAD)
			}
			return 0
		}
		_, fired := a.projectile(s.weaponType, skill)
		_, bullet := a.projectile(s.weaponType, 0)
		w = min(max(w+float64(incPAD(fired)-incPAD(bullet)), 0), 5000)
		half = fired/1000 != group
	}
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
		switch id := constant.SkillID(skill); {
		case id == constant.SkillLuckySeven, id == constant.SkillTripleThrow, id == constant.SkillLuckySevenCygnus, id == constant.SkillTripleThrowCygnus:
			base = 5 * roll(0.5*float64(s.luk), float64(s.luk)) * w / 100
		case !shot && !slices.Contains(clawThrows, id):
			// A claw swung on its melee path hits as a punch (0x6548E4).
			base = (main(s.luk) + float64(s.str+s.dex)) * w / 150
		default:
			base = (3.6*main(s.luk) + float64(s.str+s.dex)) * w / 100
		}
	case 48:
		base = (4.8*main(s.str) + float64(s.dex)) * w / 100
	case 49:
		switch {
		case shot, slices.Contains(gunShots, constant.SkillID(skill)), slices.Contains(gunShotActions, action):
			base = (3.6*main(s.dex) + float64(s.str)) * w / 100
		case action == "somersault" || action == "straight":
			base = (1.8*main(s.dex) + float64(s.str)) * w / 100
		default:
			base = (main(s.dex) + float64(s.str)) * w / 200
		}
	default:
		base = 4.2 * main(s.str) * w / 100
	}
	if half {
		base /= 2
	}
	if gap > 0 {
		base = base * float64(100-gap) / 100
	}
	// The skill's own element, then the weapon's charge, go on before the mob's defense comes off (0x6548E4).
	base *= a.element(mob.Mob, skill, 1)
	base *= a.charge(mob.Mob)
	base -= roll(0.5, 0.6) * mob.pdd()
	captured := base
	if data != nil && data.Damage > 0 {
		base = base * float64(data.Damage) / 100
	}
	if c, ok := a.combo(); ok {
		sk := a.wz.Skills[skill]
		base = base * c.percent(c.orbs, sk != nil && sk.State() == wz.SkillStateCombo) / 100
	}
	// Assassinate strikes once more for each 3 s the character has hidden in Dark Sight, up to the skill's time
	// (0x656931).
	if sk := a.wz.Skills[skill]; sk != nil && sk.State() == wz.SkillStateDarkSight && data != nil {
		base *= float64(int(min(a.hidden(), data.Time).Seconds())/3 + 1)
	}
	// A crit adds its percent past 100 of the hit as it stood before the skill's damage (the server's
	// attack.physical). A roll crits on its chance, the lowest never, and a mean weighs a hit a crit when most do.
	if roll(0, 100) >= 100-s.critChance {
		base += captured * (s.critPercent - 100) / 100
	}
	if berserk := a.berserk(); berserk != nil && int(a.b.HP)*100/max(int(a.b.MaxHP), 1) <= berserk.X {
		base = base * float64(100+berserk.Damage) / 100
	}
	return math.Max(base*mob.kept(false)/100, 1)
}

// berserk is the Dark Knight's Berserk the bot learned, which adds its damage while HP is at most x percent; nil
// for any other bot.
func (a *BotActor) berserk() *wz.SkillLevelData {
	if a.b.Class != uint16(constant.ClassDarkKnight) {
		return nil
	}
	return a.skill(uint32(constant.SkillBerserk))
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

// summoned is one hit of a summon. One that is no spell does 2.5 times a roll of 70 to 100 percent of the owner's
// main stat, plus its second, at the summon's attack, cut by the level gap and the mob's defense as a weapon hit is
// (the server's attack.summon, as the client figures it).
func (a *BotActor) summoned(mob *wz.Mob, skill uint32, data *wz.SkillLevelData, roll func(lo, hi float64) float64) float64 {
	s := a.stats()
	if data.MAD > 0 {
		// A magic summon takes its owner's MAD up to 1999 and the spell base at the summon's mastery, at its mad
		// percent, with no spell constant; the mob's magic defense comes off as from a spell.
		m := float64(min(max(s.mad, 0), 1999))
		d := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*roll((5*float64(data.Mastery)+10)*0.009*m, m)
		d *= float64(data.MAD) / 100
		if sk := a.wz.Skills[skill]; sk != nil {
			d *= elementFactor(mob, sk.ElemAttr, 1)
		}
		d -= roll(0.5, 0.6) * float64(min(max(mob.MDDamage, 0), 1999))
		return math.Max(d, 1)
	}
	p, second := s.dex, s.str
	switch {
	case a.isClass(1), a.isClass(5):
		p, second = s.str, s.dex
	case a.isClass(4):
		p, second = s.luk, s.dex
	}
	d := (2.5*roll(0.7*float64(p), float64(p)) + float64(second)) * float64(data.PAD) / 100
	if sk := a.wz.Skills[skill]; sk != nil {
		d *= elementFactor(mob, sk.ElemAttr, 1)
	}
	if gap := max(int(mob.Level)-s.level, 0); gap > 0 {
		d = d * float64(100-gap) / 100
	}
	d -= roll(0.5, 0.6) * float64(min(max(mob.PDDamage, 0), 1999))
	return math.Max(d, 1)
}

// magic is one landed hit of an attack spell (docs/analysis/client-damage §6.1), with roll drawing each random factor.
func (s charStats) magic(a *BotActor, mob foe, skill uint32, roll func(lo, hi float64) float64) float64 {
	data := a.skill(skill)
	m := float64(min(max(s.mad, 0), 96830))
	q := (5*float64(data.Mastery) + 10) * 0.009
	x := roll(q*m, m)
	b := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*x
	return a.spelled(mob, skill, b*float64(data.MAD)*a.amplified()*magicConstant*magicConstant, roll)
}

// spelled is what a spell's hit d comes to on the mob (docs/analysis/client-damage §6.2): the skill's element at the
// strength Element Reset leaves it, less the mob's magic defense, then what Magic Defense Up keeps.
func (a *BotActor) spelled(mob foe, skill uint32, d float64, roll func(lo, hi float64) float64) float64 {
	reset, _ := a.b.Buff(constant.BuffFlagElementReset)
	d *= a.element(mob.Mob, skill, 1-float64(reset)*clientPercent)
	d -= roll(0.5, 0.6) * mob.mdd()
	return math.Max(d*mob.kept(true)/100, 1)
}

// ambushes are the skills the client casts on the mobs in their box rather than swings (Skill_UseOnMobs 0x7BCE88):
// the server puts Ninja Ambush on each, which takes (level+30)·damage·(STR+LUK)/2000 HP of it, at most 30000, every
// second of the skill's time and never its last 1 HP (the game's combat.apply_ninja_ambush_skill, MobPoisonTickTimer).
var ambushes = []constant.SkillID{constant.SkillNinjaAmbush, constant.SkillNinjaAmbush4221004}

// ambushed reports whether the skill is an ambush and mob oid already carries it: another cast adds nothing.
func (a *BotActor) ambushed(skill, oid uint32) bool {
	if !slices.Contains(ambushes, constant.SkillID(skill)) {
		return false
	}
	_, ok := a.b.MobBuffs[oid][constant.MobBuffNinjaAmbush]
	return ok
}

// sparing are the attacks the game's skill script cuts to leave a mob that is no boss 1 HP (script/skill/1221011.lua,
// Sanctuary): they never kill one, and another attack finishes it.
var sparing = []constant.SkillID{constant.SkillSanctuary}

// hpLeft is the least HP the mob may have left by the share the server last showed for it, at least 1.
func (a *BotActor) hpLeft(oid uint32, mob *wz.Mob) float64 {
	share, ok := a.b.MobHP[oid]
	if !ok {
		return math.Max(float64(mob.MaxHP), 1)
	}
	return math.Max(float64(mob.MaxHP)*float64(share)/100, 1)
}

// worth is the damage one swing of an attack does on average to a mob with hp left, the i-th of the n it hits, as
// far as that HP goes: the chance it lands times what it does then (blow). The exp comes with the kill, so a swing
// that kills is worth the mob's whole HP, and a wounded mob is finished before a whole one is started. A sparing
// attack takes all but 1 HP of a mob that is no boss and leaves the kill to the next swing, so it is credited half.
func (s charStats) worth(a *BotActor, mob foe, skill uint32, i, n int, hp float64) float64 {
	data := a.skill(skill)
	whole := math.Max(float64(mob.MaxHP), 1)
	if slices.Contains(ambushes, constant.SkillID(skill)) {
		if data == nil {
			return 0
		}
		tick := min((int(a.b.Skills[skill])+30)*data.Damage*(s.str+s.luk)/2000, 30000)
		return max(math.Min(float64(tick)*data.Time.Seconds(), hp-1), 0)
	}
	if slices.Contains(sparing, constant.SkillID(skill)) && !mob.Boss {
		lo, hi := s.physicalAim(mob.Mob)
		return landing(lo, hi, mob.Mob) * (hp - 1) / 2
	}
	land, dmg := s.blow(a, mob, skill, i, n)
	if dmg >= hp {
		dmg = whole
	}
	return land * dmg
}

// blow is the chance a swing of an attack lands on a mob, the i-th of the n it hits, and the damage it does then on
// average: its hits, each scaled for the target's place, and what the Shadow Partner repeats. Heal never misses and
// splits its damage over the n mobs.
func (s charStats) blow(a *BotActor, mob foe, skill uint32, i, n int) (float64, float64) {
	if skill == healSkill {
		return 1, s.heal(a, mob, n, mean)
	}
	data := a.skill(skill)
	hits := 1
	if data != nil {
		hits = data.Hits()
	}
	lo, hi := s.physicalAim(mob.Mob)
	var dmg float64
	magic := a.magicSkill(skill) && data != nil
	if magic {
		lo, hi = s.magicAim(mob.Mob)
		dmg = s.magic(a, mob, skill, mean)
	} else {
		dmg = s.physical(a, mob, skill, mean)
	}
	return landing(lo, hi, mob.Mob), dmg * a.targetFactor(skill, i) * float64(hits) * (1 + s.shadow(skill, magic)/100)
}

// shadow is the percent of each hit of an attack of the skill the Shadow Partner beside the character repeats: its
// x for a basic attack and its y for a skill, none for a spell or Showdown (the server's PhysicalValidator, as the
// client sends it).
func (s charStats) shadow(skill uint32, magic bool) float64 {
	if s.partner == nil || magic || skill == uint32(constant.SkillShowdown) {
		return 0
	}
	if skill == 0 {
		return float64(s.partner.X)
	}
	return float64(s.partner.Y)
}

// heal is the damage Heal does to an undead mob, split over the n targets it hit (docs/analysis/client-damage §6.3),
// with roll drawing each random factor.
func (s charStats) heal(a *BotActor, mob foe, n int, roll func(lo, hi float64) float64) float64 {
	data := a.skill(healSkill)
	m := float64(min(max(s.mad, 0), 96830))
	j := roll(0.2*float64(s.intl), 0.8*float64(s.intl))
	d := (1.5*j + float64(s.luk)) * (1 + 0.3*float64(n)) * float64(data.HP) / 100 * m * 0.005 / float64(n)
	return a.spelled(mob, healSkill, d*a.amplified()*magicConstant, roll)
}

// elementFactor is how a mob takes an element at the strength given, 1 for a full one: immune, strong, or weak,
// from its WZ elemAttr.
func elementFactor(mob *wz.Mob, element string, strength float64) float64 {
	if element == "" {
		return 1
	}
	switch mob.ElemResist[element] {
	case 1:
		return 0
	case 2:
		return 1 - 0.5*strength
	case 3:
		return 1 + 0.5*strength
	}
	return 1
}

// element is how the mob takes the element of a hit of the skill at the strength given, 1 for a full one (0x656D6B):
// Element Composition takes half of each of its two elements at full strength, Inferno and Blizzard theirs at their x
// percent.
func (a *BotActor) element(mob *wz.Mob, skill uint32, strength float64) float64 {
	switch constant.SkillID(skill) {
	case constant.SkillElementComposition:
		return (elementFactor(mob, "f", 1) + elementFactor(mob, "s", 1)) / 2
	case constant.SkillElementComposition2211006:
		return (elementFactor(mob, "i", 1) + elementFactor(mob, "l", 1)) / 2
	case constant.SkillInferno, constant.SkillBlizzard3211003:
		if data := a.skill(skill); data != nil {
			strength = float64(data.X) * clientPercent
		}
	}
	sk := a.wz.Skills[skill]
	if sk == nil {
		return 1
	}
	return elementFactor(mob, sk.ElemAttr, strength)
}

// charges are the element each weapon charge puts on a weapon hit.
var charges = map[constant.SkillID]string{
	constant.SkillFireChargeSword: "f", constant.SkillFireChargeBw: "f",
	constant.SkillIceChargeSword: "i", constant.SkillBlizzardChargeBw: "i",
	constant.SkillThunderChargeSword: "l", constant.SkillLightningChargeBw: "l", constant.SkillLightningCharge: "l",
	constant.SkillHolyChargeSword: "h", constant.SkillDivineChargeMace: "h", constant.SkillRadiantCharge: "h",
}

// charge is what the charge on the bot's weapon makes of a weapon hit on the mob: its damage percent, then its
// element at its z percent strength (the server's attack.physical); 1 with no charge.
func (a *BotActor) charge(mob *wz.Mob) float64 {
	for id, element := range charges {
		if _, ok := a.buffs[uint32(id)]; !ok {
			continue
		}
		data := a.skill(uint32(id))
		if data == nil {
			return 1
		}
		return float64(data.Damage) / 100 * elementFactor(mob, element, float64(data.Z)/100)
	}
	return 1
}
