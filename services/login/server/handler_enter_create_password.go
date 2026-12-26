package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

type EnterCreatePassword struct {
	ls *LoginServer
}

func (EnterCreatePassword) New(ls *LoginServer) *EnterCreatePassword {
	return &EnterCreatePassword{ls: ls}
}

// The check only shows its screen, so every answer is wrong.
func (h *EnterCreatePassword) Handle(ctx *core.ClientContext, _ *request.EnterCreatePassword) error {
	return ctx.Client.Send(&response.CreatePasswordResult{Result: response.CreatePasswordResultWrong}, types.SEND_POLICY_ENCRYPT)
}
