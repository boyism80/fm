package load

import (
	"cmp"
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

// kitPet is the pet the bot buys in the cash shop: of the pets on sale with no skills of their own (pet WZ info), the
// one that grows hungry slowest; it learns its skills from the skill items the bot buys with it, as a player's pet does.
// kitPetFood feeds every pet; a kit carries enough of it to keep the pet fed kitFoodTime, the day the brain stocks food
// for (bag.FOOD).
const (
	kitPet      = 5000000
	kitPetFood  = 2120008
	kitFoodTime = 24 * time.Hour
)

// kitPetSkills are the skills the bot teaches its pet, each after the one it needs (constant.PetSkillRequires): what the
// client's pet loots with, picking up items, sweeping for drops, from afar, and others' drops once they are free.
var kitPetSkills = []constant.PetSkill{constant.PetSkillPickupItem, constant.PetSkillDropSweep, constant.PetSkillLongRange, constant.PetSkillPickupAll}

// The pet follows an owner more than 80 px away and warps to the floor below one more than 300 px across or 200 px
// up or down away (VecCtrlPet_DecideInput 0x80373C). It sweeps for drops once the owner's x stayed 100 ms.
const (
	petFollow = 80
	petWarpX  = 300
	petWarpY  = 200
	petStill  = 100 * time.Millisecond
)

// The pet looks for drops within 125 px of the owner, 275 px with long range, at its own height
// (DropPool_FindPetSweepDir 0x4D2013).
const (
	petSweep     = 125
	petSweepLong = 275
)

// The client sends a moving path once it began 500 ms ago (MovePath_ShouldFlush 0x5C7864); the pet's path too
// (VecCtrlPet_FlushPath 0x80407C).
const petFlush = 500 * time.Millisecond

// The pet walks at the character's walk speed without buffs: the client gives its move control no speed of its own
// that this analysis found.
const petSpeed = bot.WalkSpeed

// pet walks the bot's pet as the client does and picks up the drops its box touches (DropPool_TryPetPickUp 0x4D240B),
// on the looter's beat: the client moves the pet and tries its box every 30 ms (Pet_Update 0x5F7E9F), which the loot
// key's 60 ms beat halves without losing a drop the box passes at walk speed.
type pet struct {
	a *BotActor
	// shown is the spawn of the pet the server showed last; a new one puts the pet where it shows it.
	shown *dto.ActivePet
	pos   types.Point[int16]
	fh    int16
	dir   int
	face  int
	moved time.Time
	// ownerX is the owner's x when it last changed, at stillFrom.
	ownerX    int16
	stillFrom time.Time
	path      *request.MovePet
	pathFrom  time.Time
	tries     map[uint32]time.Time
	// summoning is whether the bot asked for its pet and the server has yet to show it.
	summoning bool
	// menu is what the pet menuOf eats and where it is sold.
	menu   petMenu
	menuOf uint32
	// feeding is whether the bot fed the pet at fullness fedAtLevel and the server has yet to show another.
	feeding    bool
	fedAtLevel uint8
	// teaching is whether the bot used a skill item on the pet while it had skills taughtFrom and the server has yet to
	// show others; a refused item comes back and is not used again.
	teaching   bool
	taughtFrom constant.PetSkill
}

// petMenu is the foods the shops sell that a pet eats, by the fullness each gives, and the towns whose shops sell one.
type petMenu struct {
	foods map[uint32]int
	towns []uint32
}

func newPet(a *BotActor) *pet {
	return &pet{a: a, face: 1, tries: make(map[uint32]time.Time)}
}

// item is the pet item of the pet out, or false while none is.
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

// carried is the pet the bot calls out and its slot: the first pet it carries, or false when it carries none.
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

// foods is the menu of the pet the bot carries, made once for each pet, and false when it carries none.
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

// fills is the fullness a food gives the pet the bot carries, 0 for an item it does not eat.
func (p *pet) fills(itemID uint32) int {
	_, model, ok := p.carried()
	food, isFood := p.a.wz.Items[itemID].(*wz.Consume)
	if !ok || !isFood || food.PetFood == nil || !food.PetFood.Feeds(model.GetID()) {
		return 0
	}
	return food.PetFood.Fullness
}

// summon calls out the pet the bot carries while none is out, as a player keeps one out, and asks once until the
// server shows it.
func (p *pet) summon() {
	a := p.a
	if a.b.Pet != nil {
		p.summoning = false
		return
	}
	slot, _, ok := p.carried()
	if p.summoning || !ok {
		return
	}
	p.summoning = a.b.Send(&request.SummonPet{Tick: a.tick32(), Slot: slot}) == nil
}

// reach is how far across from the owner a pet with skills sweeps for drops.
func (p *pet) reach(skills constant.PetSkill) int16 {
	if skills&constant.PetSkillLongRange != 0 {
		return petSweepLong
	}
	return petSweep
}

// sweeps tells which drops the pet sweeps up while its owner stands at me: those on the owner's floor within its reach
// across (DropPool_FindPetSweepDir 0x4D2013), none when no pet that sweeps is out. Drops on another floor stay where
// they are until the owner goes there.
func (p *pet) sweeps(me types.Point[int16]) func(at types.Point[int16]) bool {
	it, ok := p.item()
	if !ok || it.PetSkills&constant.PetSkillDropSweep == 0 {
		return func(types.Point[int16]) bool { return false }
	}
	m := p.a.wz.Maps[p.a.b.Map]
	floor, reach := lanes.find(m, me), p.reach(it.PetSkills)
	return func(at types.Point[int16]) bool {
		return floor != nil && abs16(at.X-me.X) < reach && lanes.find(m, at) == floor
	}
}

// tick walks the pet a beat, sends its path once a flush passed, feeds it and tries what its box touches.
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
		p.pos, p.fh, p.dir, p.moved, p.path = types.Point[int16]{X: a.b.Pet.Position.X, Y: a.b.Pet.Position.Y}, a.b.Pet.Foothold, 0, a.now, nil
		clear(p.tries)
	}
	me, ok := a.place()
	if !ok {
		return
	}
	p.walk(me, it.PetSkills)
	if p.path != nil && a.now.Sub(p.pathFrom) >= petFlush {
		_ = a.b.Send(p.path)
		p.path = nil
	}
	p.feed(it)
	p.teach(it)
	p.loot(it.PetSkills)
}

