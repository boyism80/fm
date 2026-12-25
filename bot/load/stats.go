package load

import (
	"math"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
)

const magicConstant = 0.011672973633297692

const clientPercent = 0.009999999776482582

type charStats struct {
	level                   int
	line                    *jobLine
	weapon                  *weaponKind
	str, dex, intl, luk     int
	pad, mad, pdd, acc      int
	mdd, eva                int
	weaponID                uint32
	weaponType              int
	weaponAttack            int
	attackSpeed             int
	mastery                 int
	hpRecovery, mpRecovery  int
	shootRange              int
	critChance, critPercent float64
	partner                 *wz.SkillLevelData
}

var accuracyPassives = []uint32{3000000, 4000000, 5000000, 14000000, 15000000}

func (a *BotActor) stats() charStats {
	if a.measured == nil {
		s := a.measure()
		a.measured = &s
	}
	return *a.measured
}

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
	_, soul := b.Buff(constant.BuffFlagSoulArrow)
	if !soul || !s.weapon.free {
		_, thrownID := a.projectile(s.weaponType, 0)
		if c, ok := a.wz.Items[thrownID].(*wz.Consume); ok {
			s.pad += int(c.ScrollIncPAD)
		}
	}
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

func (s charStats) degree(skill uint32) int {
	return min(max(s.attackSpeed-traitOf(skill).quick, 2), 10)
}

func (a *BotActor) strikes(id uint32) bool {
	sk := a.wz.Skills[id]
	if sk == nil || !sk.Attack || sk.Meso || sk.SummonMobCount > 0 || !sk.FitsWeapon(a.stats().weaponType) {
		return false
	}
	return !sk.Projectile || a.ranged() || a.magicSkill(id)
}

type purse struct{ hp, mp int }

func (p purse) pays(cost purse) bool { return cost.hp <= p.hp && cost.mp <= p.mp }

func (a *BotActor) cost(skill uint32) purse {
	return purse{hp: a.hpCost(skill), mp: a.mpCost(skill)}
}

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

func (a *BotActor) mobCount(skill uint32) int {
	if d := a.skill(skill); d != nil && d.MobCount > 0 {
		return d.MobCount
	}
	return 1
}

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

func (a *BotActor) attackTime(skill uint32, delay time.Duration, hits int) time.Duration {
	return strikeTime(skill, delay) + a.selfStun(skill) + a.recast(skill, hits)
}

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

func (a *BotActor) selfStun(skill uint32) time.Duration {
	if d := a.skill(skill); d != nil && traitOf(skill).roar {
		return time.Duration(d.Y) * time.Second
	}
	return 0
}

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

func (a *BotActor) free() bool {
	infinity, _ := a.b.Buff(constant.BuffFlagInfinity)
	return infinity != 0
}

func (a *BotActor) mpShare() float64 {
	d, _ := a.given(giftFree)
	if d == nil || d.Time <= 0 {
		return 1
	}
	uptime, _ := kept(d, 0)
	return 1 - uptime
}

func (a *BotActor) expUp() float64 {
	d, _ := a.given(giftExp)
	if d == nil || d.Time <= 0 {
		return 1
	}
	uptime, _ := kept(d, 0)
	return 1 + float64(d.X)/100*uptime*a.crew.symbol()
}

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

func (a *BotActor) amplifier() *wz.SkillLevelData {
	d, _ := a.given(giftSpells)
	return d
}

func (a *BotActor) given(g gift) (*wz.SkillLevelData, uint32) {
	for _, id := range givers[g] {
		if d := a.skill(id); d != nil {
			return d, id
		}
	}
	return nil, 0
}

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

func (a *BotActor) dice() roller {
	return roller{between: a.roll, chance: func(p float64) float64 {
		if a.rng.Float64() < p {
			return 1
		}
		return 0
	}}
}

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

func (s charStats) dodge(mob *wz.Mob) int {
	e := s.eva
	if gap := int(mob.Level) - s.level; gap > 0 {
		e = max(e-gap/2, 0)
	}
	return e
}

func (s charStats) physicalHit(a *BotActor, mob *wz.Mob, pad int) int {
	if s.physicalMiss(mob) > a.rng.Float64()*100 {
		return 0
	}
	return int(s.physicalDamage(a, mob, pad, a.dice()))
}

func (s charStats) physicalMiss(mob *wz.Mob) float64 {
	acc := float64(min(max(mob.ACC, 0), 999))
	odds := math.Inf(1)
	if acc > 0 {
		odds = float64(s.dodge(mob)) / (acc * 4.5) * 100
	}
	return math.Min(math.Max(odds, s.line.least), s.line.most)
}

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

