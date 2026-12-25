package load

import (
	"fmt"
	"log"
	"strings"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// The admin command's reply once the account holds the cash it added (Character.AddCash).
const cashAdded = "캐시 잔액"

const cashNX = 0

type cashState int

const (
	cashHome cashState = iota
	cashFunding
	cashEntering
	cashMoving
	cashShopping
	cashLeaving
	cashDone
)

type cashShop struct {
	a     *BotActor
	state cashState
	buys  []*wz.Commodity
	back  bool
}

type cashMoved struct {
	err error
}

func newCashShop(a *BotActor) *cashShop {
	return &cashShop{a: a}
}

func (c *cashShop) wants() []*wz.Commodity {
	a := c.a
	w := a.brain.world
	cash := a.b.Items[constant.InventoryTypeCash]
	var skills constant.PetSkill
	var out []*wz.Commodity
	if slot, _, ok := a.pet.carried(); ok {
		skills = cash[slot].PetSkills
	} else if sale, ok := w.sales[kitPet]; ok {
		out = append(out, sale)
	}
	held := make(map[uint32]bool)
	for _, it := range cash {
		held[it.ItemID] = true
	}
	for _, skill := range kitPetSkills {
		item := w.teachers[skill]
		if skills&skill != 0 || item == 0 || held[item] {
			continue
		}
		out = append(out, w.sales[item])
	}
	return out
}

func (c *cashShop) tick() bool {
	if c.state != cashHome {
		return c.state != cashDone
	}
	c.buys = c.wants()
	if len(c.buys) == 0 {
		c.state = cashDone
		return false
	}
	cost := 0
	for _, sale := range c.buys {
		cost += int(sale.Price)
	}
	c.a.ready = false
	c.state = cashFunding
	c.a.say(fmt.Sprintf("/캐시얻기 %d", cost))
	return true
}

func (c *cashShop) moving() bool {
	return c.state == cashMoving
}

func (c *cashShop) receive(pkt any) {
	a := c.a
	switch p := pkt.(type) {
	case *response.Notice:
		if c.state == cashFunding && strings.Contains(p.Message, cashAdded) {
			c.state = cashEntering
			_ = a.b.Send(&request.EnterCashShop{})
		}
	case *response.SwitchChannel:
		if c.state != cashEntering && c.state != cashLeaving {
			return
		}
		c.back = c.state == cashLeaving
		c.state = cashMoving
		enter := a.b.EnterCashShop
		if c.back {
			enter = a.b.EnterChannel
		}
		go func() {
			a.root.Send(a.self, &cashMoved{err: enter(p.IP, p.Port)})
		}()
	case *response.ServerBlocked:
		if c.state == cashEntering || c.state == cashLeaving {
			c.fail(fmt.Sprintf("server blocked %d", p.Reason))
		}
	case *response.CashShopResult:
		if c.state != cashShopping {
			return
		}
		switch p.Kind {
		case pconst.CashShopResultBought:
			c.takeOut()
		case pconst.CashShopResultTakenOut:
			c.buys = c.buys[1:]
			c.next()
		case pconst.CashShopResultBuyFailed, pconst.CashShopResultTakeOutFailed:
			log.Printf("%s cash shop: %d failed %d", a.b.Name, p.Kind, p.Failure)
			c.buys = nil
			c.next()
		}
	}
}

func (c *cashShop) moved() {
	a := c.a
	a.listen()
	if !c.back {
		c.state = cashShopping
		c.next()
		return
	}
	c.state = cashDone
	a.mobs.clear()
	a.body.placed()
	a.session()
}

func (c *cashShop) next() {
	a := c.a
	if len(c.buys) == 0 {
		c.state = cashLeaving
		_ = a.b.Send(&request.LeaveCashShop{})
		return
	}
	for _, item := range a.b.Locker {
		if item.ItemID == c.buys[0].ItemID {
			c.takeOut()
			return
		}
	}
	_ = a.b.Send(&request.CashShopOperation{Action: request.CashShopActionBuy, Currency: cashNX, CommoditySN: c.buys[0].SN})
}

func (c *cashShop) takeOut() {
	a := c.a
	for _, item := range a.b.Locker {
		if item.ItemID == c.buys[0].ItemID {
			_ = a.b.Send(&request.CashShopOperation{Action: request.CashShopActionTakeOut, Serial: item.Serial,
				InventoryType: uint8(item.ItemID / 1000000)})
			return
		}
	}
}

func (c *cashShop) fail(why string) {
	a := c.a
	log.Printf("%s cash shop trip: %s", a.b.Name, why)
	c.state = cashDone
	a.ready = true
}
