package game

import (
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/response"
)

func (inv *Inventory) AddMeso(amount int32) bool {
	if amount <= 0 {
		return false
	}
	if inv.validateMeso(0, amount) != ExchangeOK {
		return false
	}
	inv.addMesoUnchecked(amount)
	return true
}

func (inv *Inventory) addMesoUnchecked(amount int32) {
	ch := inv.owner
	if amount <= 0 {
		return
	}

	if inv.meso > 0 && amount > 0 && inv.meso+amount < inv.meso {
		inv.meso = int32(^uint32(0) >> 1)
	} else {
		inv.meso += amount
	}

	ch.listener.OnMesoChanged(ch, inv.meso)
}

func (inv *Inventory) RemoveMeso(amount int32) bool {
	if amount <= 0 {
		return false
	}
	if inv.validateMeso(amount, 0) != ExchangeOK {
		return false
	}
	inv.removeMesoUnchecked(amount)
	return true
}

func (inv *Inventory) removeMesoUnchecked(amount int32) {
	ch := inv.owner
	if amount <= 0 {
		return
	}

	if inv.meso < amount {
		inv.meso = 0
	} else {
		inv.meso -= amount
	}

	ch.listener.OnMesoChanged(ch, inv.meso)
}

func (inv *Inventory) GetItem(invType constant.InventoryType, slot int16) Item {
	inven := inv.tabs[invType]
	if inven == nil {
		return nil
	}
	if slot < 1 || slot > int16(inven.slotLimit) {
		return nil
	}
	return inven.Get(uint8(slot))
}

func (inv *Inventory) RemoveItem(invType constant.InventoryType, slot int16, count uint16) bool {
	ch := inv.owner
	inven := inv.tabs[invType]
	if inven == nil {
		return false
	}
	if slot < 1 || slot > int16(inven.slotLimit) {
		return false
	}
	item := inven.Get(uint8(slot))
	if item == nil {
		return false
	}
	if item.GetCount() < count {
		return false
	}
	if item.GetCount() == count {
		inv.emptySlot(invType, slot)
	} else {
		item.Reduce(count)
		ch.listener.OnInventorySlotUpdated(ch, invType, slot, item)
	}
	return true
}

func (inv *Inventory) emptySlot(invType constant.InventoryType, slot int16) {
	ch := inv.owner
	inven := inv.tabs[invType]
	item := inven.items[slot]
	// The client fails on a summoned pet whose item is gone.
	if ch.pets.active != nil && item == Item(ch.pets.active.item) {
		ch.pets.Dismiss(constant.PetRemoveReasonNone)
	}
	delete(inven.items, slot)
	ch.listener.OnRemoveInventorySlot(ch, invType, slot)
	itemID := item.GetModel().GetID()
	if invType == constant.InventoryTypeCash && ch.itemEffectID == itemID && inven.Find(itemID) == nil {
		ch.clearItemEffect()
	}
}

func (inv *Inventory) restoreItem(invType constant.InventoryType, slot int16, item Item) {
	ch := inv.owner
	current := inv.GetItem(invType, slot)
	if current == item {
		item.Increase(1)
		ch.listener.OnInventorySlotUpdated(ch, invType, slot, item)
		return
	}
	if current == nil && inv.tabs[invType].Add(uint8(slot), item) == nil {
		ch.listener.OnInventorySlotAdded(ch, invType, slot, item)
		return
	}
	if _, err := inv.addItemUnchecked(item, true); err != nil {
		log.Printf("restore item %d for character %d: %v", item.GetModel().GetID(), ch.GetID(), err)
	}
}

// ammoLeft is how many projectiles an attack that names the slot can take: a rechargeable (a star, a bullet) only from
// its slot, arrows from every slot that holds the same arrows. The client names the first slot holding as many as the
// skill's bulletCount (UserLocal_FindProjectile 0x7A2103), and an attack takes its attackCount, which may be more.
func (inv *Inventory) ammoLeft(slot int16) uint16 {
	item := inv.GetItem(constant.InventoryTypeConsume, slot)
	if item == nil {
		return 0
	}
	if item.GetModel().GetTraits()&constant.ItemTraitRechargeable == 0 {
		return inv.GetCountByItemID(item.GetModel().GetID())
	}
	return item.GetCount()
}

