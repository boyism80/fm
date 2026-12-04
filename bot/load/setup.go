package load

import (
	"fmt"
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
// level, class, meso, and items first; stats, skills, and worn equipment once the items are in; and last the
// player mode, so the server judges the bot as it judges a player.
func (a *BotActor) prepare() {
	items := "-"
	if len(a.profile.Items) > 0 {
		items = strings.Join(a.profile.Items, ",")
	}
	a.say(fmt.Sprintf("/봇초기화 %d %d %d %s", a.profile.Level, a.profile.Class, a.profile.Meso, items))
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
	stats[main] = 25 + 5*(int(a.profile.Level)-1)
	for name, value := range stats {
		if name != main {
			stats[main] -= value
		}
	}
	for _, name := range statNames {
		a.say(fmt.Sprintf("/%s바꾸기 %d", name, stats[name]))
	}
	a.say(fmt.Sprintf("/체력바꾸기 %d", hp))
	a.say(fmt.Sprintf("/마력바꾸기 %d", mp))
	for _, entry := range a.profile.Skills {
		id, level, ok := strings.Cut(entry, ":")
		if ok {
			a.say(fmt.Sprintf("/스킬레벨 %s %s", id, level))
		}
	}
	for slot, item := range a.b.Items[constant.InventoryTypeEquipment] {
		if slot <= 0 {
			continue
		}
		model, ok := a.wz.Items[item.ItemID].(wz.Equipment)
		if !ok || len(model.GetParts()) == 0 {
			continue
		}
		_ = a.b.Send(&request.MoveItem{InventoryType: constant.InventoryTypeEquipment, Source: slot, Dest: int16(model.GetParts()[0]), Count: 1})
	}
	if a.profile.Map != 0 {
		a.say(fmt.Sprintf("/맵이동 %d", a.profile.Map))
	}
	a.say("/플레이어모드")
}

// growth is where the class puts its ability points and how far its HP and MP grow by its level.
func (a *BotActor) growth() (main, second string, hp, mp int) {
	n := int(a.profile.Level) - 1
	switch {
	case a.isClass(1):
		return "힘", "덱스", 50 + 24*n, 5 + 4*n
	case a.isClass(2):
		return "인트", "럭", 50 + 10*n, 5 + 22*n
	case a.isClass(3):
		return "덱스", "힘", 50 + 20*n, 5 + 14*n
	case a.isClass(4):
		return "럭", "덱스", 50 + 20*n, 5 + 14*n
	case a.isClass(5) && int(a.b.Class)%1000/10 == 51:
		return "힘", "덱스", 50 + 37*n, 5 + 18*n
	case a.isClass(5) && int(a.b.Class)%1000/10 == 52:
		return "덱스", "힘", 50 + 20*n, 5 + 18*n
	case a.isClass(5):
		return "힘", "덱스", 50 + 20*n, 5 + 18*n
	}
	return "힘", "덱스", 50 + 12*n, 5 + 10*n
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