// walk moves the pet from where it stood at the last beat: onto the owner on a rope, to the floor below an owner too
// far, else toward the owner or the drop it sweeps for, along its floor and off its end onto the floor below.
func (p *pet) walk(me types.Point[int16], skills constant.PetSkill) {
	a := p.a
	dt := a.now.Sub(p.moved).Seconds()
	p.moved = a.now
	m := a.wz.Maps[a.b.Map]
	if a.b.OnRope() {
		p.place(me, 0, 0)
		return
	}
	if abs16(me.X-p.pos.X) > petWarpX || abs16(me.Y-p.pos.Y) > petWarpY {
		if fh, y, ok := m.FootholdBelow(types.Point[int16]{X: me.X, Y: me.Y - 10}); ok {
			p.place(types.Point[int16]{X: me.X, Y: y}, fh.ID, 0)
		}
		return
	}
	floor := lanes.find(m, p.pos)
	if floor == nil {
		if fh, y, ok := m.FootholdBelow(types.Point[int16]{X: p.pos.X, Y: p.pos.Y - 10}); ok {
			p.place(types.Point[int16]{X: p.pos.X, Y: y}, fh.ID, 0)
		}
		return
	}

	if me.X != p.ownerX {
		p.ownerX, p.stillFrom = me.X, a.now
	}
	dir := 0
	if dx := me.X - p.pos.X; abs16(dx) > petFollow {
		dir = sign16(dx)
	}
	if skills&constant.PetSkillDropSweep != 0 && a.now.Sub(p.stillFrom) > petStill {
		if sweep := p.sweepDir(me, skills); sweep != 0 {
			dir = sweep
		}
	}
	if dir == 0 {
		p.place(p.pos, p.fh, 0)
		return
	}
	x := float64(p.pos.X) + float64(dir)*petSpeed*dt
	if x < floor.left || x > floor.right {
		if fh, y, ok := m.FootholdBelow(types.Point[int16]{X: int16(x), Y: p.pos.Y}); ok && me.Y > p.pos.Y {
			p.place(types.Point[int16]{X: int16(x), Y: y}, fh.ID, dir)
			return
		}
		x = min(max(x, floor.left), floor.right)
	}
	fh, y := floor.at(x)
	p.place(types.Point[int16]{X: int16(x), Y: int16(y)}, fh, dir)
}

