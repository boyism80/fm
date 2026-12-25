package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type GatherInventory struct {
	gs *GameServer
}

func (GatherInventory) New(gs *GameServer) *GatherInventory {
	return &GatherInventory{
		gs: gs,
	}
}

func (h *GatherInventory) Handle(ctx *core.ClientContext, req *request.GatherInventory) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}
	if character.Trading() || character.UsingCashItem() || character.Occupied() {
		character.Listener().OnUpdateStats(character, nil, true)
		return nil
	}

	character.Inventory().Gather(req.InventoryType)
	character.Listener().OnInventoryGathered(character, req.InventoryType)
	character.Listener().OnUpdateStats(character, nil, true)

	return nil
}
