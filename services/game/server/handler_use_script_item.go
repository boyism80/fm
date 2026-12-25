package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
)

type UseScriptItem struct {
	gs *GameServer
}

func (UseScriptItem) New(gs *GameServer) *UseScriptItem {
	return &UseScriptItem{gs: gs}
}

func (h *UseScriptItem) Handle(ctx *core.ClientContext, req *request.UseScriptItem) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	// No script of these items is written yet; the client only waits for its lock to open.
	ch.Listener().OnUnlockAction(ch)
	return nil
}
