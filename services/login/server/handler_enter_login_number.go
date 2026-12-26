package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

type EnterLoginNumber struct {
	ls *LoginServer
}

func (EnterLoginNumber) New(ls *LoginServer) *EnterLoginNumber {
	return &EnterLoginNumber{ls: ls}
}

// No number is issued to anyone, so every answer is wrong.
func (h *EnterLoginNumber) Handle(ctx *core.ClientContext, _ *request.EnterLoginNumber) error {
	return ctx.Client.Send(&response.LoginFailed{Reason: response.LoginFailedReasonWrongNumber}, types.SEND_POLICY_ENCRYPT)
}
