package server

import (
	"github.com/boyism80/fm/core"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/request"
)

type AdminShop struct {
	gs *GameServer
}

func (AdminShop) New(gs *GameServer) *AdminShop {
	return &AdminShop{gs: gs}
}

func (h *AdminShop) Handle(ctx *core.ClientContext, req *request.AdminShop) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	switch req.Action {
	case pconst.AdminShopActionReopen:
		return ch.Dialog().ReopenAdminShop(req.NpcID)
	case pconst.AdminShopActionTrade:
		ch.Dialog().TradeAdminShop(req.GoodsID, req.Count)
	case pconst.AdminShopActionClose:
		ch.Dialog().CloseAdminShop()
	}
	return nil
}