func (a *BotActor) touchKept() float64 {
	for _, id := range []constant.SkillID{constant.SkillPowerGuard, constant.SkillPowerGuard1201007} {
		if data := a.skill(uint32(id)); data != nil {
			return max(1-float64(data.X)/100, 0)
		}
	}
	return 1
}

func (a *BotActor) guarded(d float64) (hp, mp float64) {
	for _, id := range []constant.SkillID{constant.SkillMagicGuard, constant.SkillMagicGuardCygnus} {
		if data := a.skill(uint32(id)); data != nil {
			mp = math.Floor(d * float64(data.X) / 100)
		}
	}
	return d - mp, mp
}

type hurt struct{ lands, hp, mp, hp2, kills float64 }

type harm struct {
	touch   hurt
	attacks []hurt
	top     float64
	dispel  *wz.MobSkillLevelData
}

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

func (s charStats) hurts(a *BotActor, mob *wz.Mob, attack *wz.MobAttack) hurt {
	pad := mob.PADamage
	if attack != nil && attack.PADamage > 0 {
		pad = attack.PADamage
	}
	lands := 1 - s.physicalMiss(mob)/100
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

func (a *BotActor) spare() purse {
	hp, mp := a.danger()
	return purse{hp: max(int(a.b.HP)-int(math.Ceil(hp))-1, 0), mp: max(int(a.b.MP)-int(math.Ceil(mp)), 0)}
}

func (s charStats) magicMiss(mob *wz.Mob) float64 {
	e, acc := float64(s.dodge(mob)), float64(min(max(mob.ACC, 0), 999))
	if e <= 0 {
		return 0
	}
	return min(max((e-acc)/(0.9*e), 0), 1)
}

func (s charStats) magicHit(a *BotActor, mob *wz.Mob) int {
	e := float64(s.dodge(mob))
	if e > 0 && a.roll(0.1*e, e) >= float64(min(max(mob.ACC, 0), 999)) {
		return 0
	}
	return int(s.magicDamage(mob, a.dice()))
}

func (s charStats) magicDamage(mob *wz.Mob, roll roller) float64 {
	m := float64(min(max(mob.MADamage, 0), 1999))
	raw := roll.between(0.75*m, 0.8*m) * m * 0.01
	mdd := float64(min(max(s.mdd, 0), 1999))
	dmg := raw - (float64(s.luk)*0.2+float64(s.str)/7+float64(s.dex)/6+mdd)*s.line.ward
	return math.Max(dmg, 1)
}

func (s charStats) physicalAim(mob *wz.Mob) (lo, hi float64) {
	gap := max(int(mob.Level)-s.level, 0)
	h := 100 * float64(s.acc) / float64(255+10*gap)
	return 0.7 * h, 1.3 * h
}

func (s charStats) magicAim(mob *wz.Mob) (lo, hi float64) {
	gap := max(int(mob.Level)-s.level, 0)
	acc := 5 * (s.intl/10 + s.luk/10)
	h := 100 * float64(acc) / float64(255+10*gap)
	return 0.5 * h, 1.2 * h
}

func avoid(mob *wz.Mob) float64 {
	return float64(min(max(mob.EVA, 0), 999))
}

func landing(lo, hi float64, mob *wz.Mob) float64 {
	if hi <= lo {
		if lo >= avoid(mob) {
			return 1
		}
		return 0
	}
	return min(max((hi-avoid(mob))/(hi-lo), 0), 1)
}

type roller struct {
	between func(lo, hi float64) float64
	chance  func(p float64) float64
}

var mean = roller{
	between: func(lo, hi float64) float64 { return (lo + hi) / 2 },
	chance:  func(p float64) float64 { return p },
}

var most = roller{
	between: func(_, hi float64) float64 { return hi },
	chance:  func(p float64) float64 { return min(math.Ceil(p), 1) },
}

var least = roller{
	between: func(lo, _ float64) float64 { return lo },
	chance:  func(p float64) float64 { return max(math.Floor(p), 0) },
}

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

var actionCodes = func() map[string]uint8 {
	codes := make(map[string]uint8, len(actionNames))
	for i, name := range actionNames {
		if _, ok := codes[name]; !ok {
			codes[name] = uint8(i)
		}
	}
	return codes
}()

var shootActions = map[string]bool{
	"shoot1": true, "shoot2": true, "shootF": true, "avenger": true, "handgun": true, "doublefire": true,
	"triplefire": true, "fake": true, "backstep": true, "shot": true, "rapidfire": true, "homing": true,
	"stormbreath": true, "magnumshot": true, "windshot": true,
}

type foe struct {
	*wz.Mob
	buffs map[constant.MobBuffFlag]int16
}

func (a *BotActor) foe(oid uint32) foe {
	return foe{a.wz.Monsters[a.b.Mobs[oid].MobId], a.b.MobBuffs[oid]}
}

func (f foe) pdd() float64 {
	return float64(min(max(f.PDDamage+int(f.buffs[constant.MobBuffWdef]), 0), 1999))
}

func (f foe) mdd() float64 {
	return float64(min(max(f.MDDamage+int(f.buffs[constant.MobBuffMdef]), 0), 1999))
}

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
	action := ""
	if sk := a.wz.Skills[skill]; sk != nil && len(sk.Actions) > 0 {
		action = sk.Actions[0]
	}
	shot := a.needsProjectile(skill) || shootActions[action]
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
	base += roll.chance(min(max(s.critChance, 0), 100)/100) * captured * (s.critPercent - 100) / 100
	if berserk := a.berserk(); berserk != nil && int(a.b.HP)*100/max(int(a.b.MaxHP), 1) <= berserk.X {
		base = base * float64(100+berserk.Damage) / 100
	}
	return math.Max(base*mob.kept(false)/100, 1)
}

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

