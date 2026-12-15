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

// The currency a commodity is bought with: NX cash.
const cashNX = 0

// cashState is where the bot is on its trip to the cash shop.
type cashState int

const (
	cashHome     cashState = iota // in the field, not on a trip
	cashFunding                   // asked for the cash the trip spends
	cashEntering                  // asked the channel to send it to the cash shop
	cashMoving                    // between servers: the connection is being replaced
	cashShopping                  // in the cash shop, buying and taking out one item at a time
	cashLeaving                   // asked the cash shop to send it back to the channel
	cashDone                      // the trip is over, or failed and is not tried again
)

// cashShop is the bot's trip to the cash shop for its pet and the skill items that teach it (kitPetSkills), as a
// player buys them: the account gets the NX they cost from the admin command, as the kit gets its meso; the bot goes
// to the cash shop, buys each, takes it out of the locker into its cash tab, and comes back to the channel, where the
// pet learns from the items (pet.teach). The bot is not ready while it is away.
type cashShop struct {
	a     *BotActor
	state cashState
	// buys are what the trip has yet to take out, first first.
	buys []*wz.Commodity
	// back is whether the server change under way returns the bot to the channel.
	back bool
}

// cashMoved is the end of a server change the trip asked for.
type cashMoved struct {
	err error
}

func newCashShop(a *BotActor) *cashShop {
	return &cashShop{a: a}
}

// wants is what the bot lacks of its pet and the skill items to teach it, as the cash shop sells them: the pet while
// it carries none, and the item of each kit skill its pet lacks that it does not carry.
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

// tick starts the trip once the bot lacks what it buys there, and reports whether the bot is away on it.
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

// moving reports whether the bot's connection is being replaced, when the old one closing is no loss.
func (c *cashShop) moving() bool {
	return c.state == cashMoving
}

// receive follows the trip on what the servers send.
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

// moved goes on once the connection is replaced: in the cash shop it buys, back in the channel the field starts anew
// and the bot asks for the session's admin modes again, which the server keeps only per connection; their reply makes
// it ready.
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

// next takes out what the locker already holds of the next buy, buys it otherwise, and leaves once nothing is left.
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

// takeOut moves the next buy from the locker into its tab.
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

// fail gives up a trip the server refused while the bot is still where it was: it plays on with what it has.
func (c *cashShop) fail(why string) {
	a := c.a
	log.Printf("%s cash shop trip: %s", a.b.Name, why)
	c.state = cashDone
	a.ready = true
}
