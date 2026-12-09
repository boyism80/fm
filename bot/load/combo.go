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
	base, advanced, capLevel := constant.SkillComboAttack, constant.SkillAdvancedCombo, 30
	if a.b.Class >= uint16(constant.ClassNoblesse) {
		base, advanced, capLevel = constant.SkillComboAttackCygnus, constant.SkillAdvancedComboCygnus, 20
	}
	data := a.skill(uint32(base))
	if data == nil {
		return combo{}, false
	}
	level := int(a.b.Skills[uint32(base)])
	c := combo{data: data, level: level, orbs: int(value) - 1, most: data.X}
	if adv := a.skill(uint32(advanced)); adv != nil {
		c.most, c.double = adv.X, float64(adv.Prop)/100
		if level >= capLevel {
			c.data = adv
		}
	}
	return c, true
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