func (a *BotActor) percent(skill uint32, data *wz.SkillLevelData) float64 {
	if data == nil {
		return 0
	}
	if raised := a.skill(uint32(traitOf(skill).raised)); raised != nil {
		data = raised
	}
	return float64(data.Damage)
}

func (a *BotActor) berserk() *wz.SkillLevelData {
	d, _ := a.given(giftRage)
	return d
}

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

func (a *BotActor) scale(skill uint32, i int, damages []dto.DamagePair) bool {
	stop := traitOf(skill).burst && i == 0 && damages[0].Damage == 0
	f := a.targetFactor(skill, i)
	for j := range damages {
		damages[j].Damage = uint32(float64(damages[j].Damage) * f)
	}
	return stop
}

func (a *BotActor) summoned(mob *wz.Mob, skill uint32, data *wz.SkillLevelData, roll roller) float64 {
	s := a.stats()
	if data.MAD > 0 {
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

func (s charStats) magic(a *BotActor, mob foe, skill uint32, roll roller) float64 {
	data := a.skill(skill)
	m := float64(min(max(s.mad, 0), 96830))
	q := (5*float64(data.Mastery) + 10) * 0.009
	x := roll.between(q*m, m)
	b := math.Pow(0.058*m, 2) + 0.5*float64(s.intl) + 3.3*x
	return a.spelled(mob, skill, b*float64(data.MAD)*a.amplified()*magicConstant*magicConstant, roll)
}

func (a *BotActor) spelled(mob foe, skill uint32, d float64, roll roller) float64 {
	reset, _ := a.b.Buff(constant.BuffFlagElementReset)
	d *= a.element(mob.Mob, skill, 1-float64(reset)*clientPercent)
	d -= roll.between(0.5, 0.6) * mob.mdd()
	return math.Max(d*mob.kept(true)/100, 1)
}

func (a *BotActor) ambushed(skill, oid uint32) bool {
	if !traitOf(skill).ambush {
		return false
	}
	_, ok := a.b.MobBuffs[oid][constant.MobBuffNinjaAmbush]
	return ok
}

func (a *BotActor) hpLeft(oid uint32, mob *wz.Mob) float64 {
	share, ok := a.b.MobHP[oid]
	if !ok {
		return math.Max(float64(mob.MaxHP), 1)
	}
	return math.Max(float64(mob.MaxHP)*float64(share)/100, 1)
}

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

func (s charStats) shadow(skill uint32, magic bool) float64 {
	if s.partner == nil || magic || skill == uint32(constant.SkillShowdown) {
		return 0
	}
	if skill == 0 {
		return float64(s.partner.X)
	}
	return float64(s.partner.Y)
}

func (s charStats) heal(a *BotActor, mob foe, n int, roll roller) float64 {
	data := a.skill(healSkill)
	m := float64(min(max(s.mad, 0), 96830))
	j := roll.between(0.2*float64(s.intl), 0.8*float64(s.intl))
	d := (1.5*j + float64(s.luk)) * (1 + 0.3*float64(n)) * float64(data.HP) / 100 * m * 0.005 / float64(n)
	return a.spelled(mob, healSkill, d*a.amplified()*magicConstant, roll)
}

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

func (a *BotActor) attackFlag() constant.BuffFlag {
	if a.stats().weapon.casts {
		return constant.BuffFlagMagicAtk
	}
	return constant.BuffFlagWeaponAtk
}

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
