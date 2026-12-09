package load

import (
	"maps"
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// skillPlan is where a player of the class puts its next skill point: on the skill whose raise does the most for the
// hunt per point it costs. A skill that pays off only at a later level is weighed as the whole raise to that level
// (Final Attack is a loss below about 11), its required skills and the source of the state it swings from counted in
// the cost, and the point goes on the first step of the raise. The growth of max HP and MP goes first once the class
// can fight, since every level it waits loses its gain for good.
type skillPlan struct {
	wz      *wz.Resources
	class   constant.ClassType
	level   int
	weapons []int
	levels  map[uint32]int
	// masters are the master levels of the fourth-job skills, nil where the character read every mastery book.
	masters map[uint32]int
	// casts are the buffs the bot keeps up (Brain.casts).
	casts map[uint32]bool
}

// The share of a hunt spent walking between mobs, which faster moves cut.
const huntWalk = 0.25

// huntCrowds are how thick the mobs stand where the bot hunts, in mobs to 100 px of ground, with how often: an attack
// finds as many as its box spans, one at least, the bot walking up to it.
var huntCrowds = []struct {
	density float64
	share   float64
}{{0.5, 0.3}, {1, 0.4}, {2, 0.3}}

// meleeWidth is the width a melee swing strikes across when its data gives no box; a shot strikes as far as it flies
// (shootRanges).
const meleeWidth = 100

// huntSwing is how long a swing of a weapon of normal speed takes (swingO1, 800 ms at speed 6).
const huntSwing = 800 * time.Millisecond

// finalAttackCost is the share of a swing a Final Attack holds the character for: it comes a third of the way through
// what is left of the swing after the hit and plays its own action (UserLocal_FireFinalAttack 0x7BF751), 467 ms of an
// 800 ms swing.
const finalAttackCost = 7.0 / 12

// What the skills' scripts do that their data does not say: Maple Warrior raises every stat by x percent, Element
// Amplification spells by y percent, Shadow Partner a skill's damage by y percent, Holy Symbol the experience by x
// percent; Teleport and Flash Jump cover ground as fast as a strong haste. A skill the hunt pushes mobs together with
// (skillShoves) fills the boxes of the attacks after it.
var (
	statBuffs = []constant.SkillID{constant.SkillMapleWarrior, constant.SkillMapleWarrior1221000, constant.SkillMapleWarrior1321000,
		constant.SkillMapleWarrior2121000, constant.SkillMapleWarrior2221000, constant.SkillMapleWarrior2321000,
		constant.SkillMapleWarrior3121000, constant.SkillMapleWarrior3221000, constant.SkillMapleWarrior4121000,
		constant.SkillMapleWarrior4221000, constant.SkillMapleWarrior5121000, constant.SkillMapleWarrior5221000}
	spellAmplifiers = []constant.SkillID{constant.SkillElementAmplification, constant.SkillElementAmplification2210001,
		constant.SkillElementAmplificationCygnus}
	partners = []constant.SkillID{constant.SkillShadowPartner, constant.SkillShadowPartnerCygnus}
	expBuffs = []constant.SkillID{constant.SkillHolySymbol}
	stances  = []constant.SkillID{constant.SkillStance, constant.SkillStance1221002, constant.SkillStance1321002}
	blinks   = []constant.SkillID{constant.SkillTeleport, constant.SkillTeleport2201002, constant.SkillTeleport2301001,
		constant.SkillFlashJump, constant.SkillFlashJumpCygnus}
)

// knockShare is the share of a hunt the character spends flying from the blows that push it, and climbing back where
// one throws it off its floor: about an eighth on the live runs of every class (ledger fall, 13% on all77-r0).
// Power Stance keeps its prop of them from pushing it.
const knockShare = 0.12

// blinkSpeed is the speed a blink is worth.
const blinkSpeed = 40

// gatherFactor is how much thicker the mobs stand where the bot pushes them together, and how much less it
// walks to the next.
const gatherFactor = 1.5

// next is the skill to put the next point in, false when no skill of the class takes one.
func (p *skillPlan) next() (uint32, bool) {
	pool := slices.DeleteFunc(p.pool(), func(sk *wz.Skill) bool { return !p.uses(sk) })
	if p.worth(p.levels) > p.worth(map[uint32]int{}) {
		for _, sk := range pool {
			grows := slices.Contains(hpGrowth, constant.SkillID(sk.ID)) || slices.Contains(mpGrowth, constant.SkillID(sk.ID))
			if grows && p.levels[sk.ID] < p.limit(sk) {
				if first, _, ok := p.raise(maps.Clone(p.levels), sk, p.levels[sk.ID]+1); ok {
					return first, true
				}
			}
		}
	}

	base := p.worth(p.levels)
	var best uint32
	bestRatio := 0.0
	for _, sk := range pool {
		for to := p.levels[sk.ID] + 1; to <= p.limit(sk); to++ {
			trial := maps.Clone(p.levels)
			first, cost, ok := p.raise(trial, sk, to)
			if !ok {
				break
			}
			if ratio := (p.worth(trial) - base) / float64(cost); ratio > bestRatio*(1+1e-9) {
				best, bestRatio = first, ratio
			}
		}
	}
	if best != 0 {
		return best, true
	}

	// What adds nothing to the hunt the model weighs goes last, buffs before passives, as the old kit ranked them.
	slices.SortStableFunc(pool, func(x, y *wz.Skill) int { return int(skillRank(y)) - int(skillRank(x)) })
	for _, sk := range pool {
		if p.levels[sk.ID] < p.limit(sk) {
			if first, _, ok := p.raise(maps.Clone(p.levels), sk, p.levels[sk.ID]+1); ok {
				return first, true
			}
		}
	}
	return 0, false
}

// pool is the skills the class can put SP in with its weapons, in id order: none a quest gives, none of the
// beginner's.
func (p *skillPlan) pool() []*wz.Skill {
	var pool []*wz.Skill
	for _, sk := range p.wz.Skills {
		if sk.Invisible && !sk.FourthClass || sk.Dojo || sk.MobSkill || sk.TimeLimited {
			continue
		}
		if !p.fits(sk) || p.limit(sk) == 0 {
			continue
		}
		pool = append(pool, sk)
	}
	slices.SortFunc(pool, func(x, y *wz.Skill) int { return int(x.ID) - int(y.ID) })
	// A skill whose data repeats another's of the pool is that skill for another weapon (Panic: Sword and Panic: Axe):
	// a point in it adds nothing the first does not.
	return slices.DeleteFunc(pool, func(sk *wz.Skill) bool {
		return slices.ContainsFunc(pool, func(o *wz.Skill) bool { return o.ID < sk.ID && p.twins(o, sk) })
	})
}

// uses reports whether the bot puts the skill to work: a buff only when it keeps the buff up. A point in a buff it
// never casts (Dark Sight, Meso Up) does nothing, though such a buff may still take the points a skill it uses
// requires.
func (p *skillPlan) uses(sk *wz.Skill) bool {
	d := sk.GetLevelData(sk.MaxLevel)
	return sk.Passive || sk.Attack || d == nil || d.Time <= 0 || p.casts[sk.ID]
}

// twins reports whether two skills are one skill for two weapons: the same requirements and the same data at every
// level.
func (p *skillPlan) twins(x, y *wz.Skill) bool {
	if x.MaxLevel != y.MaxLevel || x.Attack != y.Attack || !maps.Equal(x.RequiredSkills, y.RequiredSkills) {
		return false
	}
	for lv := 1; lv <= x.MaxLevel; lv++ {
		dx, dy := x.LevelData[lv], y.LevelData[lv]
		if dx == nil || dy == nil {
			return false
		}
		// The action and the hit effect differ by weapon.
		cx, cy := *dx, *dy
		cx.Action, cy.Action, cx.HS, cy.HS = "", "", "", ""
		if cx != cy {
			return false
		}
	}
	return true
}

// limit is the most SP the skill takes: a fourth-job skill its master level, every other its master level of the data.
func (p *skillPlan) limit(sk *wz.Skill) int {
	if !sk.FourthClass {
		return min(sk.DefaultMasterLevel(), sk.MaxLevel)
	}
	if p.masters == nil {
		return sk.MaxLevel
	}
	return min(p.masters[sk.ID], sk.MaxLevel)
}

// raise puts levels to the skill at level to, its required skills and the source of the state it swings from first,
// and returns the first skill it raised and the points it took; false when the class cannot raise one of them.
func (p *skillPlan) raise(levels map[uint32]int, sk *wz.Skill, to int) (uint32, int, bool) {
	var first uint32
	cost := 0
	var lift func(sk *wz.Skill, to int) bool
	lift = func(sk *wz.Skill, to int) bool {
		if levels[sk.ID] >= to {
			return true
		}
		if to > p.limit(sk) || !p.fits(sk) {
			return false
		}
		for req, n := range sk.RequiredSkills {
			r := p.wz.Skills[req]
			if r == nil || !lift(r, n) {
				return false
			}
		}
		if st := sk.State(); sk.Attack && st != wz.SkillStateAny && !p.keeps(levels, st) {
			for _, id := range st.Sources() {
				if r := p.wz.Skills[id]; r != nil && p.fits(r) && lift(r, 1) {
					break
				}
			}
		}
		if first == 0 {
			first = sk.ID
		}
		cost += to - levels[sk.ID]
		levels[sk.ID] = to
		return true
	}
	if !lift(sk, to) {
		return 0, 0, false
	}
	return first, cost, true
}

// fits reports whether the class can put SP in the skill with its weapons: one built on the mastery of another
// weapon, as a booster or a Final Attack is, is for that weapon.
func (p *skillPlan) fits(sk *wz.Skill) bool {
	if !sk.Distributable || !sk.LearnableBy(p.class) || sk.Beginner || !slices.ContainsFunc(p.weapons, sk.FitsWeapon) {
		return false
	}
	ours := func(mastery uint32) bool {
		return slices.ContainsFunc(p.weapons, func(w int) bool { return slices.Contains(weaponMastery[w], mastery) })
	}
	if mastery(sk.ID) && !ours(sk.ID) {
		return false
	}
	for req := range sk.RequiredSkills {
		if mastery(req) && !ours(req) {
			return false
		}
	}
	return true
}

// mastery reports whether the skill is the mastery of a weapon.
func mastery(id uint32) bool {
	for _, ids := range weaponMastery {
		if slices.Contains(ids, id) {
			return true
		}
	}
	return false
}

// keeps reports whether skills at levels keep the state up at all times: a source back from its cooldown by the time
// the state ends, in a state no hit breaks.
func (p *skillPlan) keeps(levels map[uint32]int, st wz.SkillState) bool {
	if st == wz.SkillStateAny {
		return true
	}
	if st.Breaks() {
		return false
	}
	for _, id := range st.Sources() {
		r := p.wz.Skills[id]
		if r == nil || levels[id] <= 0 || !p.fits(r) {
			continue
		}
		if d := r.LevelData[levels[id]]; d != nil && d.Cooldown <= d.Time {
			return true
		}
	}
	return false
}

// worth is what the skills at levels do for a hunt: the damage a second of the best attack for each crowd, raised by
// the passives and buffs, over the share of the hunt the bot attacks in, times the experience it gets. It weighs only
// the skills SP buys for the class, as a kit has them: the beginner's and those of another weapon add nothing.
func (p *skillPlan) worth(levels map[uint32]int) float64 {
	weapon := p.weapons[0]
	swing := huntSwing.Seconds()
	speed, pad, mad, stat, partner, amp, charge, expUp, move := 0, 0.0, 0.0, 0.0, 0.0, 1.0, 1.0, 0.0, 0.0
	casting, stance := 0.0, 0.0
	reach := shootRanges[weapon].base
	mastery, expert, boost := 0.1, 0.0, 0.0
	critChance, critPercent := 0.0, 100.0
	gather := false
	for id, lv := range levels {
		sk := p.wz.Skills[id]
		if lv <= 0 || sk == nil || !p.fits(sk) {
			continue
		}
		d := sk.LevelData[lv]
		if d == nil {
			continue
		}
		if _, ok := skillShoves[id]; ok {
			gather = true
		}
		if slices.Contains(blinks, constant.SkillID(id)) {
			move += blinkSpeed
		}
		if slices.Contains(shootRanges[weapon].passives, id) {
			reach += int(d.Range)
		}
		// The masteries, critical passives and amplifiers work as they are learned, whether their data marks them
		// passive or not.
		switch {
		case slices.Contains(weaponMastery[weapon], id) && d.Mastery > 0:
			mastery = max(mastery, float64(10+5*d.Mastery)/100)
			continue
		case id == weaponExperts[weapon] && d.Mastery > 0:
			expert = float64(10+5*d.Mastery) / 100
			pad += float64(d.X)
			continue
		case id == masteryBoosts[weapon]:
			boost = float64(5*d.Mastery) / 100
		case slices.Contains(criticalPassives[weapon], id):
			critChance, critPercent = float64(d.Prop), float64(d.Damage)
			continue
		case slices.Contains(spellAmplifiers, constant.SkillID(id)):
			amp = float64(d.Y) / 100
			continue
		}
		if sk.Passive || sk.Attack || d.Time <= 0 {
			continue
		}
		// A buff the bot casts again as it ends, a swing each time, up for its time out of its cooldown.
		uptime, cast := 1-swing/d.Time.Seconds(), swing/d.Time.Seconds()
		if d.Cooldown > d.Time {
			uptime, cast = d.Time.Seconds()/d.Cooldown.Seconds(), swing/d.Cooldown.Seconds()
		}
		uptime = max(uptime, 0)
		valued := true
		switch {
		// A booster speeds the swings by its x; a debuff on mobs (Threaten, Disorder) lowers two stats by x and y.
		case d.X < 0 && d.Y == 0 && d.Damage == 0 && d.Prop == 0 && d.MobCount == 0:
			speed = min(speed, d.X)
		case slices.Contains(statBuffs, constant.SkillID(id)):
			stat = float64(d.X) * uptime
		case slices.Contains(criticalBuffs, constant.SkillID(id)):
			critChance += float64(d.X) * uptime
			critPercent += float64(d.Y-100) * uptime
		case slices.Contains(partners, constant.SkillID(id)):
			partner = float64(d.Y) * uptime
		case slices.Contains(expBuffs, constant.SkillID(id)):
			expUp = float64(d.X) * uptime
		case slices.Contains(stances, constant.SkillID(id)):
			stance = float64(min(d.Prop, 100)) / 100 * uptime
		case slices.Contains(combos, constant.SkillID(id)):
			charge = max(charge, 1+(p.orbPercent(levels, id, lv)/100-1)*uptime)
		case sk.GivesState() && d.Damage > 100 && d.Prop == 0:
			charge = max(charge, 1+float64(d.Damage-100)/100*uptime)
		case d.PAD > 0 || d.MAD > 0 || d.Speed > 0:
			pad += float64(d.PAD) * uptime
			mad += float64(d.MAD) * uptime
			move += float64(max(d.Speed, 0)) * uptime
		default:
			valued = false
		}
		if valued {
			casting += cast
		}
	}
	swing *= float64(16+speed) / 16
	if expert > 0 {
		mastery = expert
	}
	mastery += boost

	physical := (1 + mastery) / 2 * (1 + critChance/100*(critPercent-100)/100) * (1 + pad/float64(20+p.level)) * charge
	magical := (1 + mad/float64(20+5*p.level)) * amp
	statFactor := 1 + stat/100*0.9
	power := func(sk *wz.Skill, d *wz.SkillLevelData) float64 {
		if d.MAD > 0 {
			spell := float64(10+5*d.Mastery) / 100
			return float64(d.MAD) * 3 * (1 + spell) / 2 * math.Pow(magical, 1.5)
		}
		if d.Damage == 0 {
			return 100 * physical
		}
		return float64(d.Damage) * physical
	}

	rate := 0.0
	for _, crowd := range huntCrowds {
		density := crowd.density
		if gather {
			density *= gatherFactor
		}
		caught := func(most int, width int32) float64 {
			return min(float64(max(most, 1)), max(1, density*float64(width)/100))
		}
		best := 100 * physical / swing
		summons := 0.0
		for id, lv := range levels {
			sk := p.wz.Skills[id]
			if lv <= 0 || sk == nil || !sk.Attack || sk.Meso || !p.fits(sk) {
				continue
			}
			d := sk.LevelData[lv]
			if d == nil {
				continue
			}
			if sk.SummonMobCount > 0 {
				if d.Time > 0 {
					mobs := caught(sk.SummonMobCount, sk.SummonRB.X-sk.SummonLT.X)
					summons += power(sk, d) * mobs / 2 * min(1, d.Time.Seconds()/max(d.Cooldown, d.Time).Seconds())
				}
				continue
			}
			if !p.keeps(levels, sk.State()) {
				continue
			}
			width := d.RB.X - d.LT.X
			switch {
			case width > 0:
			case d.Range > 0:
				width = int32(d.Range)
			case sk.Projectile:
				width = int32(reach)
			default:
				width = meleeWidth
			}
			damage := power(sk, d) * float64(d.Hits()) * caught(d.MobCount, width)
			took := max(strikeTime(id, time.Duration(swing*float64(time.Second))), d.Cooldown).Seconds()
			for fa, weapons := range sk.FinalAttacks {
				fd := p.wz.Skills[fa]
				if fd == nil || levels[fa] <= 0 || !slices.Contains(weapons, weapon) {
					continue
				}
				if f := fd.LevelData[levels[fa]]; f != nil {
					damage += float64(f.Prop) / 100 * float64(f.Damage) * physical
					took += float64(f.Prop) / 100 * finalAttackCost * swing
				}
			}
			best = max(best, damage*(1+partner/100)/took)
		}
		rate += crowd.share * (best + summons)
	}

	walk := huntWalk
	if gather {
		walk /= gatherFactor
	}
	// A shooter walks to where its shot reaches the next mob, so the longer the shot, the less of the hunt it walks.
	if base := shootRanges[weapon].base; base > 0 {
		walk *= float64(base) / float64(reach)
	}
	hunting := (1 - min(casting, 0.5)) / (1 - walk + walk*100/(100+move)) * (1 - knockShare*(1-stance)) / (1 - knockShare)
	return rate * statFactor * hunting * (1 + expUp/100)
}

// combos are the Combo Attacks, whose orbs raise every attack (skillPlan.orbPercent).
var combos = []constant.SkillID{constant.SkillComboAttack, constant.SkillComboAttackCygnus}

// orbPercent is the damage percent the orbs of Combo Attack id at level lv give an attack, the mean over a round
// from one orb to the most it holds, as the bot spends them all on a finisher and gathers them again (combo.spends):
// Advanced Combo raises the most and, once Combo Attack is at its cap, the percent (BotActor.combo).
func (p *skillPlan) orbPercent(levels map[uint32]int, id uint32, lv int) float64 {
	advanced, capLevel := constant.SkillAdvancedCombo, 30
	if constant.SkillID(id) == constant.SkillComboAttackCygnus {
		advanced, capLevel = constant.SkillAdvancedComboCygnus, 20
	}
	data := p.wz.Skills[id].LevelData[lv]
	most := data.X
	if sk := p.wz.Skills[uint32(advanced)]; sk != nil && levels[uint32(advanced)] > 0 {
		if adv := sk.LevelData[levels[uint32(advanced)]]; adv != nil {
			most = adv.X
			if lv >= capLevel {
				data = adv
			}
		}
	}
	sum := 0.0
	for orbs := 1; orbs <= most; orbs++ {
		sum += data.ComboPercent(lv, orbs, false)
	}
	return sum / float64(max(most, 1))
}
