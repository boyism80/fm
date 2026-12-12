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
	wz    *wz.Resources
	class constant.ClassType
	level int
	// until is the level the plan is made for: a raise counts when the SP up to then finishes it, though it takes
	// several levels to save (Brandish pays off only near its last level).
	until   int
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

// swingHeight is how tall the box of a swing or a shot on one floor is, and floorsApart how much taller a box holds twice
// the mobs: the spawn points of the maps in boxes 80 to 600 px tall around each of them, on maps of mobs from 10 to 130
// (docs/bot-skills.ko.md 5.2).
const (
	swingHeight = 80
	floorsApart = 520
)

// meleeWidth is the width a melee swing strikes across when its data gives no box; a shot strikes as far as it flies
// (weaponKind.reach).
const meleeWidth = 100

// huntSwing is how long a swing of a weapon of normal speed takes (swingO1, 800 ms at speed 6).
const huntSwing = 800 * time.Millisecond

// finalAttackCost is the share of a swing a Final Attack holds the character for: it comes a third of the way through
// what is left of the swing after the hit and plays its own action (UserLocal_FireFinalAttack 0x7BF751), 467 ms of an
// 800 ms swing.
const finalAttackCost = 7.0 / 12

// knockShare is the share of a hunt the character spends flying from the blows that push it, and climbing back where
// one throws it off its floor: about an eighth on the live runs of every class (ledger fall, 13% on all77-r0).
// Power Stance keeps its prop of them from pushing it.
const knockShare = 0.12

// blinkSpeed is the speed a blink is worth.
const blinkSpeed = 40

// gatherFactor is how much thicker the mobs stand where the bot pushes them together, and how much less it
// walks to the next.
const gatherFactor = 1.5

// huntRefill is the seconds of hunting a bot pays in potions, and the way to town for them, for as much HP or MP as it
// has: a potion fills a share of the bar (bag.gain), so a point costs a class of more MP less. On the grounds the bots
// of 77 classes and levels chose, a bar cost 0.3 to 1.5 seconds, about 0.7 over all and 1 at levels 125 and 150, where a
// point of MP cost 0.0001 to 0.002 (travel.point_time, docs/bot-history.ko.md 2026-12-12).
const huntRefill = 0.8

// huntBlow is the share of max HP the hardest blow of a ground takes, over which the bot keeps its HP (bag.band).
const huntBlow = 0.2

// toughness is how many hits of 100% of a bot of the level the HP of a mob it hunts takes: about 8 on the mobs of a
// bot of level 35, 11 at 75, 15 at 125 and 18 at 150 (docs/bot-skills.ko.md 5.2).
func toughness(level int) float64 { return 5 + float64(level)/12 }

// fullEnergy is the energy an attack of the energy state asks (the game's on_energy_charge).
const fullEnergy = 10000

