package server

import (
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/game"
	"github.com/boyism80/fm/types"
)

const questPeriodsPerPacket = 255

func (l *CharacterListenerImpl) OnAltarTime(ch *game.Character, minutes uint32, summoned bool) {
	ch.Send(&response.ShowAltarTime{Summoned: summoned, Minutes: minutes}, types.SEND_POLICY_ENCRYPT)
}
