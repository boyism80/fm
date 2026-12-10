package load

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// combo is the warrior's combo orbs and what they give. Each attack that damages a mob adds one, Advanced Combo two
// on its chance, up to the skill's x; a finisher (Panic, Coma) spends them all (the game's
// combat.increment_combo_orbs and skill.consume_combo_orbs). Every attack takes the orbs' percent, a finisher its own
// larger one (wz.SkillLevelData.ComboPercent).
type combo struct {
	data   *wz.SkillLevelData
	level  int
	orbs   int
	most   int
	double float64
}

// combo is the orbs the bot holds, false while it keeps no Combo Attack up.
func (a *BotActor) combo() (combo, bool) {
	value, _ := a.b.Buff(constant.BuffFlagCombo)
	if value <= 0 {
		return combo{}, false
	}
	for id, level := range a.b.Skills {
		if traitOf(id).advanced == 0 || level <= 0 {
			continue
		}
		c, ok := comboOf(a.wz, id, func(skill uint32) int { return int(a.b.Skills[skill]) })
		c.orbs = int(value) - 1
		return c, ok
	}
	return combo{}, false
}

// comboOf is the orbs of Combo Attack id with the skills at levels, none of them held: Advanced Combo raises the most
// and how fast they come and, once Combo Attack is at its cap, the percent.
func comboOf(resources *wz.Resources, id uint32, levels func(skill uint32) int) (combo, bool) {
	at := func(id uint32) *wz.SkillLevelData {
		if sk := resources.Skills[id]; sk != nil && levels(id) > 0 {
			return sk.LevelData[levels(id)]
		}
		return nil
	}
	data := at(id)
	if data == nil {
		return combo{}, false
	}
	c := combo{data: data, level: levels(id), most: data.X}
	if adv := at(uint32(traitOf(id).advanced)); adv != nil {
		c.most, c.double = adv.X, float64(adv.Prop)/100
		if c.level >= resources.Skills[id].MaxLevel {
			c.data = adv
		}
	}
	return c, true
}

// mean is the percent the orbs give an attack over a round from one orb to the most held, as the bot spends them all
// on a finisher and gathers them again (spends).
func (c combo) mean() float64 {
	sum := 0.0
	for orbs := 1; orbs <= c.most; orbs++ {
		sum += c.percent(orbs, false)
	}
	return sum / float64(max(c.most, 1))
}

// percent is the damage percent the orbs held give an attack, a finisher's or another's.
func (c combo) percent(orbs int, finisher bool) float64 {
	return c.data.ComboPercent(c.level, orbs, finisher)
}

// spends reports whether a finisher worth fin a swing that takes finTook seconds should spend the orbs now rather
// than the attack worth main a swing that takes mainTook go on, both as the orbs held stand. A finisher leaves no orb,
// and every attack until they come back again is weaker, so one swing is not the measure: the bot spends at the orb
// count whose round, the attacks that bring the orbs back and the finisher that spends them, does the most a second,
// and never when keeping them all does more.
func (c combo) spends(main, mainTook, fin, finTook float64) bool {
	if main <= 0 || mainTook <= 0 {
		return true
	}
	mainBase := main / c.percent(c.orbs, false)
	finBase := fin / c.percent(c.orbs, true)
	best, at := mainBase*c.percent(c.most, false)/mainTook, c.most+1
	for k := 1; k <= c.most; k++ {
		done := make([]float64, c.most+1)
		took := make([]float64, c.most+1)
		for o := c.most; o >= 0; o-- {
			if o >= k {
				done[o], took[o] = finBase*c.percent(o, true), finTook
				continue
			}
			one, two := min(o+1, c.most), min(o+2, c.most)
			done[o] = mainBase*c.percent(o, false) + (1-c.double)*done[one] + c.double*done[two]
			took[o] = mainTook + (1-c.double)*took[one] + c.double*took[two]
		}
		if rate := done[0] / took[0]; rate > best {
			best, at = rate, k
		}
	}
	return c.orbs >= at
}
