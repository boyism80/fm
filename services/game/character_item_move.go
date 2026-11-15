package game

import (
	"fmt"
	"log"
	"maps"

	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

func (ch *Character) canEquip(required wz.RequiredStats) bool {
	total := ch.totalStats()
	return ch.GetLevel() >= required.Level &&
		total.STR >= float64(required.Str) &&
		total.DEX >= float64(required.Dex) &&
		total.INT >= float64(required.Int) &&
		total.LUK >= float64(required.Luk) &&
		ch.stats.population >= required.Popularity
}

func (ch *Character) Equip(actx actor.Context, slot int16, parts constant.EquipmentPartsType) error {
	equipped := maps.Clone(ch.inventory.equipped)
	after, _ := ch.inventory.GetItem(constant.InventoryTypeEquipment, slot).(Equipment)
	if err := ch.inventory.Equip(slot, parts); err != nil {
		return err
	}

	// Equipping a shield or pants can take off the two-handed weapon or the longcoat.
	for other, before := range equipped {
		if other != parts && ch.inventory.equipped[other] == nil {
			ch.onEquipmentChanged(actx, other, before, nil)
		}
	}
	ch.onEquipmentChanged(actx, parts, equipped[parts], after)
	return nil
}

func (ch *Character) Unequip(actx actor.Context, parts constant.EquipmentPartsType, slot int16) error {
	before := ch.inventory.equipped[parts]
	if err := ch.inventory.UnequipToSlot(parts, slot); err != nil {
		return err
	}
	ch.onEquipmentChanged(actx, parts, before, nil)
	return nil
}

func (ch *Character) onEquipmentChanged(actx actor.Context, parts constant.EquipmentPartsType, before, after Equipment) {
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
	luax.CallAsync(actx, root, thread, "on_equipment_changed", ch, int32(parts), beforeArg, afterArg).OnError(func(err error) {
		log.Printf("Failed to call script on_equipment_changed: %v", err)
	})
}

func (ch *Character) DropItem(actx actor.Context, invType constant.InventoryType, slot int16, count uint16) bool {
	if ch.Spectating() {
		return false
	}
	m := ch.GetMap()
	if m == nil {
		return false
	}

	var dropped Item
	if slot < 0 {
		parts := constant.EquipmentPartsType(slot)
		if item := ch.inventory.equipped[parts]; item == nil || item.GetFlags()&constant.ItemFlagLock != 0 {
			return false
		}
		equipment := ch.inventory.RemoveEquipped(parts)
		if equipment == nil {
			return false
		}
		ch.onEquipmentChanged(actx, parts, equipment, nil)
		dropped = equipment
	} else {
		item := ch.inventory.GetItem(invType, slot)
		if item == nil {
			return false
		}
		if _, ok := item.(*Pet); ok {
			return false
		}
		if item.GetFlags()&constant.ItemFlagLock != 0 {
			return false
		}
		// A drop asking for more than the slot holds drops the slot.
		taken, ok := takeCount(item, min(count, item.GetCount()))
		if !ok {
			return false
		}
		count = taken
		dropped = item.Clone(count)
		if !ch.inventory.RemoveItem(invType, slot, count) {
			return false
		}
	}
	restricted := !dropped.prepareFieldDrop()
	if restricted && dropped.GetModel().GetTraits()&constant.ItemTraitPartyQuest == 0 {
		return true
	}
	if err := m.SpawnItem(dropped, ItemSpawn{
		Position:             ch.position,
		From:                 ch.position,
		Owner:                ch.GetID(),
		DropType:             constant.DropTypeFFA,
		PlayerDrop:           true,
		RestrictedPlayerDrop: restricted,
	}); err != nil {
		log.Printf("Failed to spawn item on map: %v", err)
	}
	return true
}

func (ch *Character) DropMeso(amount int32) bool {
	if ch.Spectating() || !ch.IsAlive() {
		return false
	}
	if amount < constant.DropMesoMin || amount > constant.DropMesoMax || amount > ch.inventory.meso {
		return false
	}
	m := ch.GetMap()
	if m == nil {
		return false
	}

	ch.inventory.SetMeso(ch.inventory.meso - amount)
	ch.listener.OnUpdateStats(ch, map[constant.Stat]int32{
		constant.StatMeso: ch.inventory.meso,
	}, true)

	if _, err := m.SpawnMeso(amount, ch.position, ch.position, ch.GetID(), constant.DropTypeFFA, true); err != nil {
		log.Printf("Failed to spawn meso on map: %v", err)
	}
	return true
}

func (ch *Character) loot(obj Object, how constant.RemoveItemType) constant.LootResult {
	if ch.Spectating() || ch.Occupied() {
		return constant.LootFailedInvalidItem
	}
	m := ch.GetMap()
	if m == nil || m.objects[constant.ObjectTypeItem] == nil {
		return constant.LootFailedItemNotFound
	}
	reason := constant.LootFailedInvalidItem
	switch item := obj.(type) {
	case Item:
		fp := item.GetFieldPlacement()
		if fp == nil {
			return constant.LootFailedInvalidItem
		}
		if item.GetModel().GetTraits()&constant.ItemTraitPickUpBlock != 0 {
			return constant.LootFailedBlocked
		}
		if fp.quest > 0 && !ch.quests.Get(fp.quest).IsStarted() {
			return constant.LootFailedNoOwnership
		}
		if !m.canLootFieldDrop(fp, ch) {
			return constant.LootFailedNoOwnership
		}
		if ch.inventory.hasUniqueItem(item.GetModel()) {
			return constant.LootFailedInventoryFull
		}
		if item.GetModel().GetTraits()&constant.ItemTraitConsumeOnPickup != 0 {
			consume, ok := item.(*Consume)
			if !ok {
				return constant.LootFailedInvalidItem
			}
			if !ch.UseConsume(consume) {
				return constant.LootFailedInvalidItem
			}
			reason = constant.LootSuccess
		} else {
			if fp.quest > 0 && !ch.quests.NeedsItem(fp.quest, item.GetModel().GetID()) {
				return constant.LootFailedInventoryFull
			}
			count := item.GetCount()
			added, err := ch.inventory.AddItem(item, false)
			if err != nil {
				log.Printf("Failed to add item: %v", err)
				return constant.LootFailedInventoryFull
			}
			if len(added) == 0 {
				return constant.LootFailedInventoryFull
			}
			gained := count
			if item.GetCount() < count {
				gained = count - item.GetCount()
				reason = constant.LootPartial
			} else {
				reason = constant.LootSuccess
			}
			if gained > 0 && ch.listener != nil {
				ch.listener.OnShowItemGain(ch, item.GetModel().GetID(), int32(gained), constant.ShowItemGainTypeStatus)
			}
		}
	case *Meso:
		if ch.Trading() {
			return constant.LootFailedTrading
		}
		fp := item.GetFieldPlacement()
		if fp == nil {
			return constant.LootFailedInvalidItem
		}
		if !m.canLootFieldDrop(fp, ch) {
			return constant.LootFailedNoOwnership
		}
		var sharers []*Character
		if partyID := ch.party.ID(); partyID != nil {
			if party := m.gameWorld.Systems().Get[*PartySystem]().Get(*partyID); party != nil {
				for _, pm := range party.members {
					if pm == nil || pm.characterID == ch.GetID() {
						continue
					}
					member := m.GetPlayer(pm.characterID)
					if member == nil || member.Trading() {
						continue
					}
					sharers = append(sharers, member)
				}
			}
		}
		mesoCount := item.GetCount32()
		var share int32
		if len(sharers) > 0 {
			share = mesoCount * 40 / 100 / int32(len(sharers))
		}
		if !ch.inventory.GainMeso(mesoCount - share*int32(len(sharers))) {
			return constant.LootFailedMesoFull
		}
		for _, member := range sharers {
			member.inventory.GainMeso(share)
		}
		reason = constant.LootSuccess
	default:
		return constant.LootFailedInvalidItem
	}
	if reason == constant.LootSuccess {
		oid := obj.GetOID()
		if err := m.RemoveItem(oid, how, ch.GetID()); err != nil {
			log.Printf("Failed to remove looted item %d for character %d: %v", oid, ch.GetID(), err)
		}
	}
	return reason
}

func (ch *Character) Loot(oid uint32, position types.Vector2[int16]) error {
	m := ch.GetMap()
	if m == nil {
		ch.listener.OnUpdateStats(ch, nil, true)
		return fmt.Errorf("map not found")
	}
	obj := m.GetItems()[oid]
	if obj == nil {
		ch.listener.OnUpdateStats(ch, nil, true)
		return fmt.Errorf("item not found")
	}
	item, isItem := obj.(Item)
	clientRangeExempt := isItem && item.GetModel().GetID() == constant.ItemLonginusSpear
	if (!clientRangeExempt && position.DistanceSq(obj.GetPosition()) > constant.LootClientRange*constant.LootClientRange) ||
		ch.GetPosition().DistanceSq(obj.GetPosition()) > constant.LootRange*constant.LootRange {
		ch.listener.OnUpdateStats(ch, nil, true)
		return nil
	}
	reason := ch.loot(obj, constant.RemoveItemTypeAnimated)
	if reason == constant.LootPartial {
		ch.listener.OnItemGainFailed(ch, constant.ItemGainFailedTypeFull)
		ch.listener.OnUpdateStats(ch, nil, true)
		return nil
	}
	if reason != constant.LootSuccess {
		switch reason {
		case constant.LootFailedInventoryFull, constant.LootFailedMesoFull:
			ch.listener.OnItemGainFailed(ch, constant.ItemGainFailedTypeFull)
		case constant.LootFailedBlocked:
			ch.listener.OnMessage(ch, constant.MsgPinkText, constant.LootBlockedMessage)
		}
		ch.listener.OnUpdateStats(ch, nil, true)
		return fmt.Errorf("failed to loot item for OID %d", oid)
	}
	return nil
}
