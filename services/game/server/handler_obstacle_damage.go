package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type ObstacleDamage struct {
	gs *GameServer
}

func (ObstacleDamage) New(gs *GameServer) *ObstacleDamage {
	return &ObstacleDamage{gs: gs}
}

func (h *ObstacleDamage) Handle(ctx *core.ClientContext, req *request.ObstacleDamage) error {
	character := h.gs.character(ctx)
	if character == nil {
		return nil
	}
	mapInstance := character.GetMap()
	if mapInstance == nil {
		return nil
	}
	mob := mapInstance.GetMob(req.MobOID)
	if mob == nil {
		return nil
	}
	mob.HitByObstacle(character, req.Damage)
	return nil
}
