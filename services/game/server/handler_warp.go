package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type Warp struct {
	gs *GameServer
}

func (Warp) New(gs *GameServer) *Warp {
	return &Warp{
		gs: gs,
	}
}

func (h *Warp) Handle(ctx *core.ClientContext, req *request.Warp) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}
	if req.FieldKey != character.FieldKey() {
		character.Listener().OnUpdateStats(character, nil, true)
		return nil
	}

	if req.Target == 0xFFFFFFFF {
		return character.EnterPortal(ctx.ActorContext, req.PortalName)
	}

	return character.Revive(ctx.ActorContext, req.Wheel)
}
