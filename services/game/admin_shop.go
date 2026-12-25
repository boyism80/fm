package game

import (
	"fmt"
	"math"

	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	lua "github.com/yuin/gopher-lua"
)

// AdminShopGoods with a negative price is bought from the player instead of sold. A character trades up to Daily a day.
type AdminShopGoods struct {
	ItemID uint32
	Price  int32
	Closed bool
	Daily  uint16
}

func (g *AdminShopGoods) recordKey() string {
	return fmt.Sprintf("admin_shop.%d", g.ItemID)
}

func (g *AdminShopGoods) LeftToday(ch *Character) uint16 {
	return uint16(max(int64(g.Daily)-ch.records.Get(g.recordKey()), 0))
}

func (g *AdminShopGoods) exchange(count uint16) (ExchangeSpec, bool) {
	items := ExchangeSide{Items: map[uint32]uint16{g.ItemID: count}}
	total := int64(g.Price) * int64(count)
	if max(total, -total) > math.MaxInt32 {
		return ExchangeSpec{}, false
	}
	if g.Price < 0 {
		return ExchangeSpec{Cost: items, Reward: ExchangeSide{Meso: int32(-total)}}, true
	}
	return ExchangeSpec{Cost: ExchangeSide{Meso: int32(total)}, Reward: items}, true
}

// AdminShop trades for as long as its Host stays on the map, or without an end if it has none. A shop with an Answer
// only shows what the client does with it: every trade that could be made is answered so, and nothing changes hands.
type AdminShop struct {
	NpcID    uint32
	Host     *Npc
	Goods    []AdminShopGoods
	AsksWish bool
	Answer   *pconst.AdminShopResult

	open    bool
	reopens bool
}

func (s *AdminShop) opened() bool {
	return s != nil && s.open
}

func (d *Dialog) OpenAdminShop(thread *lua.LState, shop *AdminShop) error {
	if !d.canOpenWindow(thread) {
		return ErrDialogBusy
	}
	d.adminShop = shop
	d.showAdminShop()
	return nil
}

func (d *Dialog) showAdminShop() {
	d.adminShop.open = true
	d.adminShop.reopens = false
	d.owner.listener.OnOpenAdminShop(d.owner, d.adminShop)
}

// ReopenAdminShop answers the client that closed the shop after some results and asks for the goods again.
func (d *Dialog) ReopenAdminShop(npcID uint32) error {
	if d.adminShop == nil || !d.adminShop.reopens || d.adminShop.NpcID != npcID || !d.canOpenWindow(nil) {
		return ErrDialogNotExpected
	}
	d.showAdminShop()
	return nil
}

func (d *Dialog) TradeAdminShop(goodsID uint32, count uint16) {
	if !d.adminShop.opened() {
		return
	}
	result := d.adminShop.trade(d.owner, goodsID, count)
	d.adminShop.reopens = result.Reopens()
	d.owner.listener.OnAdminShopResult(d.owner, result)
}

func (d *Dialog) CloseAdminShop() {
	if d.adminShop == nil {
		return
	}
	if !d.adminShop.reopens {
		d.adminShop = nil
		return
	}
	d.adminShop.open = false
}

func (s *AdminShop) trade(ch *Character, goodsID uint32, count uint16) pconst.AdminShopResult {
	if goodsID == 0 || goodsID > uint32(len(s.Goods)) || (s.Host != nil && !ch.GetMap().HasNpc(s.Host)) {
		return pconst.AdminShopResultNotOffered
	}
	goods := &s.Goods[goodsID-1]
	left := goods.LeftToday(ch)
	switch {
	case goods.Closed:
		return pconst.AdminShopResultClosed
	case left == 0:
		return pconst.AdminShopResultClosedToday
	case count == 0 || count > left:
		return pconst.AdminShopResultTooMany
	case s.Answer != nil:
		return *s.Answer
	}
	result := goods.trade(ch, count)
	if result == pconst.AdminShopResultTraded {
		ch.records.Add(goods.recordKey(), int64(count), RecordReset{kind: RecordResetDaily})
	}
	return result
}

func (g *AdminShopGoods) trade(ch *Character, count uint16) pconst.AdminShopResult {
	spec, ok := g.exchange(count)
	if !ok {
		return pconst.AdminShopResultTooMany
	}
	switch ch.Exchange(spec) {
	case ExchangeOK:
		return pconst.AdminShopResultTraded
	case ExchangeLackCost:
		if g.Price < 0 {
			return pconst.AdminShopResultTooMany
		}
		return pconst.AdminShopResultLackMeso
	case ExchangeOnlyHeld:
		ch.listener.OnMessage(ch, constant.MsgPopup, "한 개만 가질 수 있는 아이템입니다.")
	default:
		if g.Price < 0 {
			return pconst.AdminShopResultMesoFull
		}
		ch.listener.OnMessage(ch, constant.MsgPopup, "인벤토리에 빈 칸이 부족합니다.")
	}
	return pconst.AdminShopResultUntold
}
