package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/services/game"
)

type UseShopItem struct {
	gs *GameServer
}

func (UseShopItem) New(gs *GameServer) *UseShopItem {
	return &UseShopItem{gs: gs}
}

func (h *UseShopItem) Handle(ctx *core.ClientContext, req *request.UseShopItem) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	ch.UseCashItem(ctx.ActorContext, req.Slot, req.ItemID, game.CashItemInput{})
	return nil
}
