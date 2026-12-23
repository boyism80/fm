package load

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// kitDrinks is how many drinks (bag.drinks) of HP and MP potions a kit starts with, the supply the brain carries out.
const kitDrinks = 40

// armorCategories are the armor a kit wears, by item category: cap, face and eye accessories, earrings, top, overall,
// pants, shoes, gloves, shield, cape, rings, pendant, belt and medal.
var armorCategories = []uint32{100, 101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112, 113, 114}

// outfit fills what the profile leaves out as a player of its class and level would carry: the weapon and armor its
// wealth buys, each with its upgrade slots worth of a scroll (gear), the skills its SP buys,
// the items those skills use, potions, return scrolls and what its weapon shoots. A profile that names items or
// skills keeps them.
func (a *BotActor) outfit() {
	if len(a.profile.Skills) == 0 {
		a.profile.Skills = a.learn()
	}
	if len(a.profile.Items) > 0 {
		return
	}
	var order []uint32
	counts := make(map[uint32]int)
	add := func(id uint32, n int) {
		if id == 0 || n <= 0 {
			return
		}
		if counts[id] == 0 {
			order = append(order, id)
		}
		counts[id] += n
	}
	costs, budget := a.costs(), a.budget()
	gear, spent := a.gear(costs, budget)
	for _, f := range gear {
		add(f.eq.GetID(), 1)
	}
	for _, f := range gear {
		add(f.scroll.id, int(f.eq.GetEnhanceChance()))
	}
	for _, entry := range a.profile.Skills {
		var id uint32
		var level int
		if _, err := fmt.Sscanf(entry, "%d:%d", &id, &level); err != nil {
			continue
		}
		sk := a.wz.Skills[id]
		if sk == nil {
			continue
		}
		if d := sk.GetLevelData(level); d != nil && d.ItemCon > 0 && counts[uint32(d.ItemCon)] == 0 {
			add(uint32(d.ItemCon), 200)
		}
		if group := traitOf(id).capsule; group != 0 {
			add(group*1000, 800)
		}
	}
	_, _, hp, mp := a.growth()
	bonusHP, bonusMP := a.grown()
	for _, p := range []struct {
		stat string
		max  int
		line float64
	}{{"hp", hp + bonusHP, 0.5}, {"mp", mp + bonusMP, 0.3}} {
		id, gain := a.kitPotion(p.stat, float64(p.max)*(1-p.line))
		if id != 0 {
			add(id, int(math.Ceil(kitDrinks*float64(p.max)*(1-p.line)/gain)))
		}
	}
	add(2030000, 3)
	weapon := weaponOf(lineOf(int(a.profile.Class)).weapons[0])
	if weapon.shoots() && !weapon.recharges {
		add(weapon.plain, 2000)
	}
	for _, id := range order {
		a.profile.Items = append(a.profile.Items, fmt.Sprintf("%d:%d", id, counts[id]))
	}
	// Stars and bullets recharge only up to their capacity, each in a slot of its own: the kit fills slots of them, as
	// many as the bot carries out to the field.
	if thrown := a.thrown(weapon, costs, budget-spent); thrown != nil {
		full := int(thrown.GetCapacity())
		for range (kitAmmo + full - 1) / full {
			a.profile.Items = append(a.profile.Items, fmt.Sprintf("%d:%d", thrown.ID, full))
		}
	}
}

// kitAmmo is how many stars or bullets the kit gives at least.
const kitAmmo = 1000

// kitWeight is what a stat point of the gear is worth to the class: attack most, then its main and second stat.
func (a *BotActor) kitWeight(ab wz.AbilityStats) float64 {
	line := lineOf(int(a.profile.Class))
	stat := map[string]float64{"힘": float64(ab.Str), "덱스": float64(ab.Dex), "인트": float64(ab.Int), "럭": float64(ab.Luk)}
	attack := float64(ab.PAD)
	if weaponOf(line.weapons[0]).casts {
		attack = float64(ab.MAD)
	}
	return attack*4 + stat[line.main] + stat[line.second]*0.4 + float64(ab.ACC)*0.1 + float64(ab.Avoid)*0.05 +
		float64(ab.PDD)*0.05 + float64(ab.MDD)*0.03 + float64(ab.MaxHP)*0.02 + float64(ab.Speed)*0.2 + float64(ab.Jump)*0.1
}

