package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type HypnotizeDamage struct {
	gs *GameServer
}

func (HypnotizeDamage) New(gs *GameServer) *HypnotizeDamage {
	return &HypnotizeDamage{gs: gs}
}

func (h *HypnotizeDamage) Handle(ctx *core.ClientContext, req *request.HypnotizeDamage) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}
	if req.CharacterID != character.GetID() {
		return nil
	}
	character.HypnotizeDamage(req.SourceOID, req.TargetOID, int8(req.Action), req.Damage, req.Left)
	return nil
}
