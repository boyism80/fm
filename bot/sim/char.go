package sim

import (
	"fmt"
	"math"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
)

// send sends the bot pkt after the world's latency, and keeps the world's own character (me) as the bot will know it: the world reads its packet
// the way the bot does, so the two never differ.
func (w *World) send(pkt packet) {
	writer := stream.NewStreamWriter(stream.LittleEndian)
	if err := pkt.Serialize(writer); err != nil {
		panic(fmt.Sprintf("sim: serialize %T: %v", pkt, err))
	}
	w.sendBytes(pkt.Opcode(), writer.Bytes())
}

// sendBytes puts a packet the server sends, already in bytes, on the world's character and gives it to the bot.
func (w *World) sendBytes(opcode uint16, body []byte) {
	if decoded, err := conn.Decode(opcode, body); err == nil && decoded != nil {
		w.me.Update(decoded)
	}
	w.At(w.now.Add(w.latency), func() {
		if w.toBot != nil {
			w.toBot(opcode, body)
		}
	})
}

// stats sends the character's changed stats; unlock frees the client's one request at a time.
func (w *World) stats(changed map[constant.Stat]int32, unlock bool) {
	w.send(&response.UpdateStats{Stats: changed, UnlockAction: unlock})
}

// item is a stack of itemID of count as the server sends it.
func item(model wz.Item, count uint16) dto.Item {
	id := model.GetID()
	switch {
	case model.GetInventoryType() == constant.InventoryTypeEquipment:
		return &dto.Equipment{ItemId: id}
	case id/1000000 == 2:
		return &dto.ConsumeItem{ItemId: id, Count: count}
	case id/1000000 == 3:
		return &dto.InstallationItem{ItemId: id, Count: count}
	default:
		return &dto.MiscItem{ItemId: id, Count: count}
	}
}

// capacity is how many of an item one slot holds: the most of a rechargeable item the recorded run held, which counts
// the skills that raise it, otherwise its slot max.
func (w *World) capacity(model wz.Item) uint16 {
	if model.GetInventoryType() == constant.InventoryTypeEquipment {
		return 1
	}
	return max(model.GetCapacity(), w.rec.fullest[model.GetID()])
}

// Give puts count of itemID in the bag as the admin command that makes a bot (봇초기화) does, and reports whether all of
// it fit.
func (w *World) Give(itemID uint32, count int) bool {
	for ; count > 0; count -= math.MaxUint16 {
		if !w.give(itemID, uint16(min(count, math.MaxUint16)), false) {
			return false
		}
	}
	return true
}

// give puts count of itemID in the bag, filling the stacks it has before new slots, and reports whether all of it fit.
func (w *World) give(itemID uint32, count uint16, fromDrop bool) bool {
	model := w.wz.Items[itemID]
	if model == nil {
		return false
	}
	kind := model.GetInventoryType()
	limit := w.capacity(model)
	if !w.fits(kind, itemID, count, limit) {
		return false
	}
	rechargeable := model.GetTraits()&constant.ItemTraitRechargeable != 0
	bag := w.me.Items[kind]
	if kind != constant.InventoryTypeEquipment && !rechargeable {
		for _, slot := range sortedSlots(bag) {
			held := bag[slot]
			if held.ItemID != itemID || held.Count >= limit || count == 0 {
				continue
			}
			add := min(count, limit-held.Count)
			count -= add
			w.send(&response.UpdateInventorySlot{InventoryType: kind, Slot: slot, Item: item(model, held.Count+add)})
		}
	}
	for count > 0 {
		slot := w.freeSlot(kind)
		add := min(count, limit)
		count -= add
		made := item(model, add)
		if pet, ok := model.(*wz.Pet); ok {
			w.serials++
			made = w.petItem(pet, w.serials, constant.PetMaxFullness, pet.Skills)
		}
		w.send(&response.AddInventorySlot{FromDrop: fromDrop, InventoryType: kind, Slot: slot, Item: made})
	}
	return true
}

// fits reports whether count of an item go in the bag.
func (w *World) fits(kind constant.InventoryType, itemID uint32, count, limit uint16) bool {
	room := 0
	bag := w.me.Items[kind]
	for slot := int16(1); slot <= int16(w.me.SlotLimits[kind]); slot++ {
		held, ok := bag[slot]
		switch {
		case !ok:
			room += int(limit)
		case held.ItemID == itemID && kind != constant.InventoryTypeEquipment:
			room += int(limit) - int(min(held.Count, limit))
		}
	}
	return room >= int(count)
}