// wearable reports whether the kit's character can wear the item: its class and gender, its level and fame, and stats
// it can reach with the points it does not put on its main stat.
func (a *BotActor) wearable(eq wz.Equipment) bool {
	if eq.GetTraits()&(constant.ItemTraitCash|constant.ItemTraitQuest|constant.ItemTraitPartyQuest) != 0 {
		return false
	}
	req := eq.GetRequired()
	level := int(a.profile.Level)
	if int(req.Level) > level || int32(req.Popularity) > a.b.Population {
		return false
	}
	line := lineOf(int(a.profile.Class))
	if req.Class > 0 && req.Class&line.wears == 0 {
		return false
	}
	category := eq.GetID() / 10000
	if gender := eq.GetID() / 1000 % 10; category >= 100 && category <= 110 && gender <= 1 && uint8(gender) != a.b.Gender {
		return false
	}
	points := 25 + 5*(level-1)
	need := map[string]int{"힘": int(req.Str), "덱스": int(req.Dex), "인트": int(req.Int), "럭": int(req.Luk)}
	for name, value := range need {
		if name != line.main && name != line.second && value > 4 {
			return false
		}
	}
	return need[line.main]+max(need[line.second], 4)+8 <= points
}

// costs is what the kit's character pays for each item it comes by in the world: nothing for a quest's reward, a
// shop's price, for a drop the meso its mob gives over the kills that drop it once, the least of its mobs, and for an
// exchange of a script the meso and the cost of the items it asks, over the count it hands over. An item it asks no
// more of than a quest gives costs nothing; more of it is paid for as bought. An exchange asks
// for items that are themselves exchanged, so the exchanges are priced until no cost falls, once for each exchanged
// item at most: a cost that still falls after that runs round a loop of exchanges that hands over more than it takes.
// What it comes by only at a cost the bot does not read it buys at full wealth alone.
func (a *BotActor) costs() map[uint32]float64 {
	w := a.brain.world
	costs := make(map[uint32]float64)
	take := func(id uint32, cost float64) {
		if old, ok := costs[id]; !ok || cost < old {
			costs[id] = cost
		}
	}
	for id, price := range w.prices {
		take(id, float64(price))
	}
	seen := make(map[uint32]bool)
	for _, m := range a.wz.Maps {
		for _, sp := range m.MobSpawns {
			if seen[sp.ID] {
				continue
			}
			seen[sp.ID] = true
			kill := a.mobDrops(sp.ID)
			for _, d := range a.wz.MobDrops[sp.ID] {
				if d.Item == 0 || d.Prob <= 0 || a.wz.DropQuest(d) != 0 {
					continue
				}
				take(d.Item, kill/min(float64(d.Prob)*w.rates.Drop, 1))
			}
		}
	}
	for pass, fell := 0, true; fell && pass <= len(w.barters); pass++ {
		fell = false
		for id, list := range w.barters {
			for _, b := range list {
				cost, priced := float64(b.meso), b.count > 0
				for item, n := range b.items {
					if n <= w.rewards[item] {
						continue
					}
					c, ok := costs[item]
					priced = priced && ok
					cost += c * float64(n)
				}
				if old, ok := costs[id]; priced && (!ok || cost/float64(b.count) < old) {
					costs[id], fell = cost/float64(b.count), true
				}
			}
		}
	}
	for id := range w.rewards {
		take(id, 0)
	}
	if a.profile.Wealth >= 1 {
		for id := range w.traded {
			take(id, 0)
		}
	}
	return costs
}

// budget is the meso the kit's character spends on its gear: wealth 0.5 spends what hunting to its level earns at the
// server's rates (huntIncome), less wealth less and more more, and wealth 1 has no bound.
func (a *BotActor) budget() float64 {
	x := a.profile.Wealth
	if x >= 1 {
		return math.Inf(1)
	}
	return a.huntIncome() * max(x, 0) / (1 - x)
}

// huntIncome is the meso a player earns hunting to the kit's level: at each level, the exp it takes times what the
// mobs of the ten levels below it drop for each point of exp on average.
func (a *BotActor) huntIncome() float64 {
	ratios := make(map[int][]float64)
	seen := make(map[uint32]bool)
	for _, m := range a.wz.Maps {
		for _, sp := range m.MobSpawns {
			mob := a.wz.Monsters[sp.ID]
			if seen[sp.ID] || mob == nil || mob.Boss || mob.EXP <= 0 || len(a.wz.MobDrops[sp.ID]) == 0 {
				continue
			}
			seen[sp.ID] = true
			ratios[int(mob.Level)] = append(ratios[int(mob.Level)], a.mobDrops(sp.ID)/float64(mob.EXP))
		}
	}
	earned := 0.0
	for level := 1; level < int(a.profile.Level) && level < len(a.wz.ExpTable); level++ {
		sum, n := 0.0, 0
		for l := level - 10; l <= level; l++ {
			for _, r := range ratios[l] {
				sum += r
				n++
			}
		}
		if n > 0 {
			earned += float64(a.wz.ExpTable[level]) * sum / float64(n)
		}
	}
	return earned
}

