package server

import (
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/game"
	"github.com/boyism80/fm/types"
)

func (l *CharacterListenerImpl) OnStatsForced(ch *game.Character, values game.ForcedStats) {
	ch.Send(&response.ForceStats{Values: values}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnStatsReleased(ch *game.Character) {
	ch.Send(&response.ReleaseStats{}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnScreenLocked(ch *game.Character, locked bool) {
	ch.Send(&response.LockScreen{Locked: locked}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnMinimapShown(ch *game.Character, visible bool) {
	ch.Send(&response.ShowMinimap{Visible: visible}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnOthersShown(ch *game.Character, visible bool) {
	ch.Send(&response.HideOthers{Hidden: !visible}, types.SEND_POLICY_ENCRYPT)
}
