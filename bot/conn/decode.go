package conn

import (
	"encoding/binary"
	"fmt"

	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/stream"
)

type packet interface {
	Opcode() uint16
	Deserialize(reader *stream.StreamReader)
}

type decoder struct {
	new  func() packet
	peek func(body []byte) bool
}

func newDecoder[T any, P interface {
	*T
	packet
}](peek func(body []byte) bool) decoder {
	return decoder{new: func() packet { return P(new(T)) }, peek: peek}
}

var decoders = func() []decoder {
	dialog := func(types ...constant.DialogType) func([]byte) bool {
		return func(body []byte) bool {
			if len(body) < 6 {
				return false
			}
			for _, t := range types {
				if constant.DialogType(body[5]) == t {
					return true
				}
			}
			return false
		}
	}
	party := func(sub pconst.PartySubOpcode) func([]byte) bool {
		return func(body []byte) bool {
			return len(body) > 0 && pconst.PartySubOpcode(body[0]) == sub
		}
	}
	duey := func(result pconst.DueyResult) func([]byte) bool {
		return func(body []byte) bool {
			return len(body) > 0 && pconst.DueyResult(body[0]) == result
		}
	}
	sub := func(code uint8) func([]byte) bool {
		return func(body []byte) bool {
			return len(body) > 0 && body[0] == code
		}
	}
	personalShopItems := func(body []byte) (ok bool) {
		if len(body) == 0 || pconst.MiniRoomResult(body[0]) != pconst.MiniRoomResultItems {
			return false
		}
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		reader := stream.NewStreamReader(&body, stream.LittleEndian)
		(&response.PersonalShopItems{}).Deserialize(reader)
		return reader.Remaining() == 0
	}
	partyUpdate := func(match func(body []byte) bool) func([]byte) bool {
		return func(body []byte) bool {
			return len(body) >= 11 && pconst.PartySubOpcode(body[0]) == pconst.PartyS2CPartyUpdate && match(body)
		}
	}
	// A self buff packet starts with the buff masks; every bit set in them is a buff flag the bot knows. A ride lays
	// out its stats apart from a buff (UpdateSelfRidding), so riding says whether the ride's bit is to be set or not;
	// a cancel takes either.
	selfBuffs := func(riding bool) func([]byte) bool {
		return func(body []byte) bool {
			if len(body) < constant.MaxBuffFlag*4 {
				return false
			}
			known := make(map[constant.BuffFlag]bool)
			for _, flag := range constant.AllBuffFlags() {
				known[flag] = true
			}
			found, ride := false, false
			for i := 0; i < constant.MaxBuffFlag; i++ {
				mask := binary.LittleEndian.Uint32(body[i*4:])
				for bit := uint32(1); bit != 0; bit <<= 1 {
					if mask&bit == 0 {
						continue
					}
					flag := constant.BuffFlag{Mask: bit, Position: i + 1}
					if !known[flag] {
						return false
					}
					found = true
					ride = ride || flag == constant.BuffFlagMonsterRiding
				}
			}
			return found && ride == riding
		}
	}
	knownBuffs := selfBuffs(false)

	return []decoder{
		newDecoder[response.Authenticate](func(body []byte) bool { return len(body) > 0 && body[0] == 0 }),
		newDecoder[response.LoginFailed](func(body []byte) bool { return len(body) > 0 }),
		newDecoder[response.EndOfServerList](func(body []byte) bool { return len(body) > 0 && body[0] == 0xFF }),
		newDecoder[response.ServerList](nil),
		newDecoder[response.CharacterList](nil),
		newDecoder[response.Transfer](nil),
		newDecoder[response.CheckName](nil),
		newDecoder[response.CreateCharacter](nil),
		newDecoder[response.DeleteCharacter](nil),
		newDecoder[response.Ping](nil),
		newDecoder[response.Warp](func(body []byte) bool { return len(body) > 5 && body[5] == 0 }),
		newDecoder[response.FieldRelocate](nil),
		newDecoder[response.ShipState](nil),
		newDecoder[response.LieDetectorQuestion](func(body []byte) bool {
			return len(body) > 0 && pconst.LieDetectorResult(body[0]) == pconst.LieDetectorResultQuestion
		}),
		newDecoder[response.LieDetectorStarted](func(body []byte) bool {
			return len(body) > 0 && pconst.LieDetectorResult(body[0]) == pconst.LieDetectorResultStarted
		}),
		newDecoder[response.LieDetectorResult](nil),
		newDecoder[response.Login](nil),
		newDecoder[response.KeyMap](nil),
		newDecoder[response.Megaphone](func(body []byte) bool {
			return len(body) > 0 && (body[0] == uint8(constant.MsgItemMegaphone) || body[0] == uint8(constant.MsgThreeMegaphoneLines))
		}),
		newDecoder[response.Notice](nil),
		newDecoder[response.SpawnNpc](nil),
		newDecoder[response.RemoveNpc](nil),
		newDecoder[response.PlayerNpc](nil),
		newDecoder[response.DialogYesNo](dialog(constant.DialogTypeYesNo)),
		newDecoder[response.DialogInput](dialog(constant.DialogTypeInput)),
		newDecoder[response.DialogNumber](dialog(constant.DialogTypeNumber)),
		newDecoder[response.DialogList](dialog(constant.DialogTypeList)),
		newDecoder[response.DialogStyle](dialog(constant.DialogTypeStyle)),
		newDecoder[response.DialogAccept](dialog(constant.DialogTypeAccept, constant.DialogTypeAcceptEscape)),
		newDecoder[response.Dialog](func(body []byte) bool { return len(body) >= 6 }),
		newDecoder[response.UpdateStats](nil),
		newDecoder[response.DamageCharacter](nil),
		newDecoder[response.UpdateSelfBuff](knownBuffs),
		newDecoder[response.UpdateSelfRidding](selfBuffs(true)),
		newDecoder[response.CancelSelfBuff](func(body []byte) bool { return knownBuffs(body) || selfBuffs(true)(body) }),
		newDecoder[response.UpdateBuff](func(body []byte) bool {
			flag := constant.BuffFlagWkCharge
			at := 4 + 4*int(flag.Position-1)
			return len(body) >= 4+4*constant.MaxBuffFlag+4 && binary.LittleEndian.Uint32(body[at:])&uint32(flag.Mask) != 0
		}),
		newDecoder[response.GiveDebuff](func(body []byte) bool {
			if len(body) < 4+constant.MaxBuffFlag*4 {
				return false
			}
			for i := 0; i < constant.MaxBuffFlag; i++ {
				v := binary.LittleEndian.Uint32(body[4+i*4:])
				if v == 0 {
					continue
				}
				for _, flag := range constant.AllDebuffFlags() {
					if flag.Position == i+1 && flag.Mask == v {
						return true
					}
				}
				return false
			}
			return false
		}),
		newDecoder[response.OpenNpcShop](nil),
		newDecoder[response.ConfirmShopTransaction](nil),
		newDecoder[response.StorageError](func(body []byte) bool { return len(body) == 1 }),
		newDecoder[response.Storage](nil),
		newDecoder[response.DueyOpen](duey(pconst.DueyResultOpen)),
		newDecoder[response.DueyRemoved](duey(pconst.DueyResultRemoved)),
		newDecoder[response.DueyArrival](duey(pconst.DueyResultArrival)),
		newDecoder[response.DueyArrivals](duey(pconst.DueyResultArrivals)),
		newDecoder[response.Duey](nil),
		newDecoder[response.EntrustedShopCheckResult](nil),
		newDecoder[response.SpawnEntrustedShop](nil),
		newDecoder[response.DestroyEntrustedShop](nil),
		newDecoder[response.UpdateEntrustedShop](nil),
		newDecoder[response.MiniRoomEnterFailed](func(body []byte) bool {
			return len(body) > 1 && pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultEnter && body[1] == 0
		}),
		newDecoder[response.PersonalShopEnter](func(body []byte) bool {
			return len(body) > 1 && pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultEnter && body[1] == pconst.MiniRoomTypePersonalShop
		}),
		newDecoder[response.TradeEnter](func(body []byte) bool {
			return len(body) > 1 && pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultEnter && body[1] == pconst.MiniRoomTypeTrade
		}),
		newDecoder[response.MiniGameEnter](func(body []byte) bool {
			return len(body) > 1 && pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultEnter &&
				(body[1] == pconst.MiniRoomTypeOmok || body[1] == pconst.MiniRoomTypeMatchCard)
		}),
		newDecoder[response.MiniRoomEnter](sub(uint8(pconst.MiniRoomResultEnter))),
		newDecoder[response.MiniGameReady](func(body []byte) bool {
			return len(body) > 0 && (pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultReady || pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultUnready)
		}),
		newDecoder[response.MiniGameExitAfter](func(body []byte) bool {
			return len(body) > 0 && (pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultExitAfterGame || pconst.MiniRoomResult(body[0]) == pconst.MiniRoomResultCancelExit)
		}),
		newDecoder[response.MiniGameStart](sub(uint8(pconst.MiniRoomResultStart))),
		newDecoder[response.MiniGameOver](sub(uint8(pconst.MiniRoomResultGameOver))),
		newDecoder[response.MiniGameSkip](sub(uint8(pconst.MiniRoomResultSkip))),
		newDecoder[response.MiniGameMoveOmok](sub(uint8(pconst.MiniRoomResultMoveOmok))),
		newDecoder[response.MiniGameSelectCard](sub(uint8(pconst.MiniRoomResultSelectCard))),
		newDecoder[response.MiniGameRequestTie](sub(uint8(pconst.MiniRoomResultRequestTie))),
		newDecoder[response.MiniGameDenyTie](sub(uint8(pconst.MiniRoomResultDenyTie))),
		newDecoder[response.TradeInvite](sub(uint8(pconst.MiniRoomResultInvite))),
		newDecoder[response.TradeInviteResult](sub(uint8(pconst.MiniRoomResultInviteResult))),
		newDecoder[response.TradeItem](sub(uint8(pconst.MiniRoomResultTradeItem))),
		newDecoder[response.TradeMeso](sub(uint8(pconst.MiniRoomResultTradeMeso))),
		newDecoder[response.TradeConfirm](sub(uint8(pconst.MiniRoomResultTradeConfirm))),
		newDecoder[response.MiniRoomVisited](sub(uint8(pconst.MiniRoomResultVisitor))),
		newDecoder[response.MiniRoomChat](sub(uint8(pconst.MiniRoomResultChat))),
		newDecoder[response.MiniRoomLeave](sub(uint8(pconst.MiniRoomResultLeave))),
		newDecoder[response.MiniRoomBuyFailed](sub(uint8(pconst.MiniRoomResultBuy))),
		newDecoder[response.PersonalShopItems](personalShopItems),
		newDecoder[response.MiniRoomItems](sub(uint8(pconst.MiniRoomResultItems))),
		newDecoder[response.MiniRoomSold](sub(uint8(pconst.MiniRoomResultSold))),
		newDecoder[response.MiniRoomItemRemoved](sub(uint8(pconst.MiniRoomResultRemoved))),
		newDecoder[response.MiniRoomArranged](sub(uint8(pconst.MiniRoomResultArranged))),
		newDecoder[response.MiniRoomClosed](sub(uint8(pconst.MiniRoomResultClosed))),
		newDecoder[response.MiniRoomMesoWithdrawn](sub(uint8(pconst.MiniRoomResultMesoWithdrawn))),
		newDecoder[response.StoreBankOpen](sub(uint8(pconst.StoreBankResultOpen))),
		newDecoder[response.StoreBankFee](sub(uint8(pconst.StoreBankResultFee))),
		newDecoder[response.StoreBankLocation](sub(uint8(pconst.StoreBankResultLocation))),
		newDecoder[response.StoreBankResult](nil),
		newDecoder[response.UserMiniRoomBalloon](nil),
		newDecoder[response.ShopScannerResult](sub(uint8(pconst.ShopScannerResultSearch))),
		newDecoder[response.ShopScannerPopular](sub(uint8(pconst.ShopScannerResultPopular))),
		newDecoder[response.InventoryOperation](nil),
		newDecoder[response.UpdateQuest](func(body []byte) bool { return len(body) > 0 && body[0] == 1 }),
		newDecoder[response.UpdateQuestPlayTime](func(body []byte) bool {
			return len(body) >= 9 && body[0] == response.QuestWireRecordExSubOpcode && string(body[5:9]) == "PTR="
		}),
		newDecoder[response.UpdateQuestRecordEx](func(body []byte) bool {
			return len(body) > 0 && body[0] == response.QuestWireRecordExSubOpcode
		}),
		newDecoder[response.ShowQuestCompletion](nil),
		newDecoder[response.GuildInvite](func(body []byte) bool {
			return len(body) > 0 && pconst.GuildSubOpcode(body[0]) == pconst.GuildS2CInvite
		}),
		newDecoder[response.GuildCapacityChange](sub(uint8(pconst.GuildS2CCapacityChange))),
		newDecoder[response.GuildUpdateGP](sub(uint8(pconst.GuildS2CUpdateGP))),
		newDecoder[response.GuildMemberLevelClassUpdate](sub(uint8(pconst.GuildS2CMemberLevelClassUpdate))),
		newDecoder[response.GuildMessage](nil),
		newDecoder[response.LoadGuildName](nil),
		newDecoder[response.AllianceCreate](sub(uint8(pconst.AllianceS2CCreate))),
		newDecoder[response.AllianceUpdateInfo](sub(uint8(pconst.AllianceS2CUpdateInfo))),
		newDecoder[response.AllianceDisband](sub(uint8(pconst.AllianceS2CDisband))),
		newDecoder[response.SwitchChannel](nil),
		newDecoder[response.ServerBlocked](nil),
		newDecoder[response.PartyCreated](party(pconst.PartyS2CPartyCreated)),
		newDecoder[response.PartyInvite](party(pconst.PartyS2CInvite)),
		newDecoder[response.PartyUpdateJoin](party(pconst.PartyS2CPartyJoin)),
		newDecoder[response.PartyUpdateLeaderChange](party(pconst.PartyS2CLeaderChange)),
		newDecoder[response.PartyUpdateDisband](partyUpdate(func(body []byte) bool { return body[9] == 0 })),
		newDecoder[response.PartyUpdateExpel](partyUpdate(func(body []byte) bool { return body[10] == 1 })),
		newDecoder[response.PartyUpdateLeave](partyUpdate(func([]byte) bool { return true })),
		newDecoder[response.PartyStatusMessage](func(body []byte) bool {
			if len(body) == 0 {
				return false
			}
			switch pconst.PartySubOpcode(body[0]) {
			case pconst.PartyS2CPartyUpdate, pconst.PartyS2CSilentUpdate, pconst.PartyS2CPartyPortal:
				return false
			}
			return true
		}),
		newDecoder[response.BuddyAddRequest](sub(uint8(pconst.BuddyS2CAddRequest))),
		newDecoder[response.BuddyCapacityUpdate](sub(uint8(pconst.BuddyS2CCapacityUpdate))),
		newDecoder[response.BuddyChannelUpdate](sub(uint8(pconst.BuddyS2CChannelUpdate))),
		newDecoder[response.BuddyListUpdate](func(body []byte) bool {
			if len(body) == 0 {
				return false
			}
			switch pconst.BuddyListSyncAction(body[0]) {
			case pconst.BuddyListSyncLogin, pconst.BuddyListSyncUpdate, pconst.BuddyListSyncDelete:
				return true
			}
			return false
		}),
		newDecoder[response.SpawnSummon](nil),
		newDecoder[response.RemoveSummon](nil),
		newDecoder[response.SummonAttack](nil),
		newDecoder[response.SpawnMob](nil),
		newDecoder[response.DieMob](nil),
		newDecoder[response.MoveMob](nil),
		newDecoder[response.DamageMob](nil),
		newDecoder[response.Move](nil),
		newDecoder[response.LeavePlayer](nil),
		newDecoder[response.ApplyMobBuff](nil),
		newDecoder[response.SpawnMist](nil),
		newDecoder[response.CancelMobBuff](nil),
		newDecoder[response.ShowMobHp](nil),
		newDecoder[response.SessionValue](nil),
		newDecoder[response.SpawnMeso](func(body []byte) bool { return len(body) >= 6 && body[5] == 1 }),
		newDecoder[response.SpawnItem](func(body []byte) bool { return len(body) >= 6 }),
		newDecoder[response.RemoveItem](nil),
		newDecoder[response.ShowBossHp](func(body []byte) bool {
			return len(body) > 0 && response.EnvironmentChangeMode(body[0]) == response.EnvironmentChangeModeBossHP
		}),
		newDecoder[response.Tremble](func(body []byte) bool {
			return len(body) > 0 && response.EnvironmentChangeMode(body[0]) == response.EnvironmentChangeModeTremble
		}),
		newDecoder[response.EnvironmentChange](func(body []byte) bool { return len(body) > 0 }),
		newDecoder[response.OXQuiz](nil),
		newDecoder[response.CoconutHit](nil),
		newDecoder[response.CoconutScore](nil),
		newDecoder[response.FieldCostume](nil),
		newDecoder[response.ShowNpcEffect](nil),
		newDecoder[response.SnowballState](nil),
		newDecoder[response.SnowballHit](nil),
		newDecoder[response.SnowballMessage](nil),
		newDecoder[response.SnowballKnockback](nil),
		newDecoder[response.IncubatorResult](nil),
		newDecoder[response.HealerMove](nil),
		newDecoder[response.ObjectState](nil),
		newDecoder[response.StopControlMob](sub(0)),
		newDecoder[response.StartControlMob](func(body []byte) bool { return len(body) > 0 && body[0] != 0 }),
		newDecoder[response.EventInstructions](nil),
		newDecoder[response.SpawnReactor](nil),
		newDecoder[response.TriggerReactor](nil),
		newDecoder[response.DestroyReactor](nil),
		newDecoder[response.CarnivalStart](nil),
		newDecoder[response.CarnivalObtainedCP](nil),
		newDecoder[response.CarnivalPartyCP](nil),
		newDecoder[response.CarnivalSummon](nil),
		newDecoder[response.CarnivalSummonFailed](nil),
		newDecoder[response.InventoryGathered](nil),
		newDecoder[response.InventorySorted](nil),
		newDecoder[response.CarnivalDied](nil),
		newDecoder[response.SpawnPet](nil),
		newDecoder[response.PetCommand](nil),
		newDecoder[response.PetExceptions](nil),
		newDecoder[response.PetNameChanged](nil),
		newDecoder[response.PetSkillChanged](nil),
		newDecoder[response.ShowScrollEffect](nil),
		newDecoder[response.UseSkillBook](nil),
		newDecoder[response.ShowSelfRewardItemAnimation](func(body []byte) bool {
			return len(body) >= 5 && body[0] == 0x0E && binary.LittleEndian.Uint32(body[1:5]) != 0
		}),
		newDecoder[response.ShowSelfItemMakerEffect](sub(0x10)),
		newDecoder[response.ShowItemMakerEffect](func(body []byte) bool { return len(body) > 4 && body[4] == 0x10 }),
		newDecoder[response.ShowWheelOfDestiny](nil),
		newDecoder[response.ShowThrownBomb](nil),
		newDecoder[response.ShowCatch](nil),
		newDecoder[response.CatchFailed](nil),
		newDecoder[response.UpdateMount](nil),
		newDecoder[response.UpdateSkills](nil),
		newDecoder[response.UpdateRidding](func(body []byte) bool {
			flag := constant.BuffFlagMonsterRiding
			at := 4 + 4*int(flag.Position-1)
			return len(body) >= 4+4*constant.MaxBuffFlag+2+8 && binary.LittleEndian.Uint32(body[at:])&uint32(flag.Mask) != 0
		}),
		newDecoder[response.SkillCooldown](nil),
		newDecoder[response.SpawnDoor](nil),
		newDecoder[response.GainExp](func(body []byte) bool { return len(body) > 0 && body[0] == 3 }),
		newDecoder[response.SetCashShop](nil),
		newDecoder[response.CashShopBalance](nil),
		newDecoder[response.CashShopResult](nil),
		newDecoder[response.EngageRequest](nil),
		newDecoder[response.EngageResult](nil),
		newDecoder[response.SpouseMap](nil),
		newDecoder[response.WeddingGift](nil),
		newDecoder[response.Weather](nil),
		newDecoder[response.CashSong](nil),
		newDecoder[response.YellowChat](nil),
		newDecoder[response.WeddingCouple](nil),
		newDecoder[response.WeddingEffect](nil),
		newDecoder[response.CharacterProfile](nil),
		newDecoder[response.UpdateCharacterLook](nil),
		newDecoder[response.MonsterBookSetCard](nil),
		newDecoder[response.MonsterBookSetCover](nil),
		newDecoder[response.TeleportStoneResult](nil),
		newDecoder[response.ShowSelfSkillEffect](func(body []byte) bool {
			return len(body) > 0 && pconst.SkillEffectType(body[0]) == pconst.SkillEffectTypeNineSpirit
		}),
		newDecoder[response.ShowSelfEffect](nil),
		newDecoder[response.ShowSkillEffect](func(body []byte) bool {
			return len(body) > 4 && (pconst.SkillEffectType(body[4]) == pconst.SkillEffectTypeCast || pconst.SkillEffectType(body[4]) == pconst.SkillEffectTypeAffected)
		}),
		newDecoder[response.ShowEffect](nil),
		newDecoder[response.Whisper](nil),
		newDecoder[response.Messenger](nil),
		newDecoder[response.Notes](nil),
		newDecoder[response.Population](nil),
		newDecoder[response.FamilyResult](nil),
		newDecoder[response.FamilyInvite](nil),
		newDecoder[response.FamilyInviteResult](nil),
		newDecoder[response.FamilyJoined](nil),
		newDecoder[response.FamilyInfo](nil),
		newDecoder[response.FamilyChart](nil),
		newDecoder[response.FamilySummon](nil),
		newDecoder[response.SecondPasswordResult](nil),
		newDecoder[response.FaceExpression](nil),
		newDecoder[response.ItemEffect](nil),
		newDecoder[response.Chalkboard](nil),
		newDecoder[response.SpawnMessageBox](nil),
		newDecoder[response.RemoveMessageBox](nil),
		newDecoder[response.MessageBoxFailed](nil),
		newDecoder[response.ChargeSkillEffect](nil),
		newDecoder[response.CancelChargeSkillEffect](nil),
		newDecoder[response.Attack](nil),
		newDecoder[response.EnergyAttack](nil),
		newDecoder[response.RangedAttack](nil),
		newDecoder[response.MagicAttack](nil),
		newDecoder[response.ControlMoveMob](nil),
		newDecoder[response.InventorySlotLimit](nil),
		newDecoder[response.SkillMacro](nil),
	}
}()

var decodersByOpcode = func() map[uint16][]decoder {
	m := make(map[uint16][]decoder)
	for _, d := range decoders {
		op := d.new().Opcode()
		m[op] = append(m[op], d)
	}
	return m
}()

var Responses = func() []any {
	out := make([]any, 0, len(decoders))
	for _, d := range decoders {
		out = append(out, d.new())
	}
	return out
}()

func Decode(opcode uint16, body []byte) (any, error) {
	for _, d := range decodersByOpcode[opcode] {
		if d.peek != nil && !d.peek(body) {
			continue
		}
		pkt := d.new()
		pkt.Deserialize(stream.NewStreamReader(&body, stream.LittleEndian))
		return pkt, nil
	}
	return nil, fmt.Errorf("opcode %d is not decoded", opcode)
}
