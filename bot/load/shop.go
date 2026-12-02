package load

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// A player clicks an NPC from this close.
const npcReach = 100

// shopExec walks to the shop NPC, opens the shop, recharges every throwing star or bullet slot, buys what the
// brain asked for, and closes the shop. Each transaction waits for the server's confirm, as the client does.
type shopExec struct {
	act     *Action
	walk    *moveExec
	clicked time.Time
	shop    *wz.Shop
	queue   []request.ShopTransaction
	sentAt  time.Time
}

func newShopExec(a *BotActor, act *Action) *shopExec {
	return &shopExec{act: act}
}

func (e *shopExec) tick(a *BotActor) status {
	oid, ok := a.b.FindNPC(e.act.NPC)
	if !ok {
		return failWith("NO_NPC")
	}
	npc := a.b.NPCs[oid]
	me, _ := a.b.Position(a.wz)

	if e.clicked.IsZero() {
		if absDiff(me.X, npc.Position.X) > npcReach || absDiff(me.Y, npc.Cy) > 60 {
			if e.walk == nil {
				e.walk = newMoveExec(a, types.Point[int16]{X: npc.Position.X, Y: npc.Cy})
			}
			st := e.walk.tick(a)
			if st.kind == done {
				e.walk = nil
				return status{kind: running}
			}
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

// plan lists the transactions once the shop is open: recharges first, then the purchase in slot-sized lots.
func (e *shopExec) plan(a *BotActor) {
	wt := a.stats().weaponType
	if wt == 47 || wt == 49 {
		for slot, item := range a.b.Items[constant.InventoryTypeConsume] {
			if !projectileFor(wt, item.ItemID) || e.shop.Find(item.ItemID) == nil {
				continue
			}
			if model := a.wz.Items[item.ItemID]; model != nil && item.Count < model.GetCapacity() {
				e.queue = append(e.queue, &request.RechargeTransaction{Slot: slot})
			}
		}
	}
	if e.act.Item == 0 || e.act.Count <= 0 || e.shop.Find(e.act.Item) == nil {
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

func (e *shopExec) close(a *BotActor) {
	_ = a.b.Send(&request.NpcShop{Mode: 3})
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
		a.metrics.add(&a.metrics.Purchases, 1)
	}
}

func (e *shopExec) stop(a *BotActor) {
	if e.shop != nil {
		e.close(a)
	}
	if e.walk != nil {
		e.walk.stop(a)
	}
}
