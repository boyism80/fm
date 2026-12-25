package server

import (
	"slices"
	"strconv"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/services/game"
	"github.com/boyism80/fm/types"
)

const questPeriodsPerPacket = 255

func (l *CharacterListenerImpl) OnWeekday(ch *game.Character, weekday time.Weekday) {
	ch.Send(&response.Weekday{Weekday: weekday}, types.SEND_POLICY_ENCRYPT)
}

// The client keeps the periods until it closes, so the ones of another channel are cleared first.
func (l *CharacterListenerImpl) OnQuestPeriods(ch *game.Character) {
	ch.Send(&response.ClearQuestPeriods{}, types.SEND_POLICY_ENCRYPT)
	for periods := range slices.Chunk(l.gs.systems.Get[*game.QuestPeriodSystem]().Periods(), questPeriodsPerPacket) {
		entries := make([]response.QuestPeriod, 0, len(periods))
		for _, period := range periods {
			entries = append(entries, response.QuestPeriod{QuestID: period.QuestID, From: period.From, To: period.To})
		}
		ch.Send(&response.QuestPeriods{Periods: entries}, types.SEND_POLICY_ENCRYPT)
	}
}

func (l *CharacterListenerImpl) OnUserMarked(ch *game.Character, id uint32, name string, at types.Point[int32]) {
	ch.Send(&response.MarkUser{ID: id, Name: name, X: at.X, Y: at.Y}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnUserUnmarked(ch *game.Character, id uint32) {
	ch.Send(&response.UnmarkUser{ID: id}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnPetHPCheck(ch *game.Character, loss uint32) {
	ch.Send(&response.CheckPetHP{Loss: loss}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnEventSound(ch *game.Character, path string) {
	ch.Send(&response.PlayEventSound{Path: path}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnMinigameSound(ch *game.Character, name string) {
	ch.Send(&response.PlayMinigameSound{Name: name}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnAltarTime(ch *game.Character, minutes uint32, summoned bool) {
	ch.Send(&response.ShowAltarTime{Summoned: summoned, Minutes: minutes}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnMesoBagOpened(ch *game.Character, meso uint32) {
	ch.Send(&response.MesoBagOpened{Meso: meso}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnMesoBagFailed(ch *game.Character) {
	ch.Send(&response.MesoBagFailed{}, types.SEND_POLICY_ENCRYPT)
}

func (l *CharacterListenerImpl) OnEquipmentBonusExp(ch *game.Character, parts constant.EquipmentPartsType, step wz.BonusExpStep) {
	if parts > constant.EquipmentPartsCashOffset {
		return
	}
	ch.Send(&response.EquipmentBonusExp{
		Part:    uint32(constant.EquipmentPartsCashOffset - parts),
		Hours:   uint32(step.WornFor / time.Hour),
		Percent: uint32(step.Percent),
	}, types.SEND_POLICY_ENCRYPT)
}

// The client only asks whether the script has a name; the server runs the script of the NPC number.
func (l *CharacterListenerImpl) OnNpcTalkPeriod(ch *game.Character, npcID uint32, from uint32, to uint32) {
	ch.Send(&response.NpcTalkPeriod{
		NpcID:  npcID,
		Script: strconv.FormatUint(uint64(npcID), 10),
		From:   from,
		To:     to,
	}, types.SEND_POLICY_ENCRYPT)
}
