package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type WheelOfDestiny struct {
	gs *GameServer
}

func (WheelOfDestiny) New(gs *GameServer) *WheelOfDestiny {
	return &WheelOfDestiny{gs: gs}
}

func (h *WheelOfDestiny) Handle(ctx *core.ClientContext, req *request.WheelOfDestiny) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	ch.ShowWheel(req.Position)
	return nil
}