// useAmmo keeps a used-up rechargeable in its slot so it can be recharged at a shop.
func (inv *Inventory) useAmmo(slot int16, count uint16) bool {
	item := inv.GetItem(constant.InventoryTypeConsume, slot)
	if item == nil || inv.ammoLeft(slot) < count {
		return false
	}
	if item.GetModel().GetTraits()&constant.ItemTraitRechargeable == 0 {
		return inv.removeByItemIDCountUnchecked(item.GetModel().GetID(), count)
	}

	item.Reduce(count)
	inv.owner.listener.OnInventorySlotUpdated(inv.owner, constant.InventoryTypeConsume, slot, item)
	return true
}

func (inv *Inventory) FindSlots(itemID uint32) (invType constant.InventoryType, slots []int16) {
	model := inv.owner.itemModel(itemID)
	if model == nil {
		return 0, nil
	}
	invType = model.GetInventoryType()
	inven := inv.tabs[invType]
	if inven == nil {
		return invType, nil
	}
	for slot := int16(1); slot <= int16(inven.slotLimit); slot++ {
		item := inven.Get(uint8(slot))
		if item != nil && item.GetModel().GetID() == itemID {
			slots = append(slots, slot)
		}
	}
	return invType, slots
}

func (inv *Inventory) GetCountByItemID(itemID uint32) uint16 {
	invType, slots := inv.FindSlots(itemID)
	total := 0
	for _, slot := range slots {
		if item := inv.GetItem(invType, slot); item != nil {
			total += int(item.GetCount())
		}
	}
	return uint16(min(total, math.MaxUint16))
}

func (inv *Inventory) cashItem(trait constant.ItemTrait) Item {
	for _, item := range inv.tabs[constant.InventoryTypeCash].items {
		if item != nil && item.GetCount() > 0 && item.GetModel().GetTraits()&trait != 0 {
			return item
		}
	}
	return nil
}

func (inv *Inventory) HasItem(itemID uint32) bool {
	model := inv.owner.itemModel(itemID)
	if model == nil {
		return false
	}
	inven := inv.tabs[model.GetInventoryType()]
	if inven == nil {
		return false
	}
	for slot := int16(1); slot <= int16(inven.slotLimit); slot++ {
		item := inven.Get(uint8(slot))
		if item != nil && item.GetModel().GetID() == itemID {
			return true
		}
	}
	return false
}

// hasUniqueItem also counts what the character put in a trade or shop, which returns to the inventory if the room is cancelled.
func (inv *Inventory) hasUniqueItem(model wz.Item) bool {
	if inv.carriesUniqueItem(model) {
		return true
	}
	if model == nil || model.GetTraits()&constant.ItemTraitUnique == 0 {
		return false
	}
	for _, held := range inv.owner.escrow.items {
		if held.item.GetModel().GetID() == model.GetID() {
			return true
		}
	}
	return false
}

func (inv *Inventory) carriesUniqueItem(model wz.Item) bool {
	if model == nil || model.GetTraits()&constant.ItemTraitUnique == 0 {
		return false
	}
	if inv.HasItem(model.GetID()) {
		return true
	}
	if model.GetInventoryType() != constant.InventoryTypeEquipment {
		return false
	}
	for _, eq := range inv.equipped {
		if eq != nil && eq.GetModel().GetID() == model.GetID() {
			return true
		}
	}
	return false
}

func (inv *Inventory) HasItemCount(itemID uint32, count uint16) bool {
	if count == 0 {
		return true
	}
	model := inv.owner.itemModel(itemID)
	if model == nil {
		return false
	}
	inven := inv.tabs[model.GetInventoryType()]
	if inven == nil {
		return false
	}
	var total uint16
	for slot := int16(1); slot <= int16(inven.slotLimit); slot++ {
		item := inven.Get(uint8(slot))
		if item == nil || item.GetModel().GetID() != itemID {
			continue
		}
		total += item.GetCount()
		if total >= count {
			return true
		}
	}
	return false
}

