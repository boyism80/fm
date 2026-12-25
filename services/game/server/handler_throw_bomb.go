package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type ThrowBomb struct {
	gs *GameServer
}

func (ThrowBomb) New(gs *GameServer) *ThrowBomb {
	return &ThrowBomb{gs: gs}
}

func (h *ThrowBomb) Handle(ctx *core.ClientContext, req *request.ThrowBomb) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	ch.ThrowBomb(req.SkillID, req.Position, req.Held)
	return nil
}
