package game

import (
	"math/rand"
	"slices"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/response"
)

func (inv *Inventory) Make(typ pconst.ItemMakerType, itemID uint32, catalyst bool, enhancers []uint32, slot int16) {
	inv.owner.listener.OnItemMakerResult(inv.owner, inv.make(typ, itemID, catalyst, enhancers, slot))
}

func (inv *Inventory) make(typ pconst.ItemMakerType, itemID uint32, catalyst bool, enhancers []uint32, slot int16) *response.ItemMakerResult {
	if inv.owner.GetHp() == 0 || inv.owner.gameWorld == nil {
		return makerFailed()
	}
	switch typ {
	case pconst.ItemMakerTypeMake, pconst.ItemMakerTypeMakeGem:
		return inv.makeItem(typ, itemID, catalyst, enhancers)
	case pconst.ItemMakerTypeCrystal:
		return inv.makeCrystal(itemID)
	case pconst.ItemMakerTypeDisassemble:
		return inv.disassemble(slot, itemID)
	}
	return makerFailed()
}

func makerFailed() *response.ItemMakerResult {
	return &response.ItemMakerResult{Result: pconst.ItemMakerResultFailed}
}

func (inv *Inventory) makerRefused(result ExchangeResult, rewardID uint32) *response.ItemMakerResult {
	model := inv.owner.itemModel(rewardID)
	if result != ExchangeLackCapacity || model == nil {
		return makerFailed()
	}
	return &response.ItemMakerResult{Result: pconst.ItemMakerNoSlot(uint8(model.GetInventoryType()))}
}

func (inv *Inventory) makeItem(typ pconst.ItemMakerType, itemID uint32, catalyst bool, enhancers []uint32) *response.ItemMakerResult {
	resources := inv.owner.gameWorld.GetResources()
	recipe := resources.ItemMake[itemID]
	if recipe == nil || int(inv.owner.GetLevel()) < recipe.RequiredLevel || inv.owner.skills.makerLevel() < recipe.RequiredSkillLevel {
		return makerFailed()
	}
	if recipe.Classes != nil && !slices.ContainsFunc(recipe.Classes, inv.owner.class.Of) {
		return makerFailed()
	}
	if recipe.RequiredItem != 0 && !inv.HasItem(recipe.RequiredItem) {
		return makerFailed()
	}
	if recipe.RequiredEquip != 0 {
		owned := inv.HasItem(recipe.RequiredEquip)
		for _, equipment := range inv.equipped {
			if equipment.GetModel().GetID() == recipe.RequiredEquip {
				owned = true
			}
		}
		if !owned {
			return makerFailed()
		}
	}
	if len(enhancers) > recipe.EnhancerCount {
		return makerFailed()
	}

	cost := ExchangeSide{Items: make(map[uint32]uint16)}
	for _, ingredient := range recipe.Ingredients {
		if ingredient.Count > ^uint16(0)-cost.Items[ingredient.ItemID] {
			return makerFailed()
		}
		cost.Items[ingredient.ItemID] += ingredient.Count
	}
	rate := 1
	if catalyst {
		if recipe.Catalyst == 0 {
			return makerFailed()
		}
		cost.Items[recipe.Catalyst]++
		rate += 5
	}
	gems := make([]wz.Item, 0, len(enhancers))
	for _, enhancerID := range enhancers {
		model := resources.Items[enhancerID]
		if model == nil || model.GetTraits()&constant.ItemTraitMakerGem == 0 {
			return makerFailed()
		}
		cost.Items[enhancerID]++
		rate += 3 * (int(enhancerID%10) + 1)
		gems = append(gems, model)
	}

	// The client shows and checks this price before sending the request.
	meso := int(recipe.Meso) + max(int(recipe.Meso)/10*rate, 0)
	cost.Meso = int32(meso - meso%1000)

	rewardID := recipe.ItemID
	rewardCount := recipe.Count
	if len(recipe.RandomRewards) > 0 {
		total := 0
		for _, reward := range recipe.RandomRewards {
			total += reward.Weight
		}
		roll := rand.Intn(total)
		for _, reward := range recipe.RandomRewards {
			roll -= reward.Weight
			if roll < 0 {
				rewardID = reward.ItemID
				rewardCount = reward.Count
				break
			}
		}
	}

	destroyed := catalyst && rand.Intn(10) == 0
	spec := ExchangeSpec{Cost: cost}
	if !destroyed {
		spec.Reward.Items = map[uint32]uint16{rewardID: rewardCount}
	}
	if result := spec.Valid(inv.owner, inv.owner.escrow); result != ExchangeOK {
		return inv.makerRefused(result, rewardID)
	}

	var made Item
	if !destroyed {
		item, err := NewItem(rewardID, rewardCount, inv.owner.gameWorld)
		if err != nil {
			return makerFailed()
		}
		if equipment, ok := item.(Equipment); ok {
			model, ok := equipment.GetModel().(wz.Equipment)
			if !ok {
				return makerFailed()
			}
			for _, gem := range gems {
				bonus := gem.GetMakerBonus()
				equipment.GetEquipmentCore().AddBonus(bonus)
				equipment.GetEquipmentCore().RandomizeMakerOption(model, bonus["randOption"], bonus["randStat"])
			}
			if catalyst {
				equipment.GetEquipmentCore().RandomizeStatsAbove(model)
			}
		}
		made = item
	}

	inv.owner.payExchangeCost(spec.Cost)
	result := &response.ItemMakerResult{
		Result: pconst.ItemMakerResultDestroyed,
		Type:   typ,
		Gems:   enhancers,
		Meso:   uint32(cost.Meso),
	}
	for _, ingredient := range recipe.Ingredients {
		result.Items = append(result.Items, response.ItemMakerItem{ItemID: ingredient.ItemID, Count: uint32(ingredient.Count)})
	}
	if catalyst {
		result.Catalyst = recipe.Catalyst
	}
	if made != nil {
		inv.addItemUnchecked(made, true)
		result.Result = pconst.ItemMakerResultSuccess
		result.Item = response.ItemMakerItem{ItemID: rewardID, Count: uint32(rewardCount)}
	}
	return result
}

