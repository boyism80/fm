package load

import (
	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// wealth is what a character holds in meso: its meso, its use items at the lowest shop price it pays for them again
// (supplies; an item no shop sells at the price a shop pays for it; stars and bullets a price a stack, and what the
// shop's recharge takes for those in it), and its etc items and the equipment it carries
// but does not wear at the price a shop pays for them (goods), as the forecast prices the loot it sells.
type wealth struct {
	meso, supplies, goods int64
}

func newWealth(b *bot.Bot, resources *wz.Resources) wealth {
	w := wealth{meso: int64(b.Meso)}
	for _, slot := range b.Items[constant.InventoryTypeConsume] {
		price := 0
		for _, shop := range resources.Shops {
			if it := shop.Find(slot.ItemID); it != nil && it.Price > 0 && (price == 0 || it.Price < price) {
				price = it.Price
			}
		}
		if price == 0 {
			if item := resources.Items[slot.ItemID]; item != nil {
				price = item.SellPrice(1)
			}
		}
		if c, ok := resources.Items[slot.ItemID].(*wz.Consume); ok && c.GetTraits()&constant.ItemTraitRechargeable != 0 {
			w.supplies += int64(price) + int64(c.UnitPrice*float64(slot.Count))
			continue
		}
		w.supplies += int64(price) * int64(slot.Count)
	}
	for _, tab := range []constant.InventoryType{constant.InventoryTypeEquipment, constant.InventoryTypeETC} {
		for at, slot := range b.Items[tab] {
			if item := resources.Items[slot.ItemID]; item != nil && at > 0 {
				w.goods += int64(item.SellPrice(max(slot.Count, 1)))
			}
		}
	}
	return w
}

func (w wealth) total() int64 {
	return w.meso + w.supplies + w.goods
}
