package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type ItemLoot struct {
	gs *GameServer
}

func (ItemLoot) New(gs *GameServer) *ItemLoot {
	return &ItemLoot{
		gs: gs,
	}
}

func (h *ItemLoot) Handle(ctx *core.ClientContext, req *request.ItemLoot) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}
	if req.FieldKey != character.FieldKey() {
		character.Listener().OnUpdateStats(character, nil, true)
		return nil
	}
	if err := character.Loot(req.OID, req.Position); err != nil {
		return err
	}
	character.Listener().OnUpdateStats(character, nil, true)
	return nil
}
