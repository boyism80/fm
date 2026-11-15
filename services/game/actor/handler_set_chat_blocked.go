package actor

import (
	"github.com/asynkron/protoactor-go/actor"
	"github.com/boyism80/fm/services/game"
)

type SetChatBlockedUntilHandler struct{}

func (SetChatBlockedUntilHandler) New() *SetChatBlockedUntilHandler {
	return &SetChatBlockedUntilHandler{}
}

func (h *SetChatBlockedUntilHandler) Handle(ctx actor.Context, a *GameLogicActor, msg *game.SetChatBlockedUntil) {
	m := a.GetCharacter(msg.CharacterID)
	if m == nil {
		return
	}
	ch := m.GetPlayer(msg.CharacterID)
	if ch == nil {
		return
	}
	ch.SetChatBlockedUntil(msg.Until)
}