// sweepDir is the way to the first drop the pet may take within its window around the owner at me and at its own
// height, 0 when there is none.
func (p *pet) sweepDir(me types.Point[int16], skills constant.PetSkill) int {
	a := p.a
	reach := p.reach(skills)
	for _, oid := range slices.Sorted(maps.Keys(a.b.Drops)) {
		d := a.b.Drops[oid]
		if !p.takes(d, skills) || a.now.Sub(p.tries[oid]) < lootRetry {
			continue
		}
		if d.Position.Y <= p.pos.Y-50 || d.Position.Y >= p.pos.Y+10 || abs16(d.Position.X-me.X) >= reach {
			continue
		}
		if d.Position.X <= p.pos.X {
			return -1
		}
		return 1
	}
	return 0
}

// takes reports whether the pet picks up d: the bot's own drops, items only with the pickup skill and none WZ marks
// pickUpBlock (Item_IsPickUpBlock 0x542AA5). The client does not skip an item the bot may hold one of and already
// does: its pet asks again every 3 s and the server refuses it.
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

// place puts the pet at pos on foothold fh walking dir, and records the move on the path the client sends.
func (p *pet) place(pos types.Point[int16], fh int16, dir int) {
	a := p.a
	if pos == p.pos && dir == p.dir {
		return
	}
	p.pos, p.fh, p.dir = pos, fh, dir
	if dir != 0 {
		p.face = dir
	}
	stance := uint8(constant.StanceStandingRight)
	if dir != 0 {
		stance = constant.StanceWalkRight
	}
	if p.face < 0 {
		stance++
	}
	frag := &dto.AbsoluteLifeMovement{BasicMovement: &dto.BasicMovement{Stance: stance}, Position: types.Vector2[int16]{X: pos.X, Y: pos.Y},
		Velocity: types.Vector2[int16]{X: int16(float64(dir) * petSpeed)}, Foothold: fh, Duration: int16(lootInterval / time.Millisecond)}
	if p.path == nil {
		p.path, p.pathFrom = &request.MovePet{Position: types.Vector2[int16]{X: pos.X, Y: pos.Y}}, a.now
	}
	p.path.Fragments = append(p.path.Fragments, frag)
}

// loot tries the first drop in the pet's box that is due, again 3 s after it last tried it.
func (p *pet) loot(skills constant.PetSkill) {
	a := p.a
	for oid := range p.tries {
		if _, ok := a.b.Drops[oid]; !ok {
			delete(p.tries, oid)
		}
	}
	for _, oid := range slices.Sorted(maps.Keys(a.b.Drops)) {
		d := a.b.Drops[oid]
		if !p.takes(d, skills) || !lootBox.AtOrigin(p.pos).ContainsPoint(d.Position) || a.now.Sub(p.tries[oid]) < lootRetry {
			continue
		}
		if a.b.Send(&request.PetLoot{FieldKey: a.b.FieldKey, Tick: a.tick32(), Position: types.Vector2[int16]{X: p.pos.X, Y: p.pos.Y}, OID: oid}) != nil {
			return
		}
		p.tries[oid] = a.now
		a.metrics.add(&a.metrics.PetLoots, 1)
		return
	}
}

// teach uses on the pet the first skill item the bot carries for a kit skill the pet lacks and may learn now
// (constant.PetSkillRequires), and waits for the server to show the skills it taught before it uses another.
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

// feed gives the pet a food it eats whole, the first the bag holds, once its fullness has room for all of it, and
// waits for the server to show the fullness it gave before it feeds again.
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

func sign16(v int16) int {
	return cmp.Compare(v, 0)
}
