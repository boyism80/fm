package load

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
)

// The four stats by the names the admin commands take, and the stat each raises with an ability point.
var (
	statNames = []string{"힘", "덱스", "인트", "럭"}
	statTypes = map[string]constant.Stat{"힘": constant.StatStr, "덱스": constant.StatDex, "인트": constant.StatInt, "럭": constant.StatLuk}
)

// Replies of the admin commands that mark each setup step done.
const (
	initDone       = "봇초기화 완료"
	playerModeDone = "플레이어 모드: enabled"
)

// prepare makes the bot the character of its profile through the admin commands the integration bots use:
// level, class, meso, items, and the quests that open the shops of its level (World.openers) first; stats, skills,
// and worn equipment once the items are in; and last the player mode, so the server judges the bot as it judges a
// player.
func (a *BotActor) prepare() {
	a.outfit()
	items := append(slices.Clone(a.profile.Items), a.carried()...)
	quests := []string{"-"}
	if done := a.brain.world.openers(int(a.profile.Level)); len(done) > 0 {
		quests = quests[:0]
		for _, id := range done {
			quests = append(quests, fmt.Sprintf("%d:2", id))
		}
	}
	a.say(fmt.Sprintf("/봇초기화 %d %d %d %s %s", a.profile.Level, a.profile.Class, a.profile.Meso, strings.Join(items, ","), strings.Join(quests, ",")))
}

// carried is what the bot carries on top of its gear and supplies, as the admin command's item:count entries: what the
// profile names and the food its pet's hunger takes in kitFoodTime. The pet comes from the cash shop (cashShop).
func (a *BotActor) carried() []string {
	hunger := float64(a.wz.Items[kitPet].(*wz.Pet).Hungry) * kitFoodTime.Seconds() / constant.PetHungerInterval.Seconds()
	foods := int(math.Ceil(hunger / float64(a.wz.Items[kitPetFood].(*wz.Consume).PetFood.Fullness)))
	return append(slices.Clone(a.profile.Carry), fmt.Sprintf("%d:%d", kitPetFood, foods))
}

func (a *BotActor) setupStep(message string) {
	switch {
	case strings.Contains(message, initDone):
		a.build()
	case strings.Contains(message, playerModeDone):
		a.ready = true
	}
}

// build gives the character the stats a player of its class would have put its points in, its skills, and
// wears every equipment item it carries, then sends it to the town it starts in.
func (a *BotActor) build() {
	main, _, hp, mp := a.growth()
	var gear []uint32
	for slot, item := range a.b.Items[constant.InventoryTypeEquipment] {
		if slot > 0 {
			gear = append(gear, item.ItemID)
		}
	}
	stats := a.statFloors(int(a.profile.Level), gear)
	stats[main] = a.mainStat(int(a.profile.Level))
	for name, value := range stats {
		if name != main {
			stats[main] -= value
		}
	}
	for _, name := range statNames {
		a.say(fmt.Sprintf("/%s바꾸기 %d", name, stats[name]))
	}
	bonusHP, bonusMP := a.grown()
	a.say(fmt.Sprintf("/체력바꾸기 %d", hp+bonusHP))
	a.say(fmt.Sprintf("/마력바꾸기 %d", mp+bonusMP))
	for _, entry := range a.profile.Skills {
		id, level, ok := strings.Cut(entry, ":")
		if ok {
			a.say(fmt.Sprintf("/스킬레벨 %s %s", id, level))
		}
	}
	var worn []wz.Equipment
	for slot, item := range a.b.Items[constant.InventoryTypeEquipment] {
		if slot <= 0 {
			continue
		}
		model, ok := a.wz.Items[item.ItemID].(wz.Equipment)
		if !ok || len(model.GetParts()) == 0 {
			continue
		}
		_ = a.b.Send(&request.MoveItem{InventoryType: constant.InventoryTypeEquipment, Source: slot, Dest: int16(model.GetParts()[0]), Count: 1})
		worn = append(worn, model)
	}
	// Each worn item takes the scrolls the bot carries for its kind, up to its upgrade slots; the server rolls each as
	// it rolls a player's.
	left := make(map[int16]int)
	for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
		if slot > 0 && item.ItemID/10000 == 204 {
			left[slot] = int(item.Count)
		}
	}
	for _, model := range worn {
		chances := int(model.GetEnhanceChance())
		for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
			if left[slot] == 0 || item.ItemID/100%100 != model.GetID()/10000%100 {
				continue
			}
			for ; chances > 0 && left[slot] > 0; chances-- {
				_ = a.b.Send(&request.EnhanceEquipment{Tick: a.tick32(), ScrollSlot: slot, TargetSlot: int16(model.GetParts()[0])})
				left[slot]--
			}
		}
	}
	if a.profile.Map != 0 {
		a.say(fmt.Sprintf("/맵이동 %d", a.profile.Map))
	}
	a.session()
}

