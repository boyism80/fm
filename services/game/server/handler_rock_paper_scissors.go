package server

import (
	"github.com/boyism80/fm/core"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/request"
)

type RockPaperScissors struct {
	gs *GameServer
}

func (RockPaperScissors) New(gs *GameServer) *RockPaperScissors {
	return &RockPaperScissors{gs: gs}
}

func (h *RockPaperScissors) Handle(ctx *core.ClientContext, req *request.RockPaperScissors) error {
	ch := h.gs.character(ctx)
	if ch == nil {
		return nil
	}

	game := ch.Dialog().RockPaperScissors()
	if game == nil {
		return nil
	}

	switch req.Action {
	case pconst.RockPaperScissorsActionStart:
		game.Start()
	case pconst.RockPaperScissorsActionChoose:
		game.Choose(req.Hand)
	case pconst.RockPaperScissorsActionTimeOut:
		game.TimeOut()
	case pconst.RockPaperScissorsActionContinue:
		game.Continue()
	case pconst.RockPaperScissorsActionRetry:
		game.Retry()
	case pconst.RockPaperScissorsActionQuit:
		ch.Dialog().CloseRockPaperScissors()
	}
	return nil
}