// freeSlot is the first empty slot of the bag of kind; the caller checked there is one.
func (w *World) freeSlot(kind constant.InventoryType) int16 {
	bag := w.me.Items[kind]
	for slot := int16(1); slot <= int16(w.me.SlotLimits[kind]); slot++ {
		if _, ok := bag[slot]; !ok {
			return slot
		}
	}
	panic("sim: no free slot")
}

// spend takes count from the stack in slot of the bag of kind.
func (w *World) spend(kind constant.InventoryType, slot int16, count uint16) bool {
	held, ok := w.me.Items[kind][slot]
	if !ok || held.Count < count {
		return false
	}
	if held.Count == count {
		w.send(&response.RemoveInventorySlot{InventoryType: kind, Slot: slot})
		return true
	}
	w.send(&response.UpdateInventorySlot{InventoryType: kind, Slot: slot, Item: item(w.wz.Items[held.ItemID], held.Count-count)})
	return true
}

// useUp takes count from the stack in slot of the bag of kind as the character uses it, at the price it paid: a
// rechargeable at what its recharge takes, anything else at what it last paid a shop or, never bought, the least a
// shop asks; a potion none sells at what the shops ask for the HP and MP it fills now, before it fills them, and
// anything else at what a shop pays for it.
func (w *World) useUp(kind constant.InventoryType, slot int16, count uint16) bool {
	held, ok := w.me.Items[kind][slot]
	if !ok || !w.spend(kind, slot, count) {
		return false
	}
	model := w.wz.Items[held.ItemID]
	if c, ok := model.(*wz.Consume); ok && c.GetTraits()&constant.ItemTraitRechargeable != 0 {
		w.haul.UsedUp += int64(c.RechargePrice(count))
		return true
	}
	price, ok := w.paid[held.ItemID]
	if !ok {
		for _, shop := range w.wz.Shops {
			if it := shop.Find(held.ItemID); it != nil && it.Price > 0 && (price == 0 || it.Price < price) {
				price = it.Price
			}
		}
	}
	if c, ok := model.(*wz.Consume); ok && price == 0 {
		effect := c.ActiveEffect
		hp := min(effect.HP+int(w.me.MaxHP)*effect.HPRate/100, int(w.me.MaxHP)-int(w.me.HP))
		mp := min(effect.MP+int(w.me.MaxMP)*effect.MPRate/100, int(w.me.MaxMP)-int(w.me.MP))
		price = int(math.Round(w.points.Of(float64(max(hp, 0)), float64(max(mp, 0)))))
	}
	if price == 0 && model != nil {
		price = model.SellPrice(1)
	}
	w.haul.UsedUp += int64(price) * int64(count)
	return true
}

// shoot takes the projectiles of a ranged attack that names the slot (services/game Inventory.useAmmo): a rechargeable
// from its slot only, arrows from every slot holding the same arrows, in slot order.
func (w *World) shoot(slot int16, count uint16) bool {
	bag := w.me.Items[constant.InventoryTypeConsume]
	held, ok := bag[slot]
	if !ok {
		return false
	}
	if model := w.wz.Items[held.ItemID]; model == nil || model.GetTraits()&constant.ItemTraitRechargeable != 0 {
		return w.useUp(constant.InventoryTypeConsume, slot, count)
	}
	var stacks []int16
	total := 0
	for _, s := range sortedSlots(bag) {
		if s > 0 && bag[s].ItemID == held.ItemID {
			stacks = append(stacks, s)
			total += int(bag[s].Count)
		}
	}
	if total < int(count) {
		return false
	}
	for _, s := range stacks {
		take := min(count, bag[s].Count)
		w.useUp(constant.InventoryTypeConsume, s, take)
		count -= take
		if count == 0 {
			break
		}
	}
	return true
}

// meso changes the character's meso by delta.
func (w *World) meso(delta int32) {
	w.stats(map[constant.Stat]int32{constant.StatMeso: w.me.Meso + delta}, false)
}

func sortedSlots(bag map[int16]bot.ItemSlot) []int16 {
	slots := make([]int16, 0, len(bag))
	for slot := range bag {
		slots = append(slots, slot)
	}
	for i := 1; i < len(slots); i++ {
		for j := i; j > 0 && slots[j] < slots[j-1]; j-- {
			slots[j], slots[j-1] = slots[j-1], slots[j]
		}
	}
	return slots
}
