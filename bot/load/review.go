package load

import (
	"fmt"
	"math"
	"strings"

	"github.com/boyism80/fm/types"
)

// reviewCasts is the most attacks the review plays from a place.
const reviewCasts = 100

// review records in the combat record how the attack the hunt makes from me stands against the others it has: for
// each, the exp a second the bot earns making that attack now and then the best one attack over and over, its MP at
// the brain's price, until it has killed every mob the attacks reach, turning each time to the side it takes more HP
// from, on the mobs as they stand now. A crowd attack that wears a crowd down for another attack to finish counts as
// the kills it leads to, and a crowd attack the hunt makes on one or two mobs, or a strike on one where a crowd attack
// takes them all, shows as exp a second lost against the best.
func (e *huntExec) review(a *BotActor, me types.Point[int16], skill uint32) {
	s := a.stats()
	var usable []uint32
	for _, skill := range a.attacks() {
		if a.swings(skill, purse{hp: int(a.b.HP), mp: int(a.b.MaxMP)}, false) {
			usable = append(usable, skill)
		}
	}
	var plans []string
	var rate, ideal float64
	best := skill
	for _, first := range usable {
		r, kills, then := 0.0, 0, first
		for _, next := range usable {
			exp, seconds, n := e.clear(a, s, me, first, next)
			if seconds > 0 && exp/seconds > r {
				r, kills, then = exp/seconds, n, next
			}
		}
		plans = append(plans, fmt.Sprintf("%d>%d:%.0f/%d", first, then, r, kills))
		if first == skill {
			rate = r
		}
		if r > ideal {
			best, ideal = first, r
		}
	}
	if ideal <= 0 {
		return
	}

	a.metrics.reviewed(rate, ideal)
	a.combatLog.write(fmt.Sprintf("%s %s choice chose=%d best=%d loss=%.0f%% plans=%s map=%d at=(%d,%d)",
		a.now.Format("15:04:05.000"), a.b.Name, skill, best, (1-rate/ideal)*100, strings.Join(plans, ","), a.b.Map, me.X, me.Y))
}

// clear plays from me attack first once and then attack then until every mob they reach is dead or reviewCasts went
// out, each turned to the side it takes more HP from, on the mobs as they stand now: the exp of the kills, the seconds
// of the attacks with their MP at the brain's price, and how many mobs died.
func (e *huntExec) clear(a *BotActor, s charStats, me types.Point[int16], first, then uint32) (exp, seconds float64, kills int) {
	hp := make(map[uint32]float64)
	dead := make(map[uint32]bool)
	left := func(oid uint32) float64 {
		if v, ok := hp[oid]; ok {
			return v
		}
		return a.hpLeft(oid, a.wz.Monsters[a.b.Mobs[oid].MobId])
	}
	skill := first
	for range reviewCasts {
		limit := a.mobCount(skill)
		var targets []uint32
		var damages []float64
		taken := 0.0
		for _, side := range []bool{false, true} {
			area, ok := a.meanArea(skill, s, me, side)
			if !ok {
				continue
			}
			hits := e.reached(a, skill, area, me, arrival{}, dead)
			hits = hits[:min(len(hits), limit)]
			dmgs := make([]float64, len(hits))
			sum := 0.0
			for i, oid := range hits {
				dmgs[i] = s.worth(a, a.foe(oid), skill, i, len(hits), math.Inf(1))
				sum += math.Min(dmgs[i], left(oid))
			}
			if sum > taken {
				targets, damages, taken = hits, dmgs, sum
			}
		}
		if len(targets) == 0 {
			break
		}
		seconds += a.attackTime(skill, a.meanDelay(skill, s), len(targets)).Seconds() +
			e.act.MPTime*float64(a.mpCost(skill)) + e.act.HPTime*float64(a.hpCost(skill))
		for i, oid := range targets {
			hp[oid] = left(oid) - damages[i]
			if hp[oid] <= 0 {
				dead[oid] = true
				exp += float64(a.wz.Monsters[a.b.Mobs[oid].MobId].EXP)
				kills++
			}
		}
		skill = then
	}
	return exp, seconds, kills
}
