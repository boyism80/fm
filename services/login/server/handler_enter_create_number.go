package server

import (
	"github.com/boyism80/fm/core"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

type EnterCreateNumber struct {
	ls *LoginServer
}

func (EnterCreateNumber) New(ls *LoginServer) *EnterCreateNumber {
	return &EnterCreateNumber{ls: ls}
}

// The client asks for a part of the resident number. The server has none to compare with and must not keep it.
func (h *EnterCreateNumber) Handle(ctx *core.ClientContext, _ *request.EnterCreateNumber) error {
	return ctx.Client.Send(&response.CreateNumberResult{Result: response.CreateNumberResultWrong}, types.SEND_POLICY_ENCRYPT)
}