func (inv *Inventory) makeCrystal(itemID uint32) *response.ItemMakerResult {
	model := inv.owner.itemModel(itemID)
	if model == nil {
		return makerFailed()
	}
	crystalID := inv.makerCrystalID(model.GetMakerLevel())
	if crystalID == 0 {
		return makerFailed()
	}
	spec := ExchangeSpec{
		Cost:   ExchangeSide{Items: map[uint32]uint16{itemID: 100}},
		Reward: ExchangeSide{Items: map[uint32]uint16{crystalID: 1}},
	}
	if result := inv.owner.Exchange(spec); result != ExchangeOK {
		return inv.makerRefused(result, crystalID)
	}
	return &response.ItemMakerResult{
		Type:  pconst.ItemMakerTypeCrystal,
		Item:  response.ItemMakerItem{ItemID: crystalID, Count: 1},
		Items: []response.ItemMakerItem{{ItemID: itemID, Count: 100}},
	}
}

func (inv *Inventory) disassemble(slot int16, itemID uint32) *response.ItemMakerResult {
	item := inv.GetItem(constant.InventoryTypeEquipment, slot)
	equipment, ok := item.(Equipment)
	if !ok || item.GetModel().GetID() != itemID || item.GetModel().GetTraits()&(constant.ItemTraitTradeBlock|constant.ItemTraitAccountSharable) != 0 {
		return makerFailed()
	}
	model, ok := item.GetModel().(wz.Equipment)
	if !ok {
		return makerFailed()
	}
	crystalID := inv.makerCrystalID(int(model.GetRequired().Level))
	if crystalID == 0 {
		return makerFailed()
	}

	quality := equipment.GetEquipmentCore().bonusStats.quality()
	count := 3 + rand.Intn(5)
	if model.GetEquipmentType() == constant.EquipmentTypeWeapon || model.GetEquipmentType() == constant.EquipmentTypeLongcoat {
		count = 5 + rand.Intn(7)
	}
	if quality > 0 {
		count += rand.Intn(quality) + 1
	} else if quality < 0 {
		count -= rand.Intn(-quality + 1)
	}
	count = max(count, 1)

	// The client shows and checks this price before sending the request.
	base := 150
	switch quality {
	case -1:
		base = 100
	case 1:
		base = 200
	case 2:
		base = 250
	case 3:
		base = 300
	}
	meso := base * (item.GetModel().GetPrice() / 10) / 100
	spec := ExchangeSpec{
		Cost:   ExchangeSide{Meso: int32(meso - meso%1000)},
		Reward: ExchangeSide{Items: map[uint32]uint16{crystalID: uint16(count)}},
	}
	if result := spec.Valid(inv.owner, inv.owner.escrow); result != ExchangeOK {
		return inv.makerRefused(result, crystalID)
	}
	if !inv.RemoveItem(constant.InventoryTypeEquipment, slot, 1) {
		return makerFailed()
	}
	inv.owner.payExchangeCost(spec.Cost)
	inv.owner.grantExchangeReward(spec.Reward)
	return &response.ItemMakerResult{
		Type:  pconst.ItemMakerTypeDisassemble,
		Item:  response.ItemMakerItem{ItemID: itemID, Count: 1},
		Items: []response.ItemMakerItem{{ItemID: crystalID, Count: uint32(count)}},
		Meso:  uint32(spec.Cost.Meso),
	}
}

func (inv *Inventory) makerCrystalID(level int) uint32 {
	if level < 31 {
		return 0
	}
	if level <= 50 {
		return 4260000
	}
	return 4260000 + uint32(min((level-41)/10, 8))
}
