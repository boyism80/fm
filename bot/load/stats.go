package load

import (
	"math"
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
	level int
	// line is what its job gives it and weapon the kind of the weapon it holds.
	line                   *jobLine
	weapon                 *weaponKind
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

// Passives whose x the client adds to accuracy and y to avoid (0x64ADD0).
var accuracyPassives = []uint32{3000000, 4000000, 5000000, 14000000, 15000000}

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
		level: int(b.Level), line: lineOf(int(b.Class)), weapon: bare,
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
			s.weapon = weaponOf(s.weaponType)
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
	if !soul || !s.weapon.free {
		_, thrownID := a.projectile(s.weaponType, 0)
		if c, ok := a.wz.Items[thrownID].(*wz.Consume); ok {
			s.pad += int(c.ScrollIncPAD)
		}
	}
	// Maple Warrior raises the stats the character has of its own, not those its equipment gives.
	if v, ok := b.Buff(constant.BuffFlagMapleWarrior); ok {
		s.str += int(b.Str) * int(v) / 100
		s.dex += int(b.Dex) * int(v) / 100
		s.intl += int(b.Int) * int(v) / 100
		s.luk += int(b.Luk) * int(v) / 100
	}
	s.mad += s.intl
	s.acc += int(s.line.accDex*float64(s.dex) + s.line.accLuk*float64(s.luk))
	s.eva += s.line.dodge(s.dex, s.luk)
	if v, ok := b.Buff(constant.BuffFlagWeaponAtk); ok {
		s.pad += int(v)
	}
	if v, ok := b.Buff(constant.BuffFlagMagicAtk); ok {
		s.mad += int(v)
	}
	// A full Energy Charge adds the PAD of its level for the time it stays full: a Viper's hits are a third harder then
	// (the user's tape, docs/bot-history.ko.md 2026-12-15).
	if v, ok := b.Buff(constant.BuffFlagEnergyCharge); ok && v >= 10000 {
		for _, id := range []constant.SkillID{constant.SkillEnergyCharge, constant.SkillEnergyChargeCygnus} {
			if d := a.skill(uint32(id)); d != nil {
				s.pad += d.PAD
			}
		}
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
	for _, flag := range []constant.BuffFlag{constant.BuffFlagBooster, constant.BuffFlagWindBooster} {
		if v, ok := b.Buff(flag); ok {
			s.attackSpeed += int(v)
		}
	}
	s.partner = a.shadowPartner()
	s.critPercent = 100
	for _, id := range s.weapon.criticals {
		if d := a.skill(id); d != nil {
			s.critChance, s.critPercent = float64(d.Prop), float64(d.Damage)
		}
	}
	// Sharp Eyes holds its chance in the high byte and its percent in the low one.
	if v, ok := b.Buff(constant.BuffFlagSharpEyes); ok {
		s.critChance += float64(v >> 8)
		s.critPercent += float64(v & 0xFF)
	}
	for _, id := range s.weapon.masteries {
		if d := a.skill(id); d != nil && d.Mastery > 0 {
			s.mastery = d.Mastery
			s.acc += d.X
		}
	}
	if d := a.skill(s.weapon.expert); d != nil && d.Mastery > 0 {
		s.mastery = d.Mastery
		s.pad += d.X
	}
	if d := a.skill(s.weapon.boost); d != nil {
		s.mastery += d.Mastery
	}
	for _, id := range accuracyPassives {
		if d := a.skill(id); d != nil {
			s.acc, s.eva = s.acc+d.X, s.eva+d.Y
		}
	}
	s.acc, s.eva = min(max(s.acc, 0), 999), min(max(s.eva, 0), 999)
	s.shootRange = s.weapon.reach
	for _, id := range s.weapon.longer {
		if d := a.skill(id); d != nil {
			s.shootRange += d.Range
		}
	}
	if d := a.skill(1000000); d != nil {
		s.hpRecovery = d.HP
	}
	s.mpRecovery = int(float64(a.b.Skills[2000000]) * float64(s.level) * 0.1)
	return s
}

// degree is the speed the client plays an attack with the skill at: the weapon's with the boosters, a quick one's own
// degrees off, from 2 to 10 (Attack_SpeedDegree 0x639B2F).
func (s charStats) degree(skill uint32) int {
	return min(max(s.attackSpeed-traitOf(skill).quick, 2), 10)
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
	return !sk.Projectile || a.ranged() || a.magicSkill(id)
}

// purse is the HP and the MP the bot may spend on attacks.
type purse struct{ hp, mp int }

// pays reports whether the purse holds the cost of an attack.
func (p purse) pays(cost purse) bool { return cost.hp <= p.hp && cost.mp <= p.mp }

// cost is the HP and MP the client takes for the skill.
func (a *BotActor) cost(skill uint32) purse {
	return purse{hp: a.hpCost(skill), mp: a.mpCost(skill)}
}

// swings reports whether the bot swings the skill now, with so much left to spend and in the air or not: the purse
// pays it, the client would use the skill and makes it in the air, and the bot has what the skill throws.
func (a *BotActor) swings(skill uint32, left purse, air bool) bool {
	if skill != 0 && (!left.pays(a.cost(skill)) || a.refusal(skill, left.mp) != "") {
		return false
	}
	if air && !a.airStrike(skill) {
		return false
	}
	return a.loaded(skill)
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
	if hp := int(a.b.HP); hp <= a.hpCost(skill) || traitOf(skill).roar && hp < int(a.b.MaxHP)/2 {
		return "NO_HP"
	}
	if a.b.Cooling(skill, a.now) {
		return "COOLING"
	}
	if traitOf(skill).shove != 0 && a.now.Before(a.shoves) {
		return "RUSHED"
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

// hpCost is the HP the client takes for the skill (Skill_CheckUseCost 0x638F69): its hpCon, or a roar's share of max
// HP. The client refuses the skill unless more HP than that is left.
func (a *BotActor) hpCost(skill uint32) int {
	d := a.skill(skill)
	if d == nil {
		return 0
	}
	if traitOf(skill).roar {
		return int(a.b.MaxHP) * d.X / 100
	}
	return d.HPCon
}

// attackTime is how long an attack with the skill on hits mobs keeps the character from the next, its action held for
// delay: the strike, the stun it puts on its user, and the cast that brings back the state it ends.
func (a *BotActor) attackTime(skill uint32, delay time.Duration, hits int) time.Duration {
	return strikeTime(skill, delay) + a.selfStun(skill) + a.recast(skill, hits)
}

// recast is how long the bot casts, on average, to get back the state an attack with the skill on hits mobs ends
// (trait.raised).
func (a *BotActor) recast(skill uint32, hits int) time.Duration {
	raised := traitOf(skill).raised
	if raised == 0 {
		return 0
	}
	ends := 1.0
	if d := a.skill(uint32(raised)); d != nil {
		ends = 1 - math.Pow(min(float64(d.X)/100, 1), float64(hits))
	}
	s := a.stats()
	for _, source := range a.wz.Skills[skill].State().Sources() {
		if a.b.Skills[source] > 0 {
			return time.Duration(ends * float64(a.meanDelay(source, s)))
		}
	}
	return 0
}

// selfStun is how long the skill stuns its user.
func (a *BotActor) selfStun(skill uint32) time.Duration {
	if d := a.skill(skill); d != nil && traitOf(skill).roar {
		return time.Duration(d.Y) * time.Second
	}
	return 0
}

// mpCost is the MP the client takes now for the skill (Skill_CheckUseCost 0x638F48): its mpWant, none under Infinity,
// and Concentrate's percent off, rounded up.
func (a *BotActor) mpCost(skill uint32) int {
	if a.free() {
		return 0
	}
	cost := a.mpWant(skill)
	if cut, _ := a.b.Buff(constant.BuffFlagConcentrate); cut != 0 {
		cost = int(float64(100-int(cut))*float64(cost)*0.01 + 0.99)
	}
	return cost
}

// free is whether Infinity is on: neither a skill nor Magic Guard's share of a blow takes MP then.
func (a *BotActor) free() bool {
	infinity, _ := a.b.Buff(constant.BuffFlagInfinity)
	return infinity != 0
}

// mpShare is the share of a hunt in which the bot spends MP: what its Infinity leaves, cast again whenever it may be.
func (a *BotActor) mpShare() float64 {
	d, _ := a.given(giftFree)
	if d == nil || d.Time <= 0 {
		return 1
	}
	uptime, _ := kept(d, 0)
	return 1 - uptime
}

// expUp is how many times its exp a kill brings the bot over a hunt, with the Holy Symbol it keeps up. Its drops grow no
// more with it: a forecast that left it out took the exp it brought for more kills, and so for more meso.
func (a *BotActor) expUp() float64 {
	d, _ := a.given(giftExp)
	if d == nil || d.Time <= 0 {
		return 1
	}
	uptime, _ := kept(d, 0)
	return 1 + float64(d.X)/100*uptime*a.crew.symbol()
}

// mpWant is the MP a skill wants with no buff on: its mpCon, times the amplifier's x for an amplified spell.
func (a *BotActor) mpWant(skill uint32) int {
	d := a.skill(skill)
	if d == nil {
		return 0
	}
	cost := d.MPCon
	if amp := a.amplifier(); amp != nil && traitOf(skill).amplified {
		cost = cost * amp.X / 100
	}
	return cost
}

// amplifier is the level data of the Element Amplification the bot learned, nil when it learned none.
func (a *BotActor) amplifier() *wz.SkillLevelData {
	d, _ := a.given(giftSpells)
	return d
}

// given is the level data of the skill the bot learned that gives the gift, with the skill; nil when it learned none.
func (a *BotActor) given(g gift) (*wz.SkillLevelData, uint32) {
	for _, id := range givers[g] {
		if d := a.skill(id); d != nil {
			return d, id
		}
	}
	return nil, 0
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

// dice are the rolls of a hit the bot makes.
func (a *BotActor) dice() roller {
	return roller{between: a.roll, chance: func(p float64) float64 {
		if a.rng.Float64() < p {
			return 1
		}
		return 0
	}}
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
	return int(s.physicalDamage(a, mob, pad, a.dice()))
}

// physicalMiss is the chance in percent that a mob's physical hit misses the character (CalcMobPhysicalMiss
// 0x657F84).
func (s charStats) physicalMiss(mob *wz.Mob) float64 {
	acc := float64(min(max(mob.ACC, 0), 999))
	odds := math.Inf(1)
	if acc > 0 {
		odds = float64(s.dodge(mob)) / (acc * 4.5) * 100
	}
	return math.Min(math.Max(odds, s.line.least), s.line.most)
}

// physicalDamage is the damage of a physical hit that lands: the mob's PAD rolled and cut by the character's defense.
func (s charStats) physicalDamage(a *BotActor, mob *wz.Mob, pad int, roll roller) float64 {
	p := float64(min(max(pad, 0), 1999))
	raw := roll.between(0.8*p, 0.85*p) * p * 0.01
	pdd := float64(min(max(s.pdd, 0), 1999))
	std := 0.0
	if s.line.standard < len(a.wz.StandardPDD) {
		std = float64(a.wz.StandardPDD[s.line.standard][min(s.level, 200)])
	}
	stat := s.line.guard(s)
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

// hardestHit is the HP and the MP the character loses to the mob's strongest blow that lands, at roll: its touch or
// any of its attacks, a magic one by its MAD, a touch less what Power Guard turns back. Magic Guard, which the bot
// keeps up, takes its share from MP instead (absorb_magic_guard in the game's skill script), so a guarding bot must
// keep that much MP as well.
func (s charStats) hardestHit(a *BotActor, mob *wz.Mob, roll roller) (hp, mp float64) {
	d := math.Floor(s.physicalDamage(a, mob, mob.PADamage, roll) * a.touchKept())
	for _, at := range mob.Attacks {
		switch {
		case at.Magic:
			d = math.Max(d, s.magicDamage(mob, roll))
		case at.PADamage > 0:
			d = math.Max(d, s.physicalDamage(a, mob, at.PADamage, roll))
		}
	}
	return a.guarded(d)
}

// touchKept is the share of a touch the character's HP still takes under its Power Guard: the server takes the
// guard's whole share off, uncapped, so a share of 100% or more (the Page's level 30 has x 2400) leaves none
// (reflect_via_power_guard).
func (a *BotActor) touchKept() float64 {
	for _, id := range []constant.SkillID{constant.SkillPowerGuard, constant.SkillPowerGuard1201007} {
		if data := a.skill(uint32(id)); data != nil {
			return max(1-float64(data.X)/100, 0)
		}
	}
	return 1
}

// guarded is what a blow of d damage takes of the character's HP, and of its MP where it has Magic Guard.
func (a *BotActor) guarded(d float64) (hp, mp float64) {
	for _, id := range []constant.SkillID{constant.SkillMagicGuard, constant.SkillMagicGuardCygnus} {
		if data := a.skill(uint32(id)); data != nil {
			mp = math.Floor(d * float64(data.X) / 100)
		}
	}
	return d - mp, mp
}

// hurt is what one way a mob strikes does to the character, its touch or one of its attacks, over the strikes that miss
// too: the chance that it lands, the HP and MP it takes on average and the mean square of that HP, and the chance that
// it kills the character at all its HP, which no potion helps.
type hurt struct{ lands, hp, mp, hp2, kills float64 }

// harm is what a mob does to the character: its touch, each of its attacks in their order, the most HP its hardest blow
// takes (top), and its Dispel, nil for one that has none.
type harm struct {
	touch   hurt
	attacks []hurt
	top     float64
	dispel  *wz.MobSkillLevelData
}

// harms tells the harm of a mob, the same each time while the character's stats are s.
func (s charStats) harms(a *BotActor) func(mob *wz.Mob) harm {
	known := make(map[*wz.Mob]harm)
	return func(mob *wz.Mob) harm {
		h, ok := known[mob]
		if !ok {
			h.touch = s.hurts(a, mob, nil)
			for i := range mob.Attacks {
				h.attacks = append(h.attacks, s.hurts(a, mob, &mob.Attacks[i]))
			}
			h.top, _ = s.hardestHit(a, mob, most)
			for _, slot := range mob.Skills {
				if slot.SkillID == mobSkillDispel {
					h.dispel = a.wz.MobSkills[slot.SkillID][slot.Level]
				}
			}
			known[mob] = h
		}
		return h
	}
}

// hurts is what the mob's attack, its touch for nil, does to the character as mobHit rolls it.
func (s charStats) hurts(a *BotActor, mob *wz.Mob, attack *wz.MobAttack) hurt {
	pad := mob.PADamage
	if attack != nil && attack.PADamage > 0 {
		pad = attack.PADamage
	}
	lands := 1 - s.physicalMiss(mob)/100
	// Power Guard, which the bot keeps up, takes its share off a touch (body.collide).
	kept := 1.0
	if attack == nil {
		kept = a.touchKept()
	}
	damage := func(roll roller) (hp, mp float64) {
		return a.guarded(math.Floor(s.physicalDamage(a, mob, pad, roll) * kept))
	}
	if attack != nil && attack.Magic {
		lands = 1 - s.magicMiss(mob)
		damage = func(roll roller) (hp, mp float64) { return a.guarded(s.magicDamage(mob, roll)) }
	}
	hp, mp := damage(mean)
	hardest, _ := damage(most)
	lightest, _ := damage(least)
	h := hurt{lands: lands, hp: lands * hp, mp: lands * mp, hp2: lands * (hp*hp + (hardest-lightest)*(hardest-lightest)/12)}
	switch full := float64(a.b.MaxHP); {
	case lightest >= full:
		h.kills = lands
	case hardest > full:
		h.kills = lands * (hardest - full) / (hardest - lightest)
	}
	return h
}

// danger is the most HP and MP the hardest blow takes of the mobs in the bot's map and of those of the ground it chose
// (strikers), at its highest roll: the bot keeps above it, and at its mean a Corsair stopped drinking at 2046 HP and
// a blow above the mean killed it (docs/bot-history.ko.md 2026-12-16). It keeps above the ground's
// blow before it sets out there, as the ground may strike it as it enters, before it sees the mobs there. A map on the
// way strikes it as it walks through, where it sees them.
func (a *BotActor) danger() (hp, mp float64) {
	s := a.stats()
	seen := make(map[uint32]bool)
	meet := func(id uint32) {
		model := a.wz.Monsters[id]
		if model == nil || seen[id] {
			return
		}
		seen[id] = true
		h, m := s.hardestHit(a, model, most)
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

// spare is what the bot may spend on an attack or a teleport it chooses: the HP and MP it has above what the hardest
// blow around takes of them (danger), so that blow after the attack does not kill it. A blow that finds less MP than
// the share Magic Guard takes from it takes the rest from HP. The bot's drink lines keep the same.
func (a *BotActor) spare() purse {
	hp, mp := a.danger()
	return purse{hp: max(int(a.b.HP)-int(math.Ceil(hp))-1, 0), mp: max(int(a.b.MP)-int(math.Ceil(mp)), 0)}
}

// magicMiss is the chance that a mob's magic hit misses the character (magicHit).
func (s charStats) magicMiss(mob *wz.Mob) float64 {
	e, acc := float64(s.dodge(mob)), float64(min(max(mob.ACC, 0), 999))
	if e <= 0 {
		return 0
	}
	return min(max((e-acc)/(0.9*e), 0), 1)
}

// magicHit follows CalcMobMagicDamage: a dodge when a roll in [0.1, 1] of the avoid reaches the mob's accuracy
// (CalcMobMagicMiss 0x6580E0), then the mob's magic damage.
func (s charStats) magicHit(a *BotActor, mob *wz.Mob) int {
	e := float64(s.dodge(mob))
	if e > 0 && a.roll(0.1*e, e) >= float64(min(max(mob.ACC, 0), 999)) {
		return 0
	}
	return int(s.magicDamage(mob, a.dice()))
}

// magicDamage is the mob's MAD cut by the character's magic defense and stats (CalcMobMagicDamage).
func (s charStats) magicDamage(mob *wz.Mob, roll roller) float64 {
	m := float64(min(max(mob.MADamage, 0), 1999))
	raw := roll.between(0.75*m, 0.8*m) * m * 0.01
	mdd := float64(min(max(s.mdd, 0), 1999))
	dmg := raw - (float64(s.luk)*0.2+float64(s.str)/7+float64(s.dex)/6+mdd)*s.line.ward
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

// roller is how a hit takes its random parts: between is a draw from lo to hi, and chance what an event of chance p
// (0 to 1) counts for. A hit rolls them (BotActor.dice), and the brain weighs one by its mean, its most or its least.
type roller struct {
	between func(lo, hi float64) float64
	chance  func(p float64) float64
}

// mean stands for the rolls when the brain weighs what an attack does on average: an event counts by its chance.
var mean = roller{
	between: func(lo, hi float64) float64 { return (lo + hi) / 2 },
	chance:  func(p float64) float64 { return p },
}

// most stands for the rolls when the brain weighs the most an attack does.
var most = roller{
	between: func(_, hi float64) float64 { return hi },
	chance:  func(p float64) float64 { return min(math.Ceil(p), 1) },
}

// least stands for the rolls when the brain weighs the least an attack does.
var least = roller{
	between: func(lo, _ float64) float64 { return lo },
	chance:  func(p float64) float64 { return max(math.Floor(p), 0) },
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
func (s charStats) physical(a *BotActor, mob foe, skill uint32, roll roller) float64 {
	// The client figures a sparing attack's hit as 1 before anything else (0x6548E4); the game's script sets the
	// damage it does.
	if traitOf(skill).sparing {
		return 1
	}
	data := a.skill(skill)
	gap := max(int(mob.Level)-s.level, 0)
	w := float64(min(max(s.pad, 0), 5000))
	q := (5*float64(s.mastery) + 10) * 0.009
	main := func(stat int) float64 { return roll.between(q*float64(stat), float64(stat)) }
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
	if group := traitOf(skill).capsule; group != 0 {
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
	base := a.formula(s, skill, shot, action, a.swinging(skill, s, roll)).figure(s, w, main)
	if traitOf(skill).lucky {
		base = 5 * roll.between(0.5*float64(s.luk), float64(s.luk)) * w / 100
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
	base -= roll.between(0.5, 0.6) * mob.pdd()
	captured := base
	if percent := a.percent(skill, data); percent > 0 {
		base = base * percent / 100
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
	// attack.physical).
	base += roll.chance(min(max(s.critChance, 0), 100)/100) * captured * (s.critPercent - 100) / 100
	if berserk := a.berserk(); berserk != nil && int(a.b.HP)*100/max(int(a.b.MaxHP), 1) <= berserk.X {
		base = base * float64(100+berserk.Damage) / 100
	}
	return math.Max(base*mob.kept(false)/100, 1)
}

// formula is how the client figures a hit of the skill with the weapon the character holds, a shot or a swing
// (0x6548E4). swing tells a melee action the client counts a swing (swinging).
func (a *BotActor) formula(s charStats, skill uint32, shot bool, action string, swing bool) formula {
	k := s.weapon
	t := traitOf(skill)
	switch {
	case !k.shoots():
		if f, ok := k.apt[s.line.main]; ok {
			return f
		}
		if t.roar && k.roared != nil {
			return *k.roared
		}
		if swing && k.swinging != nil {
			return *k.swinging
		}
		return k.hit
	case t.knockBack:
		return aimed(3.4, 150)
	case shot || t.shot:
		return k.hit
	}
	if f, ok := k.moves[action]; ok {
		return f
	}
	return k.swung
}

// swinging reports whether the client counts the attack's action a swing (0x65567D): the share of its actions that
// are swingO1 to swingPF, of which the client plays one at random (attackActions), or for a Rush three times in five
// (0x65513E), each drawn by roll; a mean counts it a swing where most are.
func (a *BotActor) swinging(skill uint32, s charStats, roll roller) bool {
	if traitOf(skill).shove == shoveRush {
		return roll.between(0, 5) < 3
	}
	actions := a.attackActions(skill, s)
	swings := 0
	for _, action := range actions {
		if action >= actionCodes["swingO1"] && action <= actionCodes["swingPF"] {
			swings++
		}
	}
	return roll.between(0, float64(len(actions))) < float64(swings)
}

// percent is the damage percent of the skill with data, or of the skill that raises it, 0 for one that has none.
func (a *BotActor) percent(skill uint32, data *wz.SkillLevelData) float64 {
	if data == nil {
		return 0
	}
	if raised := a.skill(uint32(traitOf(skill).raised)); raised != nil {
		data = raised
	}
	return float64(data.Damage)
}

// berserk is the Berserk the bot learned, which adds its damage while HP is at most x percent; nil with none.
func (a *BotActor) berserk() *wz.SkillLevelData {
	d, _ := a.given(giftRage)
	return d
}

// targetFactor is what the client multiplies each rolled hit on the i-th target of an attack by. Arrow Bomb's first
// target takes half and the rest its x percent.
func (a *BotActor) targetFactor(skill uint32, i int) float64 {
	t := traitOf(skill)
	switch {
	case t.burst && i == 0:
		return .5
	case t.burst:
		return float64(a.skill(skill).X) / 100
	case t.targets == nil:
		return 1
	case i >= len(t.targets):
		return 0
	}
	return t.targets[i]
}

// scale multiplies the rolled hits on the i-th target of an attack the way the client does after rolling them, and
// reports whether the attack ends at this target: an Arrow Bomb whose first hit on its first target missed bursts on
// nothing, so the client sends that target alone (UserLocal_TryShootAttack 0x7AB2DF).
func (a *BotActor) scale(skill uint32, i int, damages []dto.DamagePair) bool {
	stop := traitOf(skill).burst && i == 0 && damages[0].Damage == 0
	f := a.targetFactor(skill, i)
	for j := range damages {
		damages[j].Damage = uint32(float64(damages[j].Damage) * f)
	}
	return stop
}

// summoned is one hit of a summon. One that is no spell does 2.5 times a roll of 70 to 100 percent of the owner's
// main stat, plus its second, at the summon's attack, cut by the level gap and the mob's defense as a weapon hit is
// (the server's attack.summon, as the client figures it).
func (a *BotActor) summoned(mob *wz.Mob, skill uint32, data *wz.SkillLevelData, roll roller) float64 {
	s := a.stats()
	if data.MAD > 0 {
		// A magic summon takes its owner's MAD up to 1999 and the spell base at the summon's mastery, at its mad
		// percent, with no spell constant; the mob's magic defense comes off as from a spell.
		m := float64(min(max(s.mad, 0), 1999))
		d := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*roll.between((5*float64(data.Mastery)+10)*0.009*m, m)
		d *= float64(data.MAD) / 100
		if sk := a.wz.Skills[skill]; sk != nil {
			d *= elementFactor(mob, sk.ElemAttr, 1)
		}
		d -= roll.between(0.5, 0.6) * float64(min(max(mob.MDDamage, 0), 1999))
		return math.Max(d, 1)
	}
	p, second := s.stat(s.line.calls[0]), s.stat(s.line.calls[1])
	d := (2.5*roll.between(0.7*float64(p), float64(p)) + float64(second)) * float64(data.PAD) / 100
	if sk := a.wz.Skills[skill]; sk != nil {
		d *= elementFactor(mob, sk.ElemAttr, 1)
	}
	if gap := max(int(mob.Level)-s.level, 0); gap > 0 {
		d = d * float64(100-gap) / 100
	}
	d -= roll.between(0.5, 0.6) * float64(min(max(mob.PDDamage, 0), 1999))
	return math.Max(d, 1)
}

// magic is one landed hit of an attack spell (docs/analysis/client-damage §6.1), with roll drawing each random factor.
func (s charStats) magic(a *BotActor, mob foe, skill uint32, roll roller) float64 {
	data := a.skill(skill)
	m := float64(min(max(s.mad, 0), 96830))
	q := (5*float64(data.Mastery) + 10) * 0.009
	x := roll.between(q*m, m)
	b := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*x
	return a.spelled(mob, skill, b*float64(data.MAD)*a.amplified()*magicConstant*magicConstant, roll)
}

// spelled is what a spell's hit d comes to on the mob (docs/analysis/client-damage §6.2): the skill's element at the
// strength Element Reset leaves it, less the mob's magic defense, then what Magic Defense Up keeps.
func (a *BotActor) spelled(mob foe, skill uint32, d float64, roll roller) float64 {
	reset, _ := a.b.Buff(constant.BuffFlagElementReset)
	d *= a.element(mob.Mob, skill, 1-float64(reset)*clientPercent)
	d -= roll.between(0.5, 0.6) * mob.mdd()
	return math.Max(d*mob.kept(true)/100, 1)
}

// ambushed reports whether the skill is an ambush and mob oid already carries it: another cast adds nothing.
func (a *BotActor) ambushed(skill, oid uint32) bool {
	if !traitOf(skill).ambush {
		return false
	}
	_, ok := a.b.MobBuffs[oid][constant.MobBuffNinjaAmbush]
	return ok
}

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
// attack takes all but 1 HP of a mob that is no boss and leaves the kill to another attack.
func (s charStats) worth(a *BotActor, mob foe, skill uint32, i, n int, hp float64) float64 {
	data := a.skill(skill)
	whole := math.Max(float64(mob.MaxHP), 1)
	if traitOf(skill).ambush {
		if data == nil {
			return 0
		}
		tick := min((int(a.b.Skills[skill])+30)*data.Damage*(s.str+s.luk)/2000, 30000)
		return max(math.Min(float64(tick)*data.Time.Seconds(), hp-1), 0)
	}
	if traitOf(skill).sparing && !mob.Boss {
		lo, hi := s.physicalAim(mob.Mob)
		return landing(lo, hi, mob.Mob) * (hp - 1)
	}
	land, dmg := s.blow(a, mob, skill, i, n, mean)
	if dmg >= hp {
		dmg = whole
	}
	return land * dmg
}

// strikes is how many swings of an attack kill a whole mob on average, the i-th of the n each hits; 0 for an attack that
// takes nothing of it. It is the sum over the swings before of the chance that they left the mob alive: the first by
// what its least and most do, as a blow whose least is the mob's HP kills in one, and more by how their sum spreads.
func (s charStats) strikes(a *BotActor, mob foe, skill uint32, i, n int) float64 {
	hp := math.Max(float64(mob.MaxHP), 1)
	dmg := s.worth(a, mob, skill, i, n, math.Inf(1))
	if dmg <= 0 {
		return 0
	}
	if t := traitOf(skill); t.ambush || t.sparing {
		return math.Max(hp/dmg+0.5, 1)
	}
	land, middle := s.blow(a, mob, skill, i, n, mean)
	_, top := s.blow(a, mob, skill, i, n, most)
	hits := 1
	if data := a.skill(skill); data != nil {
		hits = max(data.Hits(), 1)
	}
	half := math.Max((top-middle)/math.Sqrt(float64(hits)), 1e-6)
	spread := land*(half*half/3+middle*middle) - dmg*dmg
	if hp/dmg > 8 {
		return hp/dmg + (1+spread/(dmg*dmg))/2
	}
	sum := 2 - land*min(max((middle+half-hp)/(2*half), 0), 1)
	for k := 2.0; k < 100; k++ {
		alive := 0.5 * math.Erfc((k*dmg-hp)/math.Sqrt(2*k*math.Max(spread, 1e-9)))
		if sum += alive; k*dmg > hp && alive < 1e-3 {
			break
		}
	}
	return sum
}

// blow is the chance a swing of an attack lands on a mob, the i-th of the n it hits, and the damage it does then at
// what roll draws of each random factor: its hits, each scaled for the target's place, and what the Shadow Partner repeats. Heal never misses and
// splits its damage over the n mobs.
func (s charStats) blow(a *BotActor, mob foe, skill uint32, i, n int, roll roller) (float64, float64) {
	if skill == healSkill {
		return 1, s.heal(a, mob, n, roll)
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
		dmg = s.magic(a, mob, skill, roll)
	} else {
		dmg = s.physical(a, mob, skill, roll)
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
func (s charStats) heal(a *BotActor, mob foe, n int, roll roller) float64 {
	data := a.skill(healSkill)
	m := float64(min(max(s.mad, 0), 96830))
	j := roll.between(0.2*float64(s.intl), 0.8*float64(s.intl))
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
	t := traitOf(skill)
	if t.elements != nil {
		return (elementFactor(mob, t.elements[0], 1) + elementFactor(mob, t.elements[1], 1)) / 2
	}
	if data := a.skill(skill); t.partial && data != nil {
		strength = float64(data.X) * clientPercent
	}
	sk := a.wz.Skills[skill]
	if sk == nil {
		return 1
	}
	return elementFactor(mob, sk.ElemAttr, strength)
}

// chargeWorth is what the charge skill does to a hit on the mobs of the ground the bot hunts on, on the mean: its
// damage percent by how each takes its element (charge); 0 for a skill that is no charge. With no ground claimed it
// weighs the mobs that spawn on the bot's map, so a charge cast in town or on the way fits the mobs it goes to.
func (a *BotActor) chargeWorth(skill uint32) float64 {
	element, data := traitOf(skill).charge, a.skill(skill)
	if element == "" || data == nil {
		return 0
	}
	mobs := a.strikers
	if len(mobs) == 0 {
		if m := a.wz.Maps[a.b.Map]; m != nil {
			for _, spawn := range m.MobSpawns {
				mobs = append(mobs, spawn.ID)
			}
		}
	}
	worth, n := 0.0, 0
	for _, id := range mobs {
		if mob := a.wz.Monsters[id]; mob != nil {
			worth += elementFactor(mob, element, float64(data.Z)/100)
			n++
		}
	}
	if n == 0 {
		return float64(data.Damage) / 100
	}
	return float64(data.Damage) / 100 * worth / float64(n)
}

// charge is what the charge on the bot's weapon makes of a weapon hit on the mob: its damage percent, then its
// element at its z percent strength (the server's attack.physical); 1 with no charge.
func (a *BotActor) charge(mob *wz.Mob) float64 {
	for id := range a.buffs {
		element := traitOf(id).charge
		if element == "" {
			continue
		}
		data := a.skill(id)
		if data == nil {
			return 1
		}
		return float64(data.Damage) / 100 * elementFactor(mob, element, float64(data.Z)/100)
	}
	return 1
}

// attackFlag is the buff that raises the attack the bot's weapon hits with: magic attack for one spells are cast with.
func (a *BotActor) attackFlag() constant.BuffFlag {
	if a.stats().weapon.casts {
		return constant.BuffFlagMagicAtk
	}
	return constant.BuffFlagWeaponAtk
}

// boost is the attack potion item adds to the bot's hits and for how long: none where it raises another attack, or
// where a lasting skill the bot learned sets the same stat, which the bot keeps up (skills.BUFFS) and a potion would
// only take the place of, as the server keeps one value a stat.
func (a *BotActor) boost(item uint32) (int, time.Duration) {
	c, ok := a.wz.Items[item].(*wz.Consume)
	if !ok || c.BuffDuration <= 0 {
		return 0, 0
	}
	flag := a.attackFlag()
	value := c.BuffValues[flag]
	if value <= 0 {
		return 0, 0
	}
	for id := range a.b.Skills {
		if d := a.skill(id); d != nil && d.Time > 0 && d.StatBuffs()[flag] != 0 {
			return 0, 0
		}
	}
	return int(value), c.BuffDuration
}

// drunk is the attack a potion the bot drank adds now, the server's value of the stat while a potion's buff is on.
func (a *BotActor) drunk() int {
	flag := a.attackFlag()
	for id := range a.buffs {
		if c, ok := a.wz.Items[id].(*wz.Consume); ok && c.BuffValues[flag] != 0 {
			v, _ := a.b.Buff(flag)
			return int(v)
		}
	}
	return 0
}