func (inv *Inventory) RemoveByItemIDCount(itemID uint32, count uint16) bool {
	ch := inv.owner
	if count == 0 {
		return true
	}
	spec := ExchangeSpec{
		Cost: ExchangeSide{
			Items: map[uint32]uint16{itemID: count},
		},
	}
	if spec.Valid(ch, ch.escrow) != ExchangeOK {
		return false
	}
	return inv.removeByItemIDCountUnchecked(itemID, count)
}

func (inv *Inventory) removeByItemIDCountUnchecked(itemID uint32, count uint16) bool {
	if count == 0 {
		return true
	}
	invType, slots := inv.FindSlots(itemID)
	remaining := count
	for _, slot := range slots {
		if remaining == 0 {
			break
		}
		item := inv.GetItem(invType, slot)
		if item == nil {
			continue
		}
		take := item.GetCount()
		if take > remaining {
			take = remaining
		}
		remaining -= take
		inv.RemoveItem(invType, slot, take)
	}
	return remaining == 0
}

func (inv *Inventory) ClearInventory() int {
	if inv == nil || inv.owner == nil {
		return 0
	}
	cleared := 0
	for invType, inven := range inv.tabs {
		if inven == nil || inven.items == nil {
			continue
		}
		slots := make([]int16, 0, len(inven.items))
		for slot, item := range inven.items {
			if item == nil {
				continue
			}
			slots = append(slots, slot)
		}
		for _, slot := range slots {
			inv.emptySlot(invType, slot)
			cleared++
		}
	}
	return cleared
}

func (inv *Inventory) ExpireItems(now time.Time) {
	var expired []wz.Item
	for parts, equipment := range inv.equipped {
		if equipment == nil || !now.After(equipment.GetExpiration()) {
			continue
		}
		inv.RemoveEquipped(parts)
		expired = append(expired, equipment.GetModel())
	}
	for invType, inven := range inv.tabs {
		for slot, item := range inven.items {
			if item == nil || !now.After(item.GetExpiration()) {
				continue
			}
			if _, ok := item.(*Pet); ok {
				continue
			}
			inv.RemoveItem(invType, slot, item.GetCount())
			expired = append(expired, item.GetModel())
		}
	}
	if len(expired) == 0 {
		return
	}
	inv.owner.listener.OnItemExpired(inv.owner, expired)
}

func (inv *Inventory) AddItem(item Item, allOrNothing bool) (addedItems []Item, err error) {
	if item == nil {
		return nil, fmt.Errorf("item is nil")
	}

	if allOrNothing && inv.checkReceive(item) != ExchangeOK {
		return nil, fmt.Errorf("not enough inventory space for %d items", item.GetCount())
	}

	return inv.addItemUnchecked(item, allOrNothing)
}

func (inv *Inventory) addItemUnchecked(item Item, allOrNothing bool) (addedItems []Item, err error) {
	ch := inv.owner
	if item == nil {
		return nil, fmt.Errorf("item is nil")
	}

	invenType := item.GetInventoryType()
	inven := inv.tabs[invenType]
	if inven == nil {
		return nil, fmt.Errorf("inventory type %d not found", invenType)
	}

	model := item.GetModel()
	if item.GetCount() == 0 && model.GetTraits()&constant.ItemTraitRechargeable == 0 {
		return nil, nil
	}
	var placements []placement
	fits := false
	if plan, ok := newSlotPlan(inven, invenType, ch.escrow); ok {
		placements, fits = plan.place(model, item.GetCount(), item.GetExpiration())
	}
	if len(placements) == 0 || (allOrNothing && !fits) {
		if allOrNothing {
			return nil, fmt.Errorf("no available slot found")
		}
		return nil, nil
	}

	var addedCount uint16
	for _, p := range placements {
		if p.merge {
			exists := inven.items[p.slot]
			exists.Increase(p.count)
			ch.listener.OnInventorySlotUpdated(ch, invenType, p.slot, exists)
			addedItems = append(addedItems, exists)
		} else {
			placed := item.Clone(p.count)
			inven.items[p.slot] = placed
			ch.listener.OnInventorySlotAdded(ch, invenType, p.slot, placed)
			addedItems = append(addedItems, placed)
		}
		addedCount += p.count
	}
	if !fits {
		item.SetCount(item.GetCount() - addedCount)
	}

	inv.runItemHook("on_item_gain", model.GetID())
	return addedItems, nil
}