// fitting is a piece of gear for a part, with the scroll its upgrade slots take, what the two add for the class and
// what they cost.
type fitting struct {
	part   constant.EquipmentPartsType
	eq     wz.Equipment
	scroll scrollPick
	worth  float64
	cost   float64
}

// layouts are the ways the parts go together, as the server lets them: an overall in place of top and pants, a shield
// beside a one-handed weapon only.
var layouts = []func(f fitting) bool{
	func(f fitting) bool { return layoutBody(f, true) && layoutHands(f, true) },
	func(f fitting) bool { return layoutBody(f, true) && layoutHands(f, false) },
	func(f fitting) bool { return layoutBody(f, false) && layoutHands(f, true) },
	func(f fitting) bool { return layoutBody(f, false) && layoutHands(f, false) },
}

func layoutBody(f fitting, overall bool) bool {
	switch {
	case f.part == constant.EquipmentPartsPants:
		return !overall
	case f.part == constant.EquipmentPartsTop:
		return (f.eq.GetEquipmentType() == constant.EquipmentTypeLongcoat) == overall
	}
	return true
}

func layoutHands(f fitting, shield bool) bool {
	switch f.part {
	case constant.EquipmentPartsShield:
		return shield
	case constant.EquipmentPartsWeapon:
		weapon, ok := f.eq.(*wz.Weapon)
		return ok && weapon.TwoHanded != shield
	}
	return true
}

// gear is the weapon and armor the kit's character wears, one item each part: the most they add for the class within
// its budget, of the layouts the one that adds most. It starts from what costs nothing and buys the raise that adds
// most for its meso while the budget lasts.
func (a *BotActor) gear(costs map[uint32]float64, budget float64) ([]fitting, float64) {
	weapons := lineOf(int(a.profile.Class)).weapons
	scrolls := a.scrolls(costs)
	var options []fitting
	for id, model := range a.wz.Items {
		eq, ok := model.(wz.Equipment)
		if !ok || !a.wearable(eq) {
			continue
		}
		cost, ok := costs[id]
		if !ok {
			continue
		}
		category := id / 10000
		if !slices.Contains(armorCategories, category) && !(category >= 130 && category < 150 && slices.Contains(weapons, int(category-100))) {
			continue
		}
		base := a.kitWeight(eq.GetAbility())
		for _, part := range eq.GetParts() {
			options = append(options, fitting{part: part, eq: eq, worth: base, cost: cost})
			for _, sc := range scrolls[category%100] {
				n := float64(eq.GetEnhanceChance())
				if n > 0 {
					options = append(options, fitting{part: part, eq: eq, scroll: sc, worth: base + n*sc.worth, cost: cost + n*sc.cost})
				}
			}
		}
	}
	best, bestWorth := []fitting(nil), -1.0
	for _, fits := range layouts {
		picked, worth := a.buy(slices.DeleteFunc(slices.Clone(options), func(f fitting) bool { return !fits(f) }), budget)
		if worth > bestWorth {
			best, bestWorth = picked, worth
		}
	}
	spent := 0.0
	for _, f := range best {
		spent += f.cost
	}
	return best, spent
}

// thrown is the star or bullet the kit's character throws, of those that recharge at a shop: the one with the most
// attack its level allows and the meso left after its gear buys, nil for a weapon that throws none of them. A shop
// recharges any of them, so it is bought once. The plain one the kit gives as it gives the weapon is the least.
func (a *BotActor) thrown(weapon *weaponKind, costs map[uint32]float64, left float64) *wz.Consume {
	best, ok := a.wz.Items[weapon.plain].(*wz.Consume)
	if !weapon.recharges || !ok {
		return nil
	}
	for id, cost := range costs {
		c, ok := a.wz.Items[id].(*wz.Consume)
		if !ok || !weapon.fires(id) || capsule(id) || c.GetTraits()&constant.ItemTraitRechargeable == 0 ||
			int(c.RequiredLevel) > int(a.profile.Level) || cost > left {
			continue
		}
		if best == nil || c.ScrollIncPAD > best.ScrollIncPAD || c.ScrollIncPAD == best.ScrollIncPAD && costs[id] < costs[best.ID] {
			best = c
		}
	}
	return best
}

