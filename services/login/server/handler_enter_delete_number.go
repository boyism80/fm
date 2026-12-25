package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

type EnterDeleteNumber struct {
	ls *LoginServer
}

func (EnterDeleteNumber) New(ls *LoginServer) *EnterDeleteNumber {
	return &EnterDeleteNumber{ls: ls}
}

// No number is issued to anyone, so every answer is wrong.
func (h *EnterDeleteNumber) Handle(ctx *core.ClientContext, _ *request.EnterDeleteNumber) error {
	return ctx.Client.Send(&response.SecondPasswordWrong{}, types.SEND_POLICY_ENCRYPT)
}
