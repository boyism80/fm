package game

import (
	"time"

	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
	lua "github.com/yuin/gopher-lua"
)

func (ch *Character) luaNoticeFuncs() map[string]lua.LGFunction {
	return map[string]lua.LGFunction{
		"portal_closed": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnFieldTransferRefused(ch, pconst.FieldTransferPortalClosed)
			return 0
		},
		"transfer_unavailable": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnFieldTransferRefused(ch, pconst.FieldTransferUnavailable)
			return 0
		},
		"channel_transfer_refused": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnChannelTransferRefused(ch)
			return 0
		},
		"shop_link_result": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnShopLinkResult(ch, pconst.ShopLinkResult(L.CheckInt(2)))
			return 0
		},
		"pet_food_refused": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnPetFoodRefused(ch)
			return 0
		},
		"item_maker_result": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnItemMakerResult(ch, &response.ItemMakerResult{
				Result: pconst.ItemMakerResult(L.CheckInt(2)),
				Type:   pconst.ItemMakerTypeMake,
				Item: response.ItemMakerItem{
					ItemID: uint32(L.OptInt(3, 0)),
					Count:  uint32(L.OptInt(4, 1)),
				},
			})
			return 0
		},
		"show_weekday": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			weekday := L.CheckInt(2)
			if weekday < 0 || weekday > 6 {
				L.ArgError(2, "show_weekday: 0 (Sunday) to 6 (Saturday) expected")
				return 0
			}
			ch.listener.OnWeekday(ch, time.Weekday(weekday))
			return 0
		},
		"mark_user": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			at := types.Point[int32]{X: int32(L.CheckInt(4)), Y: int32(L.CheckInt(5))}
			ch.listener.OnUserMarked(ch, uint32(L.CheckInt(2)), L.CheckString(3), at)
			return 0
		},
		"unmark_user": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnUserUnmarked(ch, uint32(L.CheckInt(2)))
			return 0
		},
		"check_pet_hp": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnPetHPCheck(ch, uint32(L.OptInt(2, 0)))
			return 0
		},
		"play_event_sound": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnEventSound(ch, L.CheckString(2))
			return 0
		},
		"play_minigame_sound": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnMinigameSound(ch, L.CheckString(2))
			return 0
		},
		"show_altar_time": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnAltarTime(ch, uint32(L.CheckInt(2)), L.OptBool(3, false))
			return 0
		},
		"meso_bag_opened": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnMesoBagOpened(ch, uint32(L.CheckInt(2)))
			return 0
		},
		"meso_bag_failed": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnMesoBagFailed(ch)
			return 0
		},
		"equipment_bonus_exp": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnEquipmentBonusExp(ch, constant.EquipmentPartsType(L.CheckInt(2)), wz.BonusExpStep{
				WornFor: time.Duration(L.CheckInt(3)) * time.Hour,
				Percent: L.CheckInt(4),
			})
			return 0
		},
		"npc_talk_period": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			npcID, ok := LuaCheckNpcID(L, 2)
			if !ok {
				return 0
			}
			ch.listener.OnNpcTalkPeriod(ch, npcID, uint32(L.CheckInt(3)), uint32(L.CheckInt(4)))
			return 0
		},
		"family_member_online": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnFamilyMemberOnline(ch, L.CheckString(2), L.CheckBool(3))
			return 0
		},
		"family_reputation": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnFamilyReputation(ch, L.CheckString(2), int32(L.CheckInt(3)))
			return 0
		},
		"carnival_died": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnCarnivalDied(ch, constant.CarnivalTeam(L.CheckInt(2)), L.CheckString(3), uint8(L.CheckInt(4)))
			return 0
		},
		"carnival_member_left": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnCarnivalMemberLeft(ch, constant.CarnivalTeam(L.CheckInt(2)), L.CheckString(3))
			return 0
		},
		"carnival_result": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnCarnivalResult(ch, pconst.CarnivalGameResult(L.CheckInt(2)))
			return 0
		},
	}
}
