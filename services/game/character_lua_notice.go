package game

import (
	"github.com/boyism80/fm/core/luax"
	"github.com/boyism80/fm/maple/constant"
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/protocol/response"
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
		"show_altar_time": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnAltarTime(ch, uint32(L.CheckInt(2)), L.OptBool(3, false))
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