func (inv *Inventory) runItemHook(hook string, itemID uint32) {
	if itemID == 0 {
		return
	}
	mapInstance := inv.owner.GetMap()
	if mapInstance == nil {
		return
	}
	root := mapInstance.GetLuaRoot()
	if root == nil {
		return
	}
	scriptPath := fmt.Sprintf("script/item/%d.lua", itemID)
	thread, err := luax.NewThread(root, scriptPath)
	if err != nil {
		return
	}
	luax.SetConfiguration(thread, luax.Configuration{
		ActorPID: mapInstance.LogicActorPID(),
	})
	luax.CallAsync(nil, root, thread, hook, inv.owner, itemID).OnError(func(err error) {
		log.Printf("item script %s: %v", hook, err)
	})
}

func (inv *Inventory) GainMeso(amount int32) bool {
	if amount <= 0 {
		return false
	}
	if inv.validateMeso(0, amount) != ExchangeOK {
		return false
	}
	inv.gainMesoUnchecked(amount)
	return true
}

func (inv *Inventory) gainMesoUnchecked(amount int32) {
	ch := inv.owner
	if amount <= 0 {
		return
	}

	if inv.meso > 0 && amount > 0 && inv.meso+amount < inv.meso {
		inv.meso = int32(^uint32(0) >> 1)
	} else {
		inv.meso += amount
	}

	ch.listener.OnMesoChanged(ch, inv.meso)
	ch.listener.OnShowMesoGain(ch, amount, constant.ShowMesoGainTypeStatus)
}

func (inv *Inventory) FindSlot(invType constant.InventoryType, item Item) (int16, bool) {
	inven := inv.tabs[invType]
	if inven == nil || item == nil {
		return 0, false
	}
	for slot := int16(1); slot <= int16(inven.slotLimit); slot++ {
		if inven.items[slot] == item {
			return slot, true
		}
	}
	return 0, false
}

func (inv *Inventory) notifyEquipmentChanged(parts constant.EquipmentPartsType, before, after Equipment) {
	ch := inv.owner
	if ch == nil {
		return
	}
	m := ch.GetMap()
	if m == nil {
		return
	}
	root := m.GetLuaRoot()
	if root == nil {
		return
	}
	var beforeArg, afterArg interface{}
	if before != nil {
		beforeArg = luax.NewLuable(root, before.(luax.Luable))
	}
	if after != nil {
		afterArg = luax.NewLuable(root, after.(luax.Luable))
	}
	thread, err := luax.NewThread(root, constant.CharacterHookScriptPath)
	if err != nil {
		log.Printf("Failed to call script on_equipment_changed: %v", err)
		return
	}
	if _, err := luax.Call(thread, "on_equipment_changed", ch, int32(parts), beforeArg, afterArg); err != nil {
		log.Printf("Failed to call script on_equipment_changed: %v", err)
	}
}

func (inv *Inventory) takeOff(parts constant.EquipmentPartsType) Equipment {
	ch := inv.owner
	before := inv.equipped[parts]
	if before == nil {
		return nil
	}
	delete(inv.equipped, parts)
	ch.updateLook()
	ch.mount.changeEquipment(parts)
	inv.bonusExp.changeEquipment(parts)
	inv.notifyEquipmentChanged(parts, before, nil)
	return before
}

