package load

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

type combo struct {
	data   *wz.SkillLevelData
	level  int
	orbs   int
	most   int
	double float64
}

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

func (c combo) mean() float64 {
	sum := 0.0
	for orbs := 1; orbs <= c.most; orbs++ {
		sum += c.percent(orbs, false)
	}
	return sum / float64(max(c.most, 1))
}

func (c combo) percent(orbs int, finisher bool) float64 {
	return c.data.ComboPercent(c.level, orbs, finisher)
}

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