// session asks for the admin modes the server keeps for the connection only, and so again after each server change:
// invincible if the profile is, and last the player mode, whose reply makes the bot ready.
func (a *BotActor) session() {
	if a.profile.Invincible {
		a.say("/무적")
	}
	a.say("/플레이어모드")
}

// growth is where the line puts its ability points and how far its HP and MP grow by its level, as the game's level-up
// hook grows them: at each level the line's range, here its mean, and a tenth of the INT the character had then on MP,
// at most maxHPMP.
func (a *BotActor) growth() (main, second string, hp, mp int) {
	line := lineOf(int(a.profile.Class))
	hp, mp = 50, 5
	for level := 1; level < int(a.profile.Level); level++ {
		intl := 4
		if line.main == "인트" {
			intl = a.mainStat(level)
		}
		hp, mp = hp+line.hp, mp+line.mp+intl/10
	}
	return line.main, line.second, min(hp, maxHPMP), min(mp, maxHPMP)
}

// maxHPMP is the most HP and MP the level-up hook grows (MAX_HP_MP).
const maxHPMP = 30000

// mainStat is the main stat of the build at the level: every ability point on it.
func (a *BotActor) mainStat(level int) int {
	return 25 + 5*(level-1)
}

// grown is the max HP and MP the growth skills of the profile added: their x at each level since the advancement that
// teaches them (10 for the first, 30 for the second, 70 for the third), twice over for MP as the level-up hook adds it.
func (a *BotActor) grown() (hp, mp int) {
	for _, entry := range a.profile.Skills {
		id, level, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		skill, _ := strconv.Atoi(id)
		n, _ := strconv.Atoi(level)
		sk := a.wz.Skills[uint32(skill)]
		if sk == nil {
			continue
		}
		data, ok := sk.LevelData[n]
		if !ok {
			continue
		}
		job := skill / 10000
		since := 10
		switch {
		case job%100 == 0:
		case job%10 == 0:
			since = 30
		default:
			since = 70
		}
		gain := data.X * max(int(a.profile.Level)-since, 0)
		switch traitOf(uint32(skill)).gives {
		case giftHP:
			hp += gain
		case giftMP:
			mp += 2 * gain
		}
	}
	return hp, mp
}

// statFloors is the least the character keeps each stat at: the second stat of its build at 4 + level, and every
// stat at what the gear it wears asks for, as the server lets it wear nothing it falls short of. The rest of its
// points go on the main stat.
func (a *BotActor) statFloors(level int, gear []uint32) map[string]int {
	_, second, _, _ := a.growth()
	floors := map[string]int{"힘": 4, "덱스": 4, "인트": 4, "럭": 4}
	floors[second] = 4 + level
	for _, id := range gear {
		model, ok := a.wz.Items[id].(wz.Equipment)
		if !ok {
			continue
		}
		req := model.GetRequired()
		for name, value := range map[string]uint16{"힘": req.Str, "덱스": req.Dex, "인트": req.Int, "럭": req.Luk} {
			floors[name] = max(floors[name], int(value))
		}
	}
	return floors
}

func (a *BotActor) say(text string) {
	_ = a.b.Send(&request.NormalChat{Message: text})
}