func (inv *Inventory) UnequipToSlot(parts constant.EquipmentPartsType, destSlot int16) error {
	ch := inv.owner
	inventory := inv.tabs
	if inv.equipped[parts] == nil {
		return nil
	}
	inven := inventory[constant.InventoryTypeEquipment]
	if inven == nil {
		return errors.New("equipment inventory not found")
	}
	if destSlot < 1 || destSlot > int16(inven.slotLimit) {
		return ErrSlotNotFound
	}
	if inven.items[destSlot] != nil {
		return ErrSlotAlreadyOccupied
	}
	before := inv.takeOff(parts)
	inven.items[destSlot] = before
	ch.listener.OnSwapInventorySlot(ch, constant.InventoryTypeEquipment, int16(parts), destSlot, int8(response.EQUIPMENT_ACTION_TYPE_OFF))
	return nil
}

func (inv *Inventory) wears(itemID uint32) bool {
	for _, equipment := range inv.equipped {
		if equipment != nil && equipment.GetModel().GetID() == itemID {
			return true
		}
	}
	return false
}

func (inv *Inventory) RemoveEquipped(parts constant.EquipmentPartsType) Equipment {
	ch := inv.owner
	equipment := inv.takeOff(parts)
	if equipment == nil {
		return nil
	}
	ch.listener.OnRemoveInventorySlot(ch, constant.InventoryTypeEquipment, int16(parts))
	return equipment
}

func (inv *Inventory) Unequip(parts constant.EquipmentPartsType) error {
	inven := inv.tabs[constant.InventoryTypeEquipment]
	if inven == nil {
		return errors.New("equipment inventory not found")
	}
	destSlot, ok := inv.slotFor(constant.InventoryTypeEquipment, inv.equipped[parts])
	if !ok {
		return ErrInventoryFull
	}
	return inv.UnequipToSlot(parts, int16(destSlot))
}

func (inv *Inventory) Equip(slot int16, parts constant.EquipmentPartsType) error {
	ch := inv.owner
	equipments := inv.equipped
	inventory := inv.tabs
	inven := inventory[constant.InventoryTypeEquipment]
	if inven == nil {
		return errors.New("equipment inventory not found")
	}
	item := inven.items[slot]
	if item == nil {
		return ErrSourceSlotEmpty
	}
	newEq, ok := item.(Equipment)
	if !ok {
		return ErrItemNotEquipment
	}
	model := newEq.GetModel().(wz.Equipment)
	if !model.CanEquipAt(parts) {
		return ErrInvalidEquipmentPart
	}
	if !ch.canEquip(model.GetRequired()) {
		return ErrEquipmentRequirements
	}
	if armor, ok := newEq.GetModel().(*wz.Armor); ok && armor.EquipmentType == constant.EquipmentTypePetEquip {
		if ch.pets.active == nil || !slices.Contains(armor.Pets, ch.pets.active.item.GetModel().GetID()) {
			return ErrInvalidEquipmentPart
		}
	}

	old, swap := equipments[parts]

	switch parts {
	case constant.EquipmentPartsTop:
		if newEq.GetModel().(wz.Equipment).GetEquipmentType() == constant.EquipmentTypeLongcoat {
			if equipments[constant.EquipmentPartsPants] != nil {
				storageSlot, isFree := inv.slotFor(constant.InventoryTypeEquipment, equipments[constant.EquipmentPartsPants])
				if !isFree {
					return ErrInventoryFull
				}
				if err := inv.UnequipToSlot(constant.EquipmentPartsPants, int16(storageSlot)); err != nil {
					return err
				}
			}
		}
	case constant.EquipmentPartsPants:
		topEq := equipments[constant.EquipmentPartsTop]
		if topEq != nil {
			if topEq.GetModel().(wz.Equipment).GetEquipmentType() == constant.EquipmentTypeLongcoat {
				storageSlot, isFree := inv.slotFor(constant.InventoryTypeEquipment, topEq)
				if swap && !isFree {
					return ErrInventoryFull
				}
				if err := inv.UnequipToSlot(constant.EquipmentPartsTop, int16(storageSlot)); err != nil {
					return err
				}
			}
		}
	case constant.EquipmentPartsShield:
		weaponEq := equipments[constant.EquipmentPartsWeapon]
		if weaponEq != nil {
			if weapon, ok := weaponEq.GetModel().(*wz.Weapon); ok && weapon.TwoHanded {
				storageSlot, isFree := inv.slotFor(constant.InventoryTypeEquipment, weaponEq)
				if !isFree {
					return ErrInventoryFull
				}
				if err := inv.UnequipToSlot(constant.EquipmentPartsWeapon, int16(storageSlot)); err != nil {
					return err
				}
			}
		}
	case constant.EquipmentPartsWeapon:
		shieldEq := equipments[constant.EquipmentPartsShield]
		if weapon, ok := model.(*wz.Weapon); ok && weapon.TwoHanded && shieldEq != nil {
			storageSlot, isFree := inv.slotFor(constant.InventoryTypeEquipment, shieldEq)
			if !isFree {
				return ErrInventoryFull
			}
			if err := inv.UnequipToSlot(constant.EquipmentPartsShield, int16(storageSlot)); err != nil {
				return err
			}
		}
	}

	if newEq.GetEquipmentCore().bindToWearer() {
		ch.listener.OnRemoveInventorySlot(ch, constant.InventoryTypeEquipment, slot)
		ch.listener.OnInventorySlotAdded(ch, constant.InventoryTypeEquipment, slot, newEq)
	}

	equipments[parts] = newEq
	if old == nil {
		delete(inven.items, slot)
	} else {
		inven.items[slot] = old
	}

	ch.listener.OnSwapInventorySlot(ch, constant.InventoryTypeEquipment, slot, int16(parts), int8(response.EQUIPMENT_ACTION_TYPE_ON))
	ch.updateLook()
	if swap {
		ch.mount.changeEquipment(parts)
	}
	inv.bonusExp.changeEquipment(parts)
	inv.notifyEquipmentChanged(parts, old, newEq)
	return nil
}