// next is the skill to put the next point in, false when no skill of the class takes one.
func (p *skillPlan) next() (uint32, bool) {
	pool := slices.DeleteFunc(p.pool(), func(sk *wz.Skill) bool { return !p.uses(sk) })
	if p.worth(p.levels) > p.worth(map[uint32]int{}) {
		for _, sk := range pool {
			g := traitOf(sk.ID).gives
			if (g == giftHP || g == giftMP) && p.levels[sk.ID] < p.limit(sk) {
				if first, _, ok := p.raise(maps.Clone(p.levels), sk, p.levels[sk.ID]+1); ok && p.open(first) {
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
			if !p.open(first) {
				continue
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
			if first, _, ok := p.raise(maps.Clone(p.levels), sk, p.levels[sk.ID]+1); ok && p.open(first) {
				return first, true
			}
		}
	}
	return 0, false
}

// open reports whether the skill's job advancement takes another point at the plan's level.
func (p *skillPlan) open(id uint32) bool {
	class := p.wz.Skills[id].Class
	limit, ok := class.SkillPointLimit(p.level)
	return !ok || p.spent(p.levels, class.Advancement()) < limit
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
// and returns the first skill it raised and the points it took; false when the class cannot raise one of them by the
// level the plan is for.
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
		if st := sk.State(); sk.Attack && p.share(levels, st, 1) == 0 {
			for _, id := range st.Sources() {
				if r := p.wz.Skills[id]; r != nil && p.fits(r) && lift(r, 1) {
					break
				}
			}
		}
		if first == 0 {
			first = sk.ID
		}
		if limit, ok := sk.Class.SkillPointLimit(p.until); ok && p.spent(levels, sk.Class.Advancement())+to-levels[sk.ID] > limit {
			return false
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

// spent is the sum of the levels of the skills of a job advancement.
func (p *skillPlan) spent(levels map[uint32]int, advancement int) int {
	sum := 0
	for id, level := range levels {
		if sk := p.wz.Skills[id]; sk != nil && sk.Class.Advancement() == advancement {
			sum += level
		}
	}
	return sum
}

// fits reports whether the class can put SP in the skill with its weapons: one built on the mastery of another
// weapon, as a booster or a Final Attack is, is for that weapon.
func (p *skillPlan) fits(sk *wz.Skill) bool {
	if !sk.Distributable || !sk.LearnableBy(p.class) || sk.Beginner || !slices.ContainsFunc(p.weapons, sk.FitsWeapon) {
		return false
	}
	ours := func(mastery uint32) bool {
		return slices.ContainsFunc(p.weapons, func(w int) bool { return slices.Contains(weaponOf(w).masteries, mastery) })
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
	for _, k := range weaponKinds {
		if slices.Contains(k.masteries, id) {
			return true
		}
	}
	return false
}

// share is the share of a hunt the skills at levels keep the state up, the bot landing lines hits a second: the time of
// its source against the cooldown it waits out, or against the hits that gather its energy (the game's
// on_energy_charge). The Battleship, which the mobs' hits sink, is up for none: a rider catches no rope
// (VecCtrlUser_ReadInput 0x80A055), so a hunt over the floors of a ground is not made on it.
func (p *skillPlan) share(levels map[uint32]int, st wz.SkillState, lines float64) float64 {
	if st == wz.SkillStateAny {
		return 1
	}
	if st.Breaks() {
		return 0
	}
	most := 0.0
	for _, id := range st.Sources() {
		r := p.wz.Skills[id]
		if r == nil || levels[id] <= 0 || !p.fits(r) {
			continue
		}
		d := r.LevelData[levels[id]]
		if d == nil || d.Time <= 0 {
			continue
		}
		round := max(d.Time, d.Cooldown).Seconds()
		if st == wz.SkillStateFullEnergy {
			round = d.Time.Seconds() + fullEnergy/(float64(max(d.X, 1))*max(lines, 0.1))
		}
		most = max(most, d.Time.Seconds()/round)
	}
	return most
}

// rage is how many times the damage Berserk at d gives over a hunt: what it adds while HP is at most its x percent,
// by the share under that of the band the bot keeps its HP in (bag.band).
func rage(d *wz.SkillLevelData) float64 {
	line := float64(d.X) / 100
	low := max(line/2, huntBlow)
	high := max(line, min(1, low+huntBlow))
	return 1 + float64(d.Damage)/100*min(max((line-low)/(high-low), 0), 1)
}

// dealt is what a hit of so many percent takes of a mob on average: the mob dies half a hit past its HP over the mean
// one, so what it does past that is lost.
func (p *skillPlan) dealt(hit float64) float64 {
	whole := 100 * toughness(p.level)
	return whole / max(whole/max(hit, 1)+0.5, 1)
}

// sent is the percent of a hit of the weapon a summon at d does (BotActor.summoned): a spell's without the spell
// constant or what its caster amplifies, or its attack on the owner's stats, against the attack of the weapon of the
// level.
func (p *skillPlan) sent(d *wz.SkillLevelData) float64 {
	if d.MAD > 0 {
		return float64(d.MAD) * 3 / math.Pow(100*magicConstant, 2) * (1 + float64(10+5*d.Mastery)/100) / 2
	}
	return 60 * float64(d.PAD) / float64(20+p.level)
}

// worth is what the skills at levels do for a hunt: the damage a second of the best attack for each crowd, raised by
// the passives and buffs, over the share of the hunt the bot attacks in, times the experience it gets. It weighs only
// the skills SP buys for the class, as a kit has them: the beginner's and those of another weapon add nothing.
func (p *skillPlan) worth(levels map[uint32]int) float64 {
	// In id order, so the sums round the same each time: a point that adds nothing must add exactly nothing.
	order := slices.Sorted(maps.Keys(levels))
	weapon := p.weapons[0]
	kind := weaponOf(weapon)
	line := lineOf(int(p.class))
	swing := huntSwing.Seconds()
	speed, pad, mad, stat, partner, amp, charge, expUp, move := 0, 0.0, 0.0, 0.0, 0.0, 1.0, 1.0, 0.0, 0.0
	casting, stance := 0.0, 0.0
	spellMP, free := 1.0, 0.0
	reach := kind.reach
	mastery, expert, boost := 0.1, 0.0, 0.0
	// state is what the one state the bot holds at a time (a charge, the combo orbs) gives, and charge the rest.
	state := 1.0
	critChance, critPercent := 0.0, 100.0
	gather := false
	for _, id := range order {
		lv := levels[id]
		sk := p.wz.Skills[id]
		if lv <= 0 || sk == nil || !p.fits(sk) {
			continue
		}
		d := sk.LevelData[lv]
		if d == nil {
			continue
		}
		t := traitOf(id)
		if t.shove != 0 {
			gather = true
		}
		if t.blink {
			move += blinkSpeed
		}
		if slices.Contains(kind.longer, id) {
			reach += int(d.Range)
		}
		// The masteries, critical passives and amplifiers work as they are learned, whether their data marks them
		// passive or not.
		switch {
		case slices.Contains(kind.masteries, id) && d.Mastery > 0:
			mastery = max(mastery, float64(10+5*d.Mastery)/100)
			continue
		case id == kind.expert && d.Mastery > 0:
			expert = float64(10+5*d.Mastery) / 100
			pad += float64(d.X)
			continue
		case id == kind.boost:
			boost = float64(5*d.Mastery) / 100
		case slices.Contains(kind.criticals, id):
			critChance, critPercent = float64(d.Prop), float64(d.Damage)
			continue
		case t.gives == giftSpells:
			amp, spellMP = float64(d.Y)/100, float64(d.X)/100
			continue
		case t.gives == giftRage:
			charge *= rage(d)
			continue
		}
		// A summon's attack and magic are its own, not the character's: the summons below weigh them.
		if sk.Passive || sk.Attack || sk.SummonMobCount > 0 || d.Time <= 0 {
			continue
		}
		uptime, cast := kept(d, swing)
		valued := true
		switch {
		// A booster speeds the swings by its x; a debuff on mobs (Threaten, Disorder) lowers two stats by x and y.
		case d.X < 0 && d.Y == 0 && d.Damage == 0 && d.Prop == 0 && d.MobCount == 0:
			speed += d.X
		case t.gives == giftStats:
			stat = float64(d.X) * uptime
		case t.gives == giftCritical:
			critChance += float64(d.X) * uptime
			critPercent += float64(d.Y-100) * uptime
		case t.gives == giftPartner:
			partner = float64(d.Y) * uptime
		case t.gives == giftExp:
			expUp = float64(d.X) * uptime
		case t.gives == giftFree:
			free = uptime
		case t.gives == giftStance:
			stance = float64(min(d.Prop, 100)) / 100 * uptime
		case t.advanced != 0:
			c, _ := comboOf(p.wz, id, func(skill uint32) int { return levels[skill] })
			state = max(state, 1+(c.mean()/100-1)*uptime)
		case sk.GivesState() && d.Damage > 100 && d.Prop == 0:
			state = max(state, 1+float64(d.Damage-100)/100*uptime)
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
	swing *= float64(max(16+speed, 12)) / 16
	if expert > 0 {
		mastery = expert
	}
	mastery += boost

	physical := (1 + mastery) / 2 * (1 + critChance/100*(critPercent-100)/100) * (1 + pad/float64(20+p.level)) * charge * state
	magical := (1 + mad/float64(20+5*p.level)) * amp
	statFactor := 1 + stat/100*0.9
	power := func(sk *wz.Skill, d *wz.SkillLevelData) float64 {
		if d.MAD > 0 {
			spell := float64(10+5*d.Mastery) / 100
			return float64(d.MAD) * 3 * (1 + spell) / 2 * math.Pow(magical, 1.5)
		}
		if d.Damage == 0 && d.Time > 0 && !traitOf(sk.ID).burst {
			// A taunt (Showdown) is an attack to the client, for no damage.
			return 0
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
		caught := func(most int, width, height int32) float64 {
			floors := 1 + float64(max(height-swingHeight, 0))/floorsApart
			return min(float64(max(most, 1)), max(1, density*float64(width)/100*floors))
		}
		bare := 100 * physical / swing
		best, lines := bare, 1/swing
		made := make(map[*wz.Skill]float64)
		summons := 0.0
		for _, id := range order {
			lv := levels[id]
			sk := p.wz.Skills[id]
			if lv <= 0 || sk == nil || !sk.Attack && sk.SummonMobCount == 0 || sk.Meso || !p.fits(sk) {
				continue
			}
			d := sk.LevelData[lv]
			if d == nil {
				continue
			}
			// The summons that strike all hold the Summon buff, so a new one sends the last away: the best of them counts.
			if sk.SummonMobCount > 0 {
				if d.Time > 0 {
					mobs := caught(sk.SummonMobCount, sk.SummonRB.X-sk.SummonLT.X, sk.SummonRB.Y-sk.SummonLT.Y)
					round := max(d.Cooldown, d.Time).Seconds()
					summons = max(summons, mobs*p.dealt(p.sent(d))/summonInterval(id).Seconds()*d.Time.Seconds()/round)
				}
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
			mobs := caught(d.MobCount, width, d.RB.Y-d.LT.Y)
			// each is what the attack does to one mob, the Shadow Partner's repeat of it and an Advanced Charge's blow in.
			each := power(sk, d) * float64(d.Hits()) * (1 + partner/100)
			hold := swing
			if names := ownActions(sk, d); len(names) > 0 {
				hold = 0
				for _, name := range names {
					hold += swing / huntSwing.Seconds() * float64(p.wz.Actions[name].Delay) / 1000 / float64(len(names))
				}
			}
			took := max(strikeTime(id, time.Duration(hold*float64(time.Second))), d.Cooldown).Seconds()
			if raised := traitOf(id).raised; raised != 0 {
				ends := 1.0
				if up := p.wz.Skills[uint32(raised)].LevelData[levels[uint32(raised)]]; up != nil {
					each *= float64(up.Damage) / float64(d.Damage)
					ends = 1 - math.Pow(min(float64(up.X)/100, 1), mobs)
				}
				took += ends * swing
			}
			// A sparing attack leaves the mobs it hits 1 HP: another swing finishes them.
			if traitOf(id).sparing {
				took += swing
			}
			mp, hp := float64(d.MPCon), float64(d.HPCon)
			if traitOf(id).amplified {
				mp *= spellMP
			}
			if traitOf(id).roar {
				hp = float64(d.X) / 100 * float64(line.hp*p.level)
				took += float64(d.Y)
			}
			took += (mp*(1-free)/float64(line.mp*p.level) + hp/float64(line.hp*p.level)) * huntRefill
			damage := mobs * p.dealt(each)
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
			made[sk] = damage / took
			if sk.State() == wz.SkillStateAny && made[sk] > best {
				best, lines = made[sk], float64(d.Hits())*mobs/took
			}
		}
		// What the best attack of a state does over the best without it, for the share of the hunt the state is up. The
		// client lets the character use only some of its skills in a state, so the best in it may be the lesser.
		more := 0.0
		for _, st := range wz.SkillStates {
			share := p.share(levels, st, lines)
			if share == 0 {
				continue
			}
			held := bare
			for sk, rate := range made {
				if (sk.State() == st || sk.State() == wz.SkillStateAny) && st.Lets(sk) {
					held = max(held, rate)
				}
			}
			more += (held - best) * share
		}
		rate += crowd.share * (best + more + summons)
	}

	walk := huntWalk
	if gather {
		walk /= gatherFactor
	}
	// A shooter walks to where its shot reaches the next mob, so the longer the shot, the less of the hunt it walks.
	if kind.reach > 0 {
		walk *= float64(kind.reach) / float64(reach)
	}
	hunting := (1 - min(casting, 0.5)) / (1 - walk + walk*100/(100+move)) * (1 - knockShare*(1-stance)) / (1 - knockShare)
	return rate * statFactor * hunting * (1 + expUp/100)
}
