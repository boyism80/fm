package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/services/game"
)

type Claim struct {
	gs *GameServer
}

func (Claim) New(gs *GameServer) *Claim {
	return &Claim{gs: gs}
}

func (h *Claim) Handle(ctx *core.ClientContext, req *request.Claim) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	claim := game.Claim{Target: req.Target, Kind: req.Kind, Description: req.Text}
	if req.AboutChat {
		claim.ChatLog = &req.ChatLog
	}
	h.gs.systems.Get[*game.ClaimSystem]().File(ctx.ActorContext, ch, claim)
	return nil
}
