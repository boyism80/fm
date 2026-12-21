package load

import (
	"maps"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// shopExec walks to the shop NPC, opens the shop, and either sells the loot (sells) and the potions the brain has no
// use for (Action.Surplus), or recharges every throwing star or bullet slot and buys what the brain asked for, then
// closes the shop. Each transaction waits for the server's confirm, as the client does.
type shopExec struct {
	act       *Action
	approach  npcApproach
	clicked   time.Time
	shop      *wz.Shop
	queue     []request.ShopTransaction
	sentAt    time.Time
	confirmed int
}

func newShopExec(a *BotActor, act *Action) *shopExec {
	return &shopExec{act: act}
}

func (e *shopExec) tick(a *BotActor) status {
	if e.clicked.IsZero() {
		oid, st, near := e.approach.tick(a, e.act.NPC)
		if !near {
			return st
		}
		if err := a.b.Send(&request.NpcClick{OID: oid}); err != nil {
			return failWith("SEND")
		}
		e.clicked = a.now
		return status{kind: running}
	}

	if e.shop == nil {
		if a.now.Sub(e.clicked) > answerTimeout {
			return failWith("NO_SHOP")
		}
		return status{kind: running}
	}

	if !e.sentAt.IsZero() {
		if a.now.Sub(e.sentAt) > answerTimeout {
			e.close(a)
			return failWith("REFUSED")
		}
		return status{kind: running}
	}
	if len(e.queue) == 0 {
		e.close(a)
		if e.confirmed == 0 {
			return failWith("NOTHING_TO_TRADE")
		}
		return status{kind: done}
	}
	tx := e.queue[0]
	e.queue = e.queue[1:]
	if err := a.b.Send(&request.NpcShop{Mode: tx.GetMode(), Transaction: tx}); err != nil {
		return failWith("SEND")
	}
	e.sentAt = a.now
	return status{kind: running}
}

// plan lists the transactions once the shop is open: the loot to sell, the stars to recharge for a buy that names
// no item, or the purchase in slot-sized lots.
func (e *shopExec) plan(a *BotActor) {
	if e.act.Kind == "sell" {
		surplus := maps.Clone(e.act.Surplus)
		for _, t := range []constant.InventoryType{constant.InventoryTypeEquipment, constant.InventoryTypeConsume, constant.InventoryTypeETC} {
			for slot, item := range a.b.Items[t] {
				if slot <= 0 {
					continue
				}
				count := max(item.Count, 1)
				if !a.sells(t, item.ItemID) {
					count = uint16(min(int(item.Count), surplus[item.ItemID]))
					if count == 0 {
						continue
					}
					surplus[item.ItemID] -= int(count)
				}
				e.queue = append(e.queue, &request.SellTransaction{Slot: slot, ItemID: item.ItemID, Quantity: count})
			}
		}
		return
	}
	if e.act.Item == 0 {
		weapon := a.stats().weapon
		if !weapon.recharges {
			return
		}
		for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
			if !weapon.fires(item.ItemID) || e.shop.Find(item.ItemID) == nil {
				continue
			}
			if int(item.Count) < a.rechargeTo(item.ItemID) {
				e.queue = append(e.queue, &request.RechargeTransaction{Slot: slot})
			}
		}
		return
	}
	if e.act.Count <= 0 || e.shop.Find(e.act.Item) == nil {
		return
	}
	model := a.wz.Items[e.act.Item]
	if model == nil {
		return
	}
	if model.GetTraits()&constant.ItemTraitRechargeable != 0 {
		for range e.act.Count {
			e.queue = append(e.queue, &request.BuyTransaction{ItemID: e.act.Item, Quantity: 1})
		}
		return
	}
	lot := max(int(model.GetCapacity()), 1)
	for left := e.act.Count; left > 0; left -= lot {
		e.queue = append(e.queue, &request.BuyTransaction{ItemID: e.act.Item, Quantity: uint16(min(left, lot))})
	}
}

// keeps is whether the bot keeps drop d: meso, loot it sells, or a supply the shops sell that it would buy.
func (a *BotActor) keeps(d bot.Drop) bool {
	if d.ItemID == 0 {
		return d.Meso > 0
	}
	tab := constant.InventoryType(d.ItemID / 1000000)
	if a.sells(tab, d.ItemID) {
		return true
	}
	_, priced := a.brain.world.prices[d.ItemID]
	return tab == constant.InventoryTypeConsume && priced
}

// lootWorth is what a drop brings the bot: its meso, or what its item is worth to it (itemWorth).
func (a *BotActor) lootWorth(d bot.Drop) int64 {
	if d.ItemID == 0 {
		return int64(d.Meso)
	}
	return a.itemWorth(d.ItemID)
}

// itemWorth is the price a shop pays for an item the bot sells as loot, or what it pays for a supply it drinks; 0 for
// one it leaves.
func (a *BotActor) itemWorth(itemID uint32) int64 {
	tab := constant.InventoryType(itemID / 1000000)
	if a.sells(tab, itemID) {
		return int64(a.wz.Items[itemID].SellPrice(1))
	}
	if tab != constant.InventoryTypeConsume {
		return 0
	}
	return int64(a.brain.world.prices[itemID])
}

// sells reports whether the bot sells the item it carries in tab as loot: equipment it does not wear, etc items, and
// use items it has no use for, neither a drink of HP or of MP (one that fills both, as an Elixir, counts for each:
// bag.potions) nor a scroll that moves it nor what its weapon shoots nor food its pet eats. A quest item, one the shops do not take, one worth nothing,
// and one a skill it has uses up, such as the Summoning Rock of Shadow Partner in the etc tab, stay.
func (a *BotActor) sells(tab constant.InventoryType, itemID uint32) bool {
	model := a.wz.Items[itemID]
	if model == nil || model.GetPrice() <= 0 || model.GetTraits()&(constant.ItemTraitQuest|constant.ItemTraitNotSale) != 0 {
		return false
	}
	for id := range a.b.Skills {
		if d := a.skill(id); d != nil && uint32(d.ItemCon) == itemID {
			return false
		}
	}
	if tab != constant.InventoryTypeConsume {
		return true
	}
	if c, ok := model.(*wz.Consume); ok {
		effect := c.ActiveEffect
		if effect.HP > 0 || effect.HPRate > 0 || effect.MP > 0 || effect.MPRate > 0 || c.MoveTo > 0 {
			return false
		}
	}
	if attack, _ := a.boost(itemID); attack > 0 {
		return false
	}
	return !a.stats().weapon.fires(itemID) && a.pet.fills(itemID) == 0
}

func (e *shopExec) close(a *BotActor) {
	_ = a.b.Send(&request.NpcShop{Mode: 3})
	e.shop = nil
}

func (e *shopExec) receive(a *BotActor, pkt any) {
	switch pkt.(type) {
	case *response.OpenNpcShop:
		if e.shop != nil {
			return
		}
		e.shop = a.wz.Shops[e.act.NPC]
		if e.shop == nil {
			e.shop = &wz.Shop{}
		}
		e.plan(a)
	case *response.ConfirmShopTransaction:
		e.sentAt = time.Time{}
		e.confirmed++
		if e.act.Kind == "sell" {
			a.metrics.add(&a.metrics.Sales, 1)
			return
		}
		a.metrics.add(&a.metrics.Purchases, 1)
		if it := e.shop.Find(e.act.Item); it != nil {
			a.paid[e.act.Item] = it.Price
		}
	}
}

func (e *shopExec) stop(a *BotActor) {
	if e.shop != nil {
		e.close(a)
	}
	e.approach.stop(a)
}
