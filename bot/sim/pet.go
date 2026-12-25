package sim

import (
	"maps"
	"slices"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

func (w *World) petItem(model *wz.Pet, sn uint64, fullness uint8, skills constant.PetSkill) dto.Item {
	return &dto.PetItem{ItemId: model.GetID(), UniqueId: &sn, PetName: w.wz.GetItemName(model.GetID()), PetLevel: 1,
		PetFullness: fullness, PetFlags: uint16(skills)}
}

func (w *World) petSlot() (int16, bot.ItemSlot, bool) {
	if w.pet == nil {
		return 0, bot.ItemSlot{}, false
	}
	cash := w.me.Items[constant.InventoryTypeCash]
	for _, slot := range slices.Sorted(maps.Keys(cash)) {
		if cash[slot].Serial == w.pet.SN {
			return slot, cash[slot], true
		}
	}
	return 0, bot.ItemSlot{}, false
}

func (w *World) summonPet(p *request.SummonPet) {
	held := w.me.Items[constant.InventoryTypeCash][p.Slot]
	model, ok := w.wz.Items[held.ItemID].(*wz.Pet)
	if !ok {
		return
	}
	if w.pet != nil && w.pet.SN == held.Serial {
		w.dismissPet(constant.PetRemoveReasonNone)
		return
	}
	w.pet = &dto.ActivePet{ItemID: model.GetID(), Name: w.wz.GetItemName(model.GetID()), SN: held.Serial, Stance: constant.StanceStandingRight}
	w.showPet()
	w.hunger(held.Serial)
}

func (w *World) dismissPet(reason constant.PetRemoveReason) {
	w.pet = nil
	w.send(&response.SpawnPet{CharacterID: w.me.CharID, Reason: reason})
}

func (w *World) showPet() {
	if w.pet == nil {
		return
	}
	pos, _ := w.me.Position(w.wz)
	shown := *w.pet
	shown.Position, shown.Foothold = types.Vector2[int16]{X: pos.X, Y: pos.Y}, w.me.Foothold
	w.petAt = shown.Position
	w.send(&response.SpawnPet{CharacterID: w.me.CharID, Pet: &shown})
}

func (w *World) hunger(sn uint64) {
	w.At(w.now.Add(constant.PetHungerInterval), func() {
		slot, held, ok := w.petSlot()
		if !ok || held.Serial != sn {
			return
		}
		model := w.wz.Items[held.ItemID].(*wz.Pet)
		fullness := int(held.PetFullness) - model.Hungry
		if fullness <= constant.PetStarveFullness {
			w.send(&response.ReplaceInventorySlot{InventoryType: constant.InventoryTypeCash, Slot: slot, Item: w.petItem(model, sn, constant.PetStarvedFullness, held.PetSkills)})
			w.dismissPet(constant.PetRemoveReasonHungry)
			return
		}
		w.send(&response.ReplaceInventorySlot{InventoryType: constant.InventoryTypeCash, Slot: slot, Item: w.petItem(model, sn, uint8(fullness), held.PetSkills)})
		w.hunger(sn)
	})
}

func (w *World) movePet(p *request.MovePet) {
	if w.pet == nil {
		return
	}
	pos, _, _ := bot.MoveEnd(types.Point[int16]{X: w.petAt.X, Y: w.petAt.Y}, 0, 0, p.Fragments)
	w.petAt = types.Vector2[int16]{X: pos.X, Y: pos.Y}
}

func (w *World) petLoot(p *request.PetLoot) {
	_, held, ok := w.petSlot()
	dr, found := w.here.drops[p.OID]
	if !ok || !found || dr.itemID != 0 && held.PetSkills&constant.PetSkillPickupItem == 0 {
		w.stats(nil, true)
		return
	}
	if p.Position.DistanceSq(dr.pos) > constant.PetLootClientRange*constant.PetLootClientRange || w.petAt.DistanceSq(dr.pos) > constant.PetLootRange*constant.PetLootRange {
		w.stats(nil, true)
		return
	}
	w.pickUp(dr, constant.RemoveItemTypeLootByPet)
}

func (w *World) feedPet(p *request.PetFood) {
	slot, held, ok := w.petSlot()
	food := w.me.Items[constant.InventoryTypeConsume][p.Slot]
	model, eats := w.wz.Items[food.ItemID].(*wz.Consume)
	if !ok || food.ItemID != p.ItemID || !eats || model.PetFood == nil || !model.PetFood.Feeds(held.ItemID) || held.PetFullness >= constant.PetMaxFullness {
		w.stats(nil, true)
		return
	}
	w.useUp(constant.InventoryTypeConsume, p.Slot, 1)
	fullness := min(int(held.PetFullness)+model.PetFood.Fullness, constant.PetMaxFullness)
	w.send(&response.ReplaceInventorySlot{InventoryType: constant.InventoryTypeCash, Slot: slot, Item: w.petItem(w.wz.Items[held.ItemID].(*wz.Pet), held.Serial, uint8(fullness), held.PetSkills)})
	w.stats(nil, true)
}

func (w *World) teachPet(p *request.UseCashItem) {
	defer w.stats(nil, true)
	held := w.me.Items[constant.InventoryTypeCash][int16(p.Slot)]
	model, ok := w.wz.Items[held.ItemID].(*wz.CashItem)
	if held.ItemID != p.ItemID || !ok || model.PetSkill == 0 || !model.PetSkillAdd {
		return
	}
	cash := w.me.Items[constant.InventoryTypeCash]
	for _, slot := range slices.Sorted(maps.Keys(cash)) {
		pet := cash[slot]
		if pet.Serial != p.PetSN {
			continue
		}
		need, needs := constant.PetSkillRequires[model.PetSkill]
		if pet.PetSkills&model.PetSkill != 0 || needs && pet.PetSkills&need == 0 {
			return
		}
		w.spend(constant.InventoryTypeCash, int16(p.Slot), 1)
		skills := pet.PetSkills | model.PetSkill
		w.send(&response.ReplaceInventorySlot{InventoryType: constant.InventoryTypeCash, Slot: slot, Item: w.petItem(w.wz.Items[pet.ItemID].(*wz.Pet), pet.Serial, pet.PetFullness, skills)})
		w.send(&response.PetSkillChanged{SN: pet.Serial, Add: true, Skill: model.PetSkill})
		return
	}
}
