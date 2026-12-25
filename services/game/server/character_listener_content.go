package server

import (
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/game"
	"github.com/boyism80/fm/types"
)

func (l *CharacterListenerImpl) OnRockPaperScissorsOpened(ch *game.Character, npcID uint32) {
	ch.Send(&response.RockPaperScissors{Mode: pconst.RockPaperScissorsOpen, NpcID: npcID}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnRockPaperScissorsResult(ch *game.Character, hand pconst.RockPaperScissorsHand, wins int8) {
	ch.Send(&response.RockPaperScissors{Mode: pconst.RockPaperScissorsResult, Hand: hand, Wins: wins}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnRockPaperScissorsMode(ch *game.Character, mode pconst.RockPaperScissorsMode) {
	ch.Send(&response.RockPaperScissors{Mode: mode}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnClaimWindow(ch *game.Character, window game.ClaimWindow, opened bool) {
	ch.Send(&response.ClaimHours{Begin: window.Begin, End: window.End}, types.SEND_POLICY_ENCRYPT)
	ch.Send(&response.ClaimAvailable{Available: opened}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnClaimAccepted(ch *game.Character, weekly bool, left uint32) {
	ch.Send(&response.ClaimResult{Result: pconst.ClaimResultAccepted, Weekly: weekly, Left: left}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnClaimRefused(ch *game.Character, result pconst.ClaimResult) {
	ch.Send(&response.ClaimResult{Result: result}, types.SEND_POLICY_ENCRYPT)
}
