package load

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
)

var (
	statNames = []string{"힘", "덱스", "인트", "럭"}
	statTypes = map[string]constant.Stat{"힘": constant.StatStr, "덱스": constant.StatDex, "인트": constant.StatInt, "럭": constant.StatLuk}
)

const (
	initDone       = "봇초기화 완료"
	playerModeDone = "플레이어 모드: enabled"
)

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

func (a *BotActor) build() {
	main, _, hp, mp := a.growth()
	var gear []uint32
	for _, entry := range a.profile.Items {
		id, count, _ := strings.Cut(entry, ":")
		n, _ := strconv.Atoi(id)
		if _, ok := a.wz.Items[uint32(n)].(wz.Equipment); !ok {
			continue
		}
		copies, err := strconv.Atoi(count)
		if err != nil {
			copies = 1
		}
		for range copies {
			gear = append(gear, uint32(n))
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
	// The gear goes on in wearOrder, as statFloors counts it; an item that fits several parts, as a ring, goes to the
	// first of them still empty.
	slots := make(map[uint32][]int16)
	for slot, item := range a.b.Items[constant.InventoryTypeEquipment] {
		if slot > 0 {
			slots[item.ItemID] = append(slots[item.ItemID], slot)
		}
	}
	worn := make(map[constant.EquipmentPartsType]wz.Equipment)
	for _, id := range a.wearOrder(gear) {
		if len(slots[id]) == 0 {
			continue
		}
		slot := slots[id][0]
		slots[id] = slots[id][1:]
		model := a.wz.Items[id].(wz.Equipment)
		for _, part := range model.GetParts() {
			if worn[part] == nil {
				worn[part] = model
				_ = a.b.Send(&request.MoveItem{InventoryType: constant.InventoryTypeEquipment, Source: slot, Dest: int16(part), Count: 1})
				break
			}
		}
	}
	left := make(map[int16]int)
	for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
		if slot > 0 && item.ItemID/10000 == 204 {
			left[slot] = int(item.Count)
		}
	}
	for part, model := range worn {
		chances := int(model.GetEnhanceChance())
		for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
			if left[slot] == 0 || item.ItemID/100%100 != model.GetID()/10000%100 {
				continue
			}
			for ; chances > 0 && left[slot] > 0; chances-- {
				_ = a.b.Send(&request.EnhanceEquipment{Tick: a.tick32(), ScrollSlot: slot, TargetSlot: int16(part)})
				left[slot]--
			}
		}
	}
	if a.profile.Map != 0 {
		a.say(fmt.Sprintf("/맵이동 %d", a.profile.Map))
	}
	a.session()
}

func (a *BotActor) session() {
	if a.profile.Invincible {
		a.say("/무적")
	}
	a.say("/플레이어모드")
}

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

const maxHPMP = 30000

func (a *BotActor) mainStat(level int) int {
	return 25 + 5*(level-1)
}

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

func (a *BotActor) statFloors(level int, gear []uint32) map[string]int {
	main, second, _, _ := a.growth()
	floors := map[string]int{"힘": 4, "덱스": 4, "인트": 4, "럭": 4}
	worn := make(map[string]int)
	for _, id := range a.wearOrder(gear) {
		model := a.wz.Items[id].(wz.Equipment)
		req, ab := model.GetRequired(), model.GetAbility()
		for name, value := range map[string]uint16{"힘": req.Str, "덱스": req.Dex, "인트": req.Int, "럭": req.Luk} {
			floors[name] = max(floors[name], int(value)-worn[name])
		}
		worn["힘"], worn["덱스"], worn["인트"], worn["럭"], worn["명중"] = worn["힘"]+int(ab.Str), worn["덱스"]+int(ab.Dex), worn["인트"]+int(ab.Int), worn["럭"]+int(ab.Luk), worn["명중"]+int(ab.ACC)
	}
	line := lineOf(int(a.profile.Class))
	if weaponOf(line.weapons[0]).casts {
		return floors
	}
	need := a.aimFloor(level)
	points := 25 + 5*(level-1)
	stat := func(name string) float64 {
		if name == main {
			others := 0
			for n, v := range floors {
				if n != main {
					others += v
				}
			}
			return float64(points - others + worn[name])
		}
		return float64(floors[name] + worn[name])
	}
	acc := line.accDex*stat("덱스") + line.accLuk*stat("럭") + float64(worn["명중"])
	per := map[string]float64{"덱스": line.accDex, "럭": line.accLuk}[second]
	if acc < need && per > 0 {
		floors[second] += int(math.Ceil((need - acc) / per))
	}
	return floors
}

func (a *BotActor) aimFloor(level int) float64 {
	var mobs []*wz.Mob
	top := 0
	for _, g := range a.brain.world.grounds {
		for id := range g.mobs {
			if mob := a.wz.Monsters[id]; mob != nil && !mob.Boss && int(mob.Level) <= level {
				mobs = append(mobs, mob)
				top = max(top, int(mob.Level))
			}
		}
	}
	most := 0
	for _, mob := range mobs {
		if int(mob.Level) >= top-20 {
			most = max(most, int(mob.EVA))
		}
	}
	return math.Ceil(float64(most) * 255 / 70)
}

func (a *BotActor) wearOrder(gear []uint32) []uint32 {
	asks := func(id uint32) int {
		model, ok := a.wz.Items[id].(wz.Equipment)
		if !ok {
			return -1
		}
		req := model.GetRequired()
		return int(req.Str) + int(req.Dex) + int(req.Int) + int(req.Luk)
	}
	order := slices.DeleteFunc(slices.Clone(gear), func(id uint32) bool { return asks(id) < 0 })
	slices.SortStableFunc(order, func(x, y uint32) int { return cmp.Or(cmp.Compare(asks(x), asks(y)), cmp.Compare(x, y)) })
	return order
}

func (a *BotActor) say(text string) {
	_ = a.b.Send(&request.NormalChat{Message: text})
}
