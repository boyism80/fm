package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type SummonAttack struct {
	gs *GameServer
}

func (SummonAttack) New(gs *GameServer) *SummonAttack {
	return &SummonAttack{
		gs: gs,
	}
}

func (h *SummonAttack) Handle(ctx *core.ClientContext, req *request.SummonAttack) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}

	summon, err := character.Summons().Attack(ctx.ActorContext, req.SummonOID, req.Animation, req.Damages)
	if err != nil {
		return err
	}
	if summon == nil {
		return nil
	}
	summon.CallAttackHook(req.Damages)
	return nil
}