func (inv *Inventory) validateMeso(costMeso, rewardMeso int32) ExchangeResult {
	if costMeso < 0 || rewardMeso < 0 {
		return ExchangeLackCost
	}
	if costMeso == 0 && rewardMeso == 0 {
		return ExchangeOK
	}
	if inv.meso < costMeso {
		return ExchangeLackCost
	}
	after := inv.meso - costMeso
	if rewardMeso > math.MaxInt32-after {
		return ExchangeLackCapacity
	}
	return ExchangeOK
}

func (inv *Inventory) Move(invType constant.InventoryType, src, dst int16) bool {
	inven := inv.tabs[invType]
	if inven == nil {
		return false
	}
	if dst < 1 || dst > int16(inven.slotLimit) || src == dst {
		return false
	}
	srcItem, ok := inven.items[src]
	if !ok {
		return false
	}

	dstItem, ok := inven.items[dst]
	if !ok {
		inven.items[dst] = srcItem
		delete(inven.items, src)
		inv.owner.listener.OnSwapInventorySlot(inv.owner, invType, src, dst, 0)
		return true
	}

	if !inven.Stackable(srcItem, dstItem) {
		inven.items[src], inven.items[dst] = dstItem, srcItem
		inv.owner.listener.OnSwapInventorySlot(inv.owner, invType, src, dst, 0)
		return true
	}

	moved := min(srcItem.GetCount(), srcItem.GetModel().GetCapacity()-dstItem.GetCount())
	dstItem.Increase(moved)
	if srcItem.Reduce(moved) == 0 {
		inv.owner.listener.OnFullMergeInventorySlot(inv.owner, invType, src, dst, dstItem.GetCount())
		delete(inven.items, src)
	} else {
		inv.owner.listener.OnPartialMergeInventorySlot(inv.owner, invType, src, dst, srcItem.GetCount(), dstItem.GetCount())
	}
	return true
}

func (inv *Inventory) canReceive(itemID uint32, count uint16) bool {
	return (ExchangeSpec{Reward: ExchangeSide{Items: map[uint32]uint16{itemID: count}}}).Valid(inv.owner, inv.owner.escrow) == ExchangeOK
}

func (inv *Inventory) checkReceive(item Item) ExchangeResult {
	var spec ExchangeSpec
	spec.Reward.include(item, item.GetCount())
	return spec.Valid(inv.owner, inv.owner.escrow)
}