// buy picks a fitting for each part within the budget, no item in two parts: the best of what costs nothing, then the
// raise with the most worth for its meso, one at a time, while one fits the budget.
func (a *BotActor) buy(options []fitting, budget float64) ([]fitting, float64) {
	chosen := make(map[constant.EquipmentPartsType]fitting)
	elsewhere := func(f fitting) bool {
		for part, c := range chosen {
			if part != f.part && c.eq.GetID() == f.eq.GetID() {
				return true
			}
		}
		return false
	}
	spent := 0.0
	for {
		var pick fitting
		bestRatio, bestGain := 0.0, 0.0
		for _, f := range options {
			old, had := chosen[f.part]
			gain, paid := f.worth, f.cost
			if had {
				gain, paid = f.worth-old.worth, f.cost-old.cost
			}
			if gain <= 0 || spent+paid > budget || elsewhere(f) {
				continue
			}
			ratio := math.Inf(1)
			if paid > 0 {
				ratio = gain / paid
			}
			if ratio > bestRatio || ratio == bestRatio && (gain > bestGain || gain == bestGain && f.eq.GetID() < pick.eq.GetID()) {
				pick, bestRatio, bestGain = f, ratio, gain
			}
		}
		if bestRatio == 0 {
			break
		}
		spent += pick.cost - chosen[pick.part].cost
		chosen[pick.part] = pick
	}
	parts := slices.Sorted(maps.Keys(chosen))
	gear := make([]fitting, 0, len(chosen))
	worth := 0.0
	for _, part := range parts {
		gear = append(gear, chosen[part])
		worth += chosen[part].worth
	}
	return gear, worth
}

// scrollPick is a scroll, what it adds for the class on average and what a player pays for it.
type scrollPick struct {
	id    uint32
	worth float64
	cost  float64
}

// scrolls are the scrolls for each kind of equipment (its id / 10000 % 100) that add for the class, with what each adds
// on average (what a success adds times its odds) and what it costs (costs), of the scrolls that never destroy the
// item.
func (a *BotActor) scrolls(costs map[uint32]float64) map[uint32][]scrollPick {
	picks := make(map[uint32][]scrollPick)
	for id, model := range a.wz.Items {
		sc, ok := model.(*wz.Consume)
		if !ok || id/10000 != 204 || sc.GetTraits()&constant.ItemTraitCash != 0 {
			continue
		}
		if sc.ScrollSuccess <= 0 || sc.ScrollCursed > 0 || sc.ScrollRecover > 0 || sc.ScrollRandStat > 0 || sc.ScrollFlag != 0 || sc.ScrollReqRUC > 0 || len(sc.ScrollReqs) > 0 {
			continue
		}
		cost, ok := costs[id]
		if !ok {
			continue
		}
		gain := wz.AbilityStats{
			BasicStats: wz.BasicStats{Str: uint16(max(sc.ScrollIncStr, 0)), Dex: uint16(max(sc.ScrollIncDex, 0)), Int: uint16(max(sc.ScrollIncInt, 0)), Luk: uint16(max(sc.ScrollIncLuk, 0))},
			PAD:        uint16(max(sc.ScrollIncPAD, 0)), MAD: uint16(max(sc.ScrollIncMAD, 0)), PDD: uint16(max(sc.ScrollIncPDD, 0)), MDD: uint16(max(sc.ScrollIncMDD, 0)),
			ACC: uint16(max(sc.ScrollIncACC, 0)), Avoid: uint16(max(sc.ScrollIncAvoid, 0)), Speed: uint16(max(sc.ScrollIncSpeed, 0)), Jump: uint16(max(sc.ScrollIncJump, 0)),
			MaxHP: uint16(max(sc.ScrollIncMaxHP, 0)), MaxMP: uint16(max(sc.ScrollIncMaxMP, 0)),
		}
		if worth := a.kitWeight(gain) * float64(sc.ScrollSuccess) / 100; worth > 0 {
			picks[id/100%100] = append(picks[id/100%100], scrollPick{id: id, worth: worth, cost: cost})
		}
	}
	return picks
}

