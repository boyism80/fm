package load

import (
	"maps"
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

const (
	kitPet      = 5000000
	kitPetFood  = 2120008
	kitFoodTime = 24 * time.Hour
)

var kitPetSkills = []constant.PetSkill{constant.PetSkillPickupItem, constant.PetSkillDropSweep, constant.PetSkillLongRange, constant.PetSkillPickupAll}

// The pet sweeps for drops once the owner's x stayed 100 ms (VecCtrlPet_DecideInput 0x80373C).
const petStill = 100 * time.Millisecond

// The pet looks for drops within 125 px of the owner, 275 px with long range, at its own height
// (DropPool_FindPetSweepDir 0x4D2013).
const (
	petSweep     = 125
	petSweepLong = 275
)

type pet struct {
	a          *BotActor
	shown      *dto.ActivePet
	body       *bot.Pet
	moved      time.Time
	ownerX     int16
	stillFrom  time.Time
	tries      map[uint32]time.Time
	summoning  bool
	menu       petMenu
	menuOf     uint32
	feeding    bool
	fedAtLevel uint8
	teaching   bool
	taughtFrom constant.PetSkill
}

type petMenu struct {
	foods map[uint32]int
	towns []uint32
}

func newPet(a *BotActor) *pet {
	return &pet{a: a, tries: make(map[uint32]time.Time)}
}

func (p *pet) item() (bot.ItemSlot, bool) {
	a := p.a
	if a.b.Pet == nil {
		return bot.ItemSlot{}, false
	}
	for _, it := range a.b.Items[constant.InventoryTypeCash] {
		if it.Serial == a.b.Pet.SN {
			return it, true
		}
	}
	return bot.ItemSlot{}, false
}

func (p *pet) carried() (int16, *wz.Pet, bool) {
	var first int16
	var found *wz.Pet
	for slot, it := range p.a.b.Items[constant.InventoryTypeCash] {
		if model, ok := p.a.wz.Items[it.ItemID].(*wz.Pet); ok && (found == nil || slot < first) {
			first, found = slot, model
		}
	}
	return first, found, found != nil
}

func (p *pet) foods() (petMenu, bool) {
	_, model, ok := p.carried()
	if !ok {
		return petMenu{}, false
	}
	if p.menuOf == model.GetID() {
		return p.menu, true
	}
	w := p.a.brain.world
	menu := petMenu{foods: make(map[uint32]int)}
	for id := range w.prices {
		if fill := p.fills(id); fill > 0 {
			menu.foods[id] = fill
		}
	}
towns:
	for _, town := range slices.Sorted(maps.Keys(w.shops)) {
		for _, sh := range w.shops[town] {
			for id := range sh.items {
				if menu.foods[id] > 0 {
					menu.towns = append(menu.towns, town)
					continue towns
				}
			}
		}
	}
	p.menu, p.menuOf = menu, model.GetID()
	return menu, true
}

func (p *pet) fills(itemID uint32) int {
	_, model, ok := p.carried()
	food, isFood := p.a.wz.Items[itemID].(*wz.Consume)
	if !ok || !isFood || food.PetFood == nil || !food.PetFood.Feeds(model.GetID()) {
		return 0
	}
	return food.PetFood.Fullness
}

func (p *pet) summon() {
	a := p.a
	if a.b.Pet != nil {
		p.summoning = false
		return
	}
	slot, _, ok := p.carried()
	if p.summoning || !ok || a.b.OnRope() {
		return
	}
	p.summoning = a.b.Send(&request.SummonPet{Tick: a.tick32(), Slot: slot}) == nil
}

func (p *pet) reach(skills constant.PetSkill) int16 {
	if skills&constant.PetSkillLongRange != 0 {
		return petSweepLong
	}
	return petSweep
}

func (p *pet) sweeps(m *wz.Map, me types.Point[int16]) func(at types.Point[int16]) bool {
	it, ok := p.item()
	if !ok || it.PetSkills&constant.PetSkillDropSweep == 0 {
		return func(types.Point[int16]) bool { return false }
	}
	floor, reach := lanes.find(m, me), p.reach(it.PetSkills)
	return func(at types.Point[int16]) bool {
		return floor != nil && abs16(at.X-me.X) < reach && lanes.find(m, at) == floor
	}
}

func (p *pet) tick() {
	a := p.a
	if !a.ready {
		return
	}
	p.summon()
	it, ok := p.item()
	if !ok {
		return
	}
	if a.b.Pet != p.shown {
		p.shown = a.b.Pet
		at := types.Point[int16]{X: a.b.Pet.Position.X, Y: a.b.Pet.Position.Y}
		p.body, p.moved = a.b.PetAt(a.wz, at, a.b.Pet.Stance), a.now
		clear(p.tries)
	}
	me, ok := a.place()
	if !ok {
		return
	}
	p.walk(me, it.PetSkills)
	for _, move := range p.body.Moves() {
		_ = a.b.Send(move)
	}
	p.feed(it)
	p.teach(it)
	if p.body.Grounded() {
		p.loot(it.PetSkills)
	}
}

func (p *pet) walk(me types.Point[int16], skills constant.PetSkill) {
	a := p.a
	if me.X != p.ownerX {
		p.ownerX, p.stillFrom = me.X, a.now
	}
	sweep := 0
	if skills&constant.PetSkillDropSweep != 0 && a.now.Sub(p.stillFrom) > petStill {
		sweep = p.sweepDir(me, skills)
	}
	const tick = bot.MoveTick * time.Millisecond
	for ; a.now.Sub(p.moved) >= tick; p.moved = p.moved.Add(tick) {
		p.body.Tick(a.b, me, sweep, func() bool { return a.rng.IntN(2) == 0 })
	}
}

func (p *pet) sweepDir(me types.Point[int16], skills constant.PetSkill) int {
	a := p.a
	reach, at := p.reach(skills), p.body.At()
	for _, oid := range slices.Sorted(maps.Keys(a.b.Drops)) {
		d := a.b.Drops[oid]
		if !p.takes(d, skills) || a.now.Sub(p.tries[oid]) < lootRetry {
			continue
		}
		if d.Position.Y <= at.Y-50 || d.Position.Y >= at.Y+10 || abs16(d.Position.X-me.X) >= reach {
			continue
		}
		if d.Position.X <= at.X {
			return -1
		}
		return 1
	}
	return 0
}

func (p *pet) takes(d bot.Drop, skills constant.PetSkill) bool {
	if !p.a.mayLoot(d) {
		return false
	}
	if d.ItemID == 0 {
		return true
	}
	model := p.a.wz.Items[d.ItemID]
	return skills&(constant.PetSkillPickupItem|constant.PetSkillPickupAll) != 0 &&
		(model == nil || model.GetTraits()&constant.ItemTraitPickUpBlock == 0)
}

func (p *pet) loot(skills constant.PetSkill) {
	a, at := p.a, p.body.At()
	for oid := range p.tries {
		if _, ok := a.b.Drops[oid]; !ok {
			delete(p.tries, oid)
		}
	}
	for _, oid := range slices.Sorted(maps.Keys(a.b.Drops)) {
		d := a.b.Drops[oid]
		if !p.takes(d, skills) || !lootBox.AtOrigin(at).ContainsPoint(d.Position) || a.now.Sub(p.tries[oid]) < lootRetry {
			continue
		}
		if a.b.Send(&request.PetLoot{FieldKey: a.b.FieldKey, Tick: a.tick32(), Position: types.Vector2[int16]{X: at.X, Y: at.Y}, OID: oid}) != nil {
			return
		}
		p.tries[oid] = a.now
		a.metrics.add(&a.metrics.PetLoots, 1)
		return
	}
}

func (p *pet) teach(it bot.ItemSlot) {
	a := p.a
	if p.teaching && it.PetSkills == p.taughtFrom {
		return
	}
	p.teaching = false
	for _, skill := range kitPetSkills {
		if it.PetSkills&skill != 0 {
			continue
		}
		if need, ok := constant.PetSkillRequires[skill]; ok && it.PetSkills&need == 0 {
			continue
		}
		cash := a.b.Items[constant.InventoryTypeCash]
		for _, slot := range slices.Sorted(maps.Keys(cash)) {
			if cash[slot].ItemID != a.brain.world.teachers[skill] {
				continue
			}
			if a.b.Send(&request.UseCashItem{Slot: uint16(slot), ItemID: cash[slot].ItemID, PetSN: it.Serial, Tick: a.tick32()}) == nil {
				p.teaching, p.taughtFrom = true, it.PetSkills
			}
			return
		}
	}
}

func (p *pet) feed(it bot.ItemSlot) {
	a := p.a
	if p.feeding && it.PetFullness == p.fedAtLevel {
		return
	}
	p.feeding = false
	bag := a.b.Items[constant.InventoryTypeConsume]
	for _, slot := range slices.Sorted(maps.Keys(bag)) {
		model, ok := a.wz.Items[bag[slot].ItemID].(*wz.Consume)
		if !ok || model.PetFood == nil || !model.PetFood.Feeds(it.ItemID) {
			continue
		}
		if int(it.PetFullness)+model.PetFood.Fullness > constant.PetMaxFullness {
			return
		}
		if a.b.Send(&request.PetFood{Tick: a.tick32(), Slot: slot, ItemID: bag[slot].ItemID}) == nil {
			p.feeding, p.fedAtLevel = true, it.PetFullness
		}
		return
	}
}
