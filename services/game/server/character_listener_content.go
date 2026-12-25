package server

import (
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/game"
	"github.com/boyism80/fm/types"
)

func (l *CharacterListenerImpl) OnOpenAdminShop(ch *game.Character, shop *game.AdminShop) {
	open := &response.OpenAdminShop{NpcID: shop.NpcID, AsksWish: shop.AsksWish}
	for i, goods := range shop.Goods {
		open.Goods = append(open.Goods, response.AdminShopGoods{
			ID:     uint32(i + 1),
			ItemID: goods.ItemID,
			Price:  goods.Price,
			Closed: goods.Closed,
			Count:  max(goods.LeftToday(ch), 1),
		})
	}
	ch.Send(open, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnAdminShopResult(ch *game.Character, result pconst.AdminShopResult) {
	ch.Send(&response.AdminShopResult{Result: result}, types.SEND_POLICY_ENCRYPT)
}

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

func (l *CharacterListenerImpl) OnTournamentRound(ch *game.Character, round uint8) {
	ch.Send(&response.TournamentRound{Reached: true, Round: round}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnTournamentWalkover(ch *game.Character, round uint8) {
	ch.Send(&response.TournamentWalkover{Round: round}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnTournamentRefused(ch *game.Character, refusal pconst.TournamentRefusal) {
	ch.Send(&response.TournamentRound{Refusal: refusal}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnTournamentPrizeSaved(ch *game.Character, saved bool) {
	ch.Send(&response.TournamentPrize{Saved: saved}, types.SEND_POLICY_ENCRYPT)
}
