package load

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

type skillPlan struct {
	wz      *wz.Resources
	class   constant.ClassType
	level   int
	until   int
	weapons []int
	levels  map[uint32]int
	masters map[uint32]int
	casts   map[uint32]bool
	times   pointTimes
	symbol  float64
	order   []skillStep
}

type skillStep struct {
	id    uint32
	level int
}

type pointTimes struct{ hp, mp, meso, spare float64 }

const (
	huntWalk  = 1.6
	huntAlong = 0.5
)

var huntCrowds = []struct {
	density float64
	share   float64
}{{0.2, 0.35}, {1, 0.35}, {2, 0.3}}

const huntStanding = 0.5

const meleeWidth = 100

const huntSwing = 800 * time.Millisecond

// finalAttackCost is the share of a swing a Final Attack holds the character for: it comes a third of the way through
// what is left of the swing after the hit and plays its own action (UserLocal_FireFinalAttack 0x7BF751), 467 ms of an
// 800 ms swing.
const finalAttackCost = 7.0 / 12

const knockShare = 0.12

const blinkSpeed = 40

const gatherFactor = 1.5

const huntRefill = 0.8

const huntBlow = 0.2

func toughness(level int) float64 { return 5 + float64(level)/12 }

const fullEnergy = 10000

func (p *skillPlan) next() (uint32, bool) {
	for _, step := range p.order {
		sk := p.wz.Skills[step.id]
		if sk == nil || p.levels[step.id] >= min(step.level, p.limit(sk)) {
			continue
		}
		if first, _, ok := p.raise(maps.Clone(p.levels), sk, p.levels[step.id]+1); ok && p.open(first) {
			return first, true
		}
	}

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

func (p *skillPlan) open(id uint32) bool {
	class := p.wz.Skills[id].Class
	limit, ok := class.SkillPointLimit(p.level)
	return !ok || p.spent(p.levels, class.Advancement()) < limit
}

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

func (p *skillPlan) uses(sk *wz.Skill) bool {
	if st := sk.State(); sk.Attack && st != wz.SkillStateAny {
		return slices.ContainsFunc(st.Sources(), func(id uint32) bool {
			r := p.wz.Skills[id]
			return r != nil && p.fits(r) && p.uses(r)
		})
	}
	d := sk.GetLevelData(sk.MaxLevel)
	return sk.Passive || sk.Attack || d == nil || d.Time <= 0 || p.casts[sk.ID]
}

type huntStrike struct {
	skill                            *wz.Skill
	hold, price, mobs, damage, again float64
	sparing                          bool
}

func (p *skillPlan) kill(strikes, price, walk float64) float64 {
	return strikes + walk + max(price-p.times.spare, 0)
}

func (p *skillPlan) twins(x, y *wz.Skill) bool {
	if x.MaxLevel != y.MaxLevel || x.Attack != y.Attack || !maps.Equal(x.RequiredSkills, y.RequiredSkills) {
		return false
	}
	for lv := 1; lv <= x.MaxLevel; lv++ {
		dx, dy := x.LevelData[lv], y.LevelData[lv]
		if dx == nil || dy == nil {
			return false
		}
		cx, cy := *dx, *dy
		cx.Action, cy.Action, cx.HS, cy.HS = "", "", "", ""
		if cx != cy {
			return false
		}
	}
	return true
}

func (p *skillPlan) limit(sk *wz.Skill) int {
	if !sk.FourthClass {
		return min(sk.DefaultMasterLevel(), sk.MaxLevel)
	}
	if p.masters == nil {
		return sk.MaxLevel
	}
	return min(p.masters[sk.ID], sk.MaxLevel)
}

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
		if st := sk.State(); sk.Attack && st != wz.SkillStateAny {
			if source, _ := p.source(levels, st, 1); source == 0 {
				for _, id := range st.Sources() {
					if r := p.wz.Skills[id]; r != nil && p.fits(r) && p.uses(r) && lift(r, 1) {
						break
					}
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

func (p *skillPlan) spent(levels map[uint32]int, advancement int) int {
	sum := 0
	for id, level := range levels {
		if sk := p.wz.Skills[id]; sk != nil && sk.Class.Advancement() == advancement {
			sum += level
		}
	}
	return sum
}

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

func mastery(id uint32) bool {
	for _, k := range weaponKinds {
		if slices.Contains(k.masteries, id) {
			return true
		}
	}
	return false
}

func (p *skillPlan) source(levels map[uint32]int, st wz.SkillState, lines float64) (uint32, float64) {
	if st.Breaks() {
		return 0, 0
	}
	var source uint32
	most := 0.0
	for _, id := range st.Sources() {
		r := p.wz.Skills[id]
		if r == nil || levels[id] <= 0 || !p.fits(r) || !p.uses(r) {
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
		if share := d.Time.Seconds() / round; share > most {
			source, most = id, share
		}
	}
	return source, most
}

func rage(d *wz.SkillLevelData) float64 {
	line := float64(d.X) / 100
	low := max(line/2, huntBlow)
	high := max(line, min(1, low+huntBlow))
	return 1 + float64(d.Damage)/100*min(max((line-low)/(high-low), 0), 1)
}

func (p *skillPlan) dealt(hit float64) float64 {
	whole := 100 * toughness(p.level)
	return whole / max(whole/max(hit, 1)+0.5, 1)
}

func (p *skillPlan) sent(d *wz.SkillLevelData) float64 {
	if d.MAD > 0 {
		return float64(d.MAD) * 3 / math.Pow(100*magicConstant, 2) * (1 + float64(10+5*d.Mastery)/100) / 2
	}
	return 60 * float64(d.PAD) / float64(20+p.level)
}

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
		if sk.Passive || sk.Attack || sk.SummonMobCount > 0 || d.Time <= 0 {
			continue
		}
		uptime, cast := kept(d, swing)
		valued := true
		switch {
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
			expUp = float64(d.X) * uptime * p.symbol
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

	statFactor := 1 + stat/100*0.9
	physical := (1 + mastery) / 2 * (1 + critChance/100*(critPercent-100)/100) * (1 + pad/float64(20+p.level)) * charge * state * statFactor
	magical := (1 + mad/float64(20+5*p.level)) * amp
	power := func(sk *wz.Skill, d *wz.SkillLevelData) float64 {
		if d.MAD > 0 {
			spell := float64(10+5*d.Mastery) / 100
			return float64(d.MAD) * 3 * (1 + spell) / 2 * math.Pow(magical, 1.5) * statFactor
		}
		if d.Damage == 0 && d.Time > 0 && !traitOf(sk.ID).burst {
			return 0
		}
		if d.Damage == 0 {
			return 100 * physical
		}
		return float64(d.Damage) * physical
	}

	whole := 100 * toughness(p.level)
	rate := 0.0
	for _, crowd := range huntCrowds {
		density := crowd.density
		walk := huntWalk * 100 / (100 + move)
		if kind.reach > 0 {
			walk *= float64(kind.reach) / float64(reach)
		}
		if gather {
			density *= gatherFactor
			walk /= gatherFactor
		}
		caught := func(most int, width int32) float64 {
			return min(float64(max(most, 1)), 1+huntStanding*density*float64(width)/100)
		}
		var strikes []huntStrike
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
					mobs := caught(sk.SummonMobCount, sk.SummonRB.X-sk.SummonLT.X)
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
			mobs := caught(d.MobCount, width)
			each := power(sk, d) * float64(d.Hits()) * (1 + partner/100)
			hold := swing
			if names := ownActions(sk, d); len(names) > 0 {
				hold = 0
				for _, name := range names {
					hold += swing / huntSwing.Seconds() * float64(p.wz.Actions[name].Delay) / 1000 / float64(len(names))
				}
			}
			hold = strikeTime(id, time.Duration(hold*float64(time.Second))).Seconds()
			if raised := traitOf(id).raised; raised != 0 {
				ends := 1.0
				if up := p.wz.Skills[uint32(raised)].LevelData[levels[uint32(raised)]]; up != nil {
					each *= float64(up.Damage) / float64(d.Damage)
					ends = 1 - math.Pow(min(float64(up.X)/100, 1), mobs)
				}
				hold += ends * swing
			}
			mp, hp := float64(d.MPCon), float64(d.HPCon)
			if traitOf(id).amplified {
				mp *= spellMP
			}
			if traitOf(id).roar {
				hp = float64(d.X) / 100 * float64(line.hp*p.level)
				hold += float64(d.Y)
			}
			damage := mobs * p.dealt(each)
			for fa, weapons := range sk.FinalAttacks {
				fd := p.wz.Skills[fa]
				if fd == nil || levels[fa] <= 0 || !slices.Contains(weapons, weapon) {
					continue
				}
				if f := fd.LevelData[levels[fa]]; f != nil {
					damage += float64(f.Prop) / 100 * float64(f.Damage) * physical
					hold += float64(f.Prop) / 100 * finalAttackCost * swing
				}
			}
			strikes = append(strikes, huntStrike{
				skill: sk, hold: hold, price: mp*(1-free)*p.times.mp + hp*p.times.hp, mobs: mobs, damage: damage,
				again: d.Cooldown.Seconds(), sparing: traitOf(id).sparing,
			})
		}

		stride := func(mobs float64) float64 { return walk * (huntAlong + (1-huntAlong)/max(mobs, 1)) }
		killing := func(strikes, price, mobs float64) float64 {
			share := whole / (whole + summons*strikes)
			return whole / p.kill(strikes*share, price*share, stride(mobs))
		}
		bare := killing(whole/(100*physical)*swing, 0, 1)
		finish := huntStrike{hold: swing, mobs: 1}
		best, lines := bare, bare/whole*max(whole/(100*physical), 1)
		made := make(map[*wz.Skill]float64)
		for _, s := range strikes {
			if s.again > 0 || s.damage <= 0 || s.skill.State() != wz.SkillStateAny {
				continue
			}
			if (s.hold+s.price)/s.mobs < (finish.hold+finish.price)/finish.mobs {
				finish = s
			}
		}
		slices.SortStableFunc(strikes, func(x, y huntStrike) int { return cmp.Compare(x.again, y.again) })
		for _, s := range strikes {
			if !s.sparing && s.damage <= 0 {
				continue
			}
			times := whole / max(s.damage, 1)
			spent, price := times*s.hold, times*s.price
			if s.sparing {
				times = 1 / s.mobs
				spent, price = s.hold/s.mobs+finish.hold/finish.mobs, s.price/s.mobs+finish.price/finish.mobs
			}
			made[s.skill] = killing(spent, price, s.mobs)
			if cycle := p.kill(spent, price, stride(s.mobs)) / times; cycle < s.again {
				made[s.skill] = best + (made[s.skill]-best)*cycle/s.again
			}
			if s.skill.State() == wz.SkillStateAny && made[s.skill] > best {
				best = made[s.skill]
				lines = best / whole * times * s.mobs
				if d := s.skill.LevelData[levels[s.skill.ID]]; !s.sparing {
					lines *= float64(d.Hits())
				}
			}
		}
		more := 0.0
		counted := make(map[uint32]bool)
		for _, st := range wz.SkillStates {
			source, share := p.source(levels, st, lines)
			if source == 0 || counted[source] {
				continue
			}
			counted[source] = true
			held := bare
			for sk, rate := range made {
				if (sk.State() == wz.SkillStateAny || slices.Contains(sk.State().Sources(), source)) && st.Lets(sk) {
					held = max(held, rate)
				}
			}
			more += (held - best) * share
		}
		rate += crowd.share * (best + more)
	}

	hunting := (1 - min(casting, 0.5)) * (1 - knockShare*(1-stance)) / (1 - knockShare)
	return rate * hunting * (1 + expUp/100)
}