// kitPotion is the shop potion of the stat that gives back the most of what is missing at the drink line, the
// cheapest of those that give it all, and what it gives back.
func (a *BotActor) kitPotion(stat string, missing float64) (uint32, float64) {
	var best uint32
	var bestGain float64
	bestPrice := 0
	for id, price := range a.brain.world.prices {
		c, ok := a.wz.Items[id].(*wz.Consume)
		if !ok || c.MoveTo > 0 {
			continue
		}
		e := c.ActiveEffect
		gain, other := float64(e.HP), e.MP+e.MPRate
		if stat == "mp" {
			gain, other = float64(e.MP), e.HP+e.HPRate
		}
		if gain <= 0 || other != 0 {
			continue
		}
		gain = min(gain, missing)
		if gain > bestGain || gain == bestGain && (price < bestPrice || price == bestPrice && id < best) {
			best, bestGain, bestPrice = id, gain, price
		}
	}
	return best, bestGain
}

// order is the order of SP the profile gives.
func (a *BotActor) order() []skillStep {
	var steps []skillStep
	for _, entry := range a.profile.Order {
		var step skillStep
		if _, err := fmt.Sscanf(entry, "%d:%d", &step.id, &step.level); err == nil {
			steps = append(steps, step)
		}
	}
	return steps
}

// learn spends the SP the profile's class has at its level as a player puts it, a point at a time as each level and
// advancement gives it, on what the skill plan picks for the levels to come, as a bot that levels does (nextSkill): a
// plan made only for the profile's level put a Corsair's fourth-job SP in Maple Warrior and none in Rapid Fire, which
// a Corsair that levels from 120 masters by 130 and earns two thirds more with (docs/bot-history.ko.md 2026-12-17).
// The kit reads every mastery book: it has every fourth-job skill of its line, the ones it put no SP in at level 0.
func (a *BotActor) learn() []string {
	own := lineOf(int(a.profile.Class))
	line, first := classLine(int(a.profile.Class)), own.first
	plan := skillPlan{
		wz: a.wz, until: len(a.wz.ExpTable), weapons: own.weapons, levels: make(map[uint32]int), casts: a.brain.casts,
		times: a.pointTimes(constant.ClassType(a.profile.Class), int(a.profile.Level)), symbol: a.crew.symbol(), order: a.order(),
	}
	sp, tier := 0, -1
	spend := func() {
		for ; sp > 0; sp-- {
			id, ok := plan.next()
			if !ok {
				return
			}
			plan.levels[id]++
		}
	}
	for level := first; level <= int(a.profile.Level); level++ {
		plan.level = level
		if tier >= 0 {
			sp += 3
			spend()
		}
		if next := tier + 1; next < len(line) && (next == 0 && level == first || next > 0 && level == constant.AdvanceLevels[next-1]) {
			tier = next
			plan.class = constant.ClassType(line[tier])
			if given, ok := plan.class.SkillPointLimit(level); ok {
				sp += given
			} else {
				sp++
			}
			spend()
		}
	}
	if tier < 0 {
		return nil
	}
	for _, sk := range plan.pool() {
		if _, ok := plan.levels[sk.ID]; !ok && sk.FourthClass {
			plan.levels[sk.ID] = 0
		}
	}
	ids := slices.Sorted(maps.Keys(plan.levels))
	skills := make([]string, 0, len(ids))
	for _, id := range ids {
		skills = append(skills, fmt.Sprintf("%d:%d", id, plan.levels[id]))
	}
	return skills
}

// classLine is the jobs a class went through, first advancement first: 112 is 100, 110, 111 and 112.
func classLine(class int) []int {
	first := class / 100 * 100
	if first == class {
		return []int{first}
	}
	second := class / 10 * 10
	line := []int{first}
	if second != first {
		line = append(line, second)
	}
	for i := 1; i <= class%10; i++ {
		line = append(line, second+i)
	}
	return line
}

// skillTier is how soon SP goes to a kind of skill the skill plan sees no gain in, the higher the sooner.
type skillTier int

const (
	rankOther skillTier = iota
	rankPassive
	rankBuff
	rankAttack
	// rankRaise is a skill that raises every hit: a mastery, a charge on the weapon, Berserk, Sharp Eyes.
	rankRaise
)

// skillRank is the tier of a skill.
func skillRank(sk *wz.Skill) skillTier {
	d := sk.GetLevelData(sk.MaxLevel)
	if d == nil {
		return rankOther
	}
	switch {
	case sk.Attack && sk.SummonMobCount == 0 && !sk.Meso:
		return rankAttack
	case sk.Passive && d.Mastery > 0 || !sk.Attack && d.Damage > 0 && d.Prop == 0 || traitOf(sk.ID).gives == giftCritical:
		return rankRaise
	case !sk.Passive && d.Time > 0:
		return rankBuff
	case sk.Passive:
		return rankPassive
	}
	return rankOther
}
