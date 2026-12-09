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

// armorCategories are the armor a kit wears, by item category: cap, earrings, top, overall, pants, shoes, gloves and
// cape. A kit wears an overall in place of top and pants when it is the newer gear.
var armorCategories = []uint32{100, 103, 104, 105, 106, 107, 108, 110}

// The level each advancement comes at, and the first-job level of a magician.
var advanceLevels = []int{10, 30, 70, 120}

// outfit fills what the profile leaves out as a player of its class and level would carry: the newest weapon and armor
// it can wear, each with the upgrade slots worth of the scroll that adds most for its class, the skills its SP buys,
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
	gear := a.gear()
	for _, eq := range gear {
		add(eq.GetID(), 1)
	}
	for _, eq := range gear {
		add(a.bestScroll(eq), int(eq.GetEnhanceChance()))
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
		if group, ok := capsules[constant.SkillID(id)]; ok {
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
	switch a.kitWeaponType() {
	case 45:
		add(2060000, 2000)
	case 46:
		add(2061000, 2000)
	}
	for _, id := range order {
		a.profile.Items = append(a.profile.Items, fmt.Sprintf("%d:%d", id, counts[id]))
	}
	// Stars and bullets recharge only up to their capacity, each in a slot of its own: the kit fills slots of them, as
	// many as the bot carries out to the field.
	var ammo uint32
	switch a.kitWeaponType() {
	case 47:
		ammo = 2070000
	case 49:
		ammo = 2330000
	}
	if model := a.wz.Items[ammo]; model != nil {
		full := int(model.GetCapacity())
		for range (kitAmmo + full - 1) / full {
			a.profile.Items = append(a.profile.Items, fmt.Sprintf("%d:%d", ammo, full))
		}
	}
}

// kitAmmo is how many stars or bullets the kit gives at least.
const kitAmmo = 1000

// branch is the profile's class line: 1 warrior, 2 magician, 3 bowman, 4 thief, 5 pirate, 0 beginner.
func (a *BotActor) branch() int {
	return int(a.profile.Class) % 1000 / 100
}

// kitWeaponType is the weapon type the profile's class fights with; magicians take a wand or a staff, whichever is
// better.
func (a *BotActor) kitWeaponType() int {
	c := int(a.profile.Class)
	second := c % 100 / 10
	switch a.branch() {
	case 1:
		switch {
		case c/100 == 21:
			return 44
		case second == 3:
			return 43
		case second == 0:
			return 30
		}
		return 40
	case 3:
		if second == 2 {
			return 46
		}
		return 45
	case 4:
		if second == 2 {
			return 33
		}
		return 47
	case 5:
		if second == 2 {
			return 49
		}
		return 48
	}
	return 30
}

// kitWeight is what a stat point of the gear is worth to the class: attack most, then its main and second stat.
func (a *BotActor) kitWeight(ab wz.AbilityStats) float64 {
	main, second, _, _ := a.growth()
	stat := map[string]float64{"힘": float64(ab.Str), "덱스": float64(ab.Dex), "인트": float64(ab.Int), "럭": float64(ab.Luk)}
	attack := float64(ab.PAD)
	if a.branch() == 2 {
		attack = float64(ab.MAD)
	}
	return attack*4 + stat[main] + stat[second]*0.4 + float64(ab.ACC)*0.1 + float64(ab.Avoid)*0.05 +
		float64(ab.PDD)*0.05 + float64(ab.MDD)*0.03 + float64(ab.MaxHP)*0.02 + float64(ab.Speed)*0.2 + float64(ab.Jump)*0.1
}

// wearable reports whether the kit's character comes by the item in the world and can wear it: its class and gender,
// its level, and stats it can reach with the points it does not put on its main stat.
func (a *BotActor) wearable(eq wz.Equipment) bool {
	if !a.brain.world.obtainable[eq.GetID()] || eq.GetTraits()&(constant.ItemTraitCash|constant.ItemTraitQuest|constant.ItemTraitPartyQuest) != 0 {
		return false
	}
	req := eq.GetRequired()
	level := int(a.profile.Level)
	if int(req.Level) > level {
		return false
	}
	if flag := 1 << (a.branch() - 1); a.branch() > 0 && req.Class > 0 && req.Class&flag == 0 {
		return false
	}
	if a.branch() == 0 && req.Class > 0 {
		return false
	}
	category := eq.GetID() / 10000
	if gender := eq.GetID() / 1000 % 10; category >= 100 && category <= 110 && gender <= 1 && uint8(gender) != a.b.Gender {
		return false
	}
	main, second, _, _ := a.growth()
	points := 25 + 5*(level-1)
	need := map[string]int{"힘": int(req.Str), "덱스": int(req.Dex), "인트": int(req.Int), "럭": int(req.Luk)}
	for name, value := range need {
		if name != main && name != second && value > 4 {
			return false
		}
	}
	return need[second] <= 4+level+level/2 && need[main]+max(need[second], 4+level)+8 <= points
}

// newer reports whether equipment p is gear to wear over q: the higher required level, then what it adds for the
// class.
func (a *BotActor) newer(p, q wz.Equipment) bool {
	if p.GetRequired().Level != q.GetRequired().Level {
		return p.GetRequired().Level > q.GetRequired().Level
	}
	return a.kitWeight(p.GetAbility()) > a.kitWeight(q.GetAbility())
}

// gear is the newest weapon and armor the kit's character can wear, one item each part.
func (a *BotActor) gear() []wz.Equipment {
	weapons := []int{a.kitWeaponType()}
	if a.branch() == 2 {
		weapons = []int{37, 38}
	}
	best := make(map[uint32]wz.Equipment)
	for id, model := range a.wz.Items {
		eq, ok := model.(wz.Equipment)
		if !ok || !a.wearable(eq) {
			continue
		}
		category := id / 10000
		key := category
		switch {
		case slices.Contains(armorCategories, category):
		case category >= 130 && category < 150 && slices.Contains(weapons, int(category-100)):
			key = 130
		default:
			continue
		}
		if old, ok := best[key]; !ok || a.newer(eq, old) {
			best[key] = eq
		}
	}
	if overall, ok := best[105]; ok {
		top, pants := best[104], best[106]
		if (top == nil || overall.GetRequired().Level >= top.GetRequired().Level) && (pants == nil || overall.GetRequired().Level >= pants.GetRequired().Level) {
			delete(best, 104)
			delete(best, 106)
		} else {
			delete(best, 105)
		}
	}
	keys := make([]uint32, 0, len(best))
	for key := range best {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	gear := make([]wz.Equipment, 0, len(keys))
	for _, key := range keys {
		gear = append(gear, best[key])
	}
	return gear
}

// bestScroll is the scroll for the equipment that adds most for the class on average: what a success adds times its
// odds, of the scrolls a player comes by that never destroy the item.
func (a *BotActor) bestScroll(eq wz.Equipment) uint32 {
	if eq.GetEnhanceChance() == 0 {
		return 0
	}
	category := eq.GetID() / 10000 % 100
	var best uint32
	var bestWorth float64
	for id, model := range a.wz.Items {
		sc, ok := model.(*wz.Consume)
		if !ok || id/10000 != 204 || id/100%100 != category || !a.brain.world.obtainable[id] || sc.GetTraits()&constant.ItemTraitCash != 0 {
			continue
		}
		if sc.ScrollSuccess <= 0 || sc.ScrollCursed > 0 || sc.ScrollRecover > 0 || sc.ScrollRandStat > 0 || sc.ScrollFlag != 0 || sc.ScrollReqRUC > 0 || len(sc.ScrollReqs) > 0 {
			continue
		}
		gain := wz.AbilityStats{
			BasicStats: wz.BasicStats{Str: uint16(max(sc.ScrollIncStr, 0)), Dex: uint16(max(sc.ScrollIncDex, 0)), Int: uint16(max(sc.ScrollIncInt, 0)), Luk: uint16(max(sc.ScrollIncLuk, 0))},
			PAD:        uint16(max(sc.ScrollIncPAD, 0)), MAD: uint16(max(sc.ScrollIncMAD, 0)), PDD: uint16(max(sc.ScrollIncPDD, 0)), MDD: uint16(max(sc.ScrollIncMDD, 0)),
			ACC: uint16(max(sc.ScrollIncACC, 0)), Avoid: uint16(max(sc.ScrollIncAvoid, 0)), Speed: uint16(max(sc.ScrollIncSpeed, 0)), Jump: uint16(max(sc.ScrollIncJump, 0)),
			MaxHP: uint16(max(sc.ScrollIncMaxHP, 0)), MaxMP: uint16(max(sc.ScrollIncMaxMP, 0)),
		}
		worth := a.kitWeight(gain) * float64(sc.ScrollSuccess) / 100
		if worth > bestWorth || worth == bestWorth && id < best {
			best, bestWorth = id, worth
		}
	}
	return best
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
		if gain > bestGain || gain == bestGain && price < bestPrice {
			best, bestGain, bestPrice = id, gain, price
		}
	}
	return best, bestGain
}

// learn spends the SP the profile's class has at its level as a player puts it, a point at a time as each level and
// advancement gives it, on what the skill plan picks. The kit reads every mastery book: it has every fourth-job skill
// of its line, the ones it put no SP in at level 0.
func (a *BotActor) learn() []string {
	weapons := []int{a.kitWeaponType()}
	if a.branch() == 2 {
		weapons = []int{37, 38}
	}
	line := classLine(int(a.profile.Class))
	first := advanceLevels[0]
	if a.branch() == 2 {
		first = 8
	}
	plan := skillPlan{wz: a.wz, weapons: weapons, levels: make(map[uint32]int), casts: a.brain.casts}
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
		if next := tier + 1; next < len(line) && (next == 0 && level == first || next > 0 && level == advanceLevels[next]) {
			tier = next
			plan.class = constant.ClassType(line[tier])
			sp++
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

// criticalBuffs raise the critical chance and damage of every hit of the party by their x and y (the skills' scripts,
// BuffFlag.SharpEyes).
var criticalBuffs = []constant.SkillID{constant.SkillSharpEyes, constant.SkillSharpEyes3221002}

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
	case sk.Passive && d.Mastery > 0 || !sk.Attack && d.Damage > 0 && d.Prop == 0 || slices.Contains(criticalBuffs, constant.SkillID(sk.ID)):
		return rankRaise
	case !sk.Passive && d.Time > 0:
		return rankBuff
	case sk.Passive:
		return rankPassive
	}
	return rankOther
}
