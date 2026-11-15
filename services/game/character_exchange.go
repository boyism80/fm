package game

import (
	"github.com/boyism80/fm/core/clock"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

func (ch *Character) itemModel(itemID uint32) wz.Item {
	if ch == nil || ch.gameWorld == nil {
		return nil
	}
	resources := ch.gameWorld.GetResources()
	if resources == nil {
		return nil
	}
	return resources.Items[itemID]
}

// A reward's exp past the max level is dropped when it is granted, so only the cost is checked.
func (ch *Character) validateExpExchange(costExp uint32) ExchangeResult {
	if ch == nil {
		return ExchangeLackCost
	}
	if costExp > 0 && ch.exp < costExp {
		return ExchangeLackCost
	}
	return ExchangeOK
}

func (ch *Character) Exchange(spec ExchangeSpec) ExchangeResult {
	result := spec.Valid(ch, ch.escrow)
	if result != ExchangeOK {
		return result
	}
	ch.payExchangeCost(spec.Cost)
	ch.grantExchangeReward(spec.Reward)
	return ExchangeOK
}

// ExchangeByScript runs Exchange then reports cost and reward item counts in chat mode.
func (ch *Character) ExchangeByScript(spec ExchangeSpec) ExchangeResult {
	result := ch.Exchange(spec)
	if result != ExchangeOK || ch.listener == nil {
		return result
	}
	for id, count := range spec.Cost.Items {
		if count > 0 {
			ch.listener.OnShowItemGain(ch, id, -int32(count), constant.ShowItemGainTypeChat)
		}
	}
	for id, count := range spec.Reward.Items {
		if count > 0 {
			ch.listener.OnShowItemGain(ch, id, int32(count), constant.ShowItemGainTypeChat)
		}
	}
	for _, obj := range spec.Reward.objects {
		if obj.count > 0 && obj.item != nil {
			ch.listener.OnShowItemGain(ch, obj.item.GetModel().GetID(), int32(obj.count), constant.ShowItemGainTypeChat)
		}
	}
	return ExchangeOK
}

func (ch *Character) payExchangeCost(side ExchangeSide) {
	if side.isEmpty() {
		return
	}
	if side.Meso > 0 {
		ch.inventory.removeMesoUnchecked(side.Meso)
	}
	ch.stats.gainPopulation(-side.Population)
	for id, count := range side.Items {
		if count == 0 {
			continue
		}
		ch.inventory.removeByItemIDCountUnchecked(id, count)
	}
	for _, skill := range side.Skills {
		if skill.SkillID == 0 {
			continue
		}
		ch.skills.Remove(skill.SkillID)
	}
}

func (ch *Character) grantExchangeReward(side ExchangeSide) {
	if side.isEmpty() {
		return
	}
	if side.Meso > 0 {
		ch.inventory.gainMesoUnchecked(side.Meso)
	}
	for id, count := range side.Items {
		if count == 0 {
			continue
		}
		if ch.gameWorld == nil {
			continue
		}
		item, err := NewItem(id, count, ch.gameWorld)
		if err != nil {
			continue
		}
		if eq, ok := item.(Equipment); ok {
			if side.Randomize {
				if em, ok := eq.GetModel().(wz.Equipment); ok {
					eq.GetEquipmentCore().RandomizeStats(em)
				}
			}
			core := eq.GetEquipmentCore()
			core.SetBonus(side.Bonus)
			core.SetStats(side.Stats)
		}
		if period := side.Period[id]; period > 0 {
			item.SetExpiration(clock.Now().Add(period))
		}
		ch.inventory.addItemUnchecked(item, true)
	}
	for _, obj := range side.objects {
		ch.inventory.addItemUnchecked(obj.item.Clone(obj.count), true)
	}
	if side.Exp > 0 {
		ch.addExpUnchecked(side.Exp)
	}
	ch.stats.gainPopulation(side.Population)
	if side.SkillPoint > 0 {
		ch.points.SetSP(ch.points.sp+side.SkillPoint, true)
	}
	for _, skill := range side.Skills {
		ch.skills.grant(skill)
	}
}

func exchangeSkillTargetLevel(current int, rewardLevel int) int {
	if rewardLevel <= 0 {
		if current > 0 {
			return current
		}
		return 1
	}
	if current > rewardLevel {
		return current
	}
	return rewardLevel
}
