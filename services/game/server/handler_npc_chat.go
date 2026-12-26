package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/services/game"
)

type NpcChat struct {
	gs *GameServer
}

func (NpcChat) New(gs *GameServer) *NpcChat {
	return &NpcChat{gs: gs}
}

func (h *NpcChat) Handle(ctx *core.ClientContext, req *request.NpcChat) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}
	mapInstance := character.GetMap()
	if mapInstance == nil {
		return nil
	}
	npc, ok := mapInstance.GetNpcs()[req.OID].(*game.Npc)
	if !ok || npc.Hidden() {
		return nil
	}
	npc.Hear(character, req.Action)
	return nil
}
