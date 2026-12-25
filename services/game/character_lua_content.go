package game

import (
	"github.com/boyism80/fm/core/luax"
	pconst "github.com/boyism80/fm/protocol/constant"
	lua "github.com/yuin/gopher-lua"
)

func luaAdminShopGoods(L *lua.LState, idx int) []AdminShopGoods {
	var goods []AdminShopGoods
	L.CheckTable(idx).ForEach(func(_, entry lua.LValue) {
		row, ok := entry.(*lua.LTable)
		if !ok {
			return
		}
		goods = append(goods, AdminShopGoods{
			ItemID: uint32(lua.LVAsNumber(row.RawGetString("item"))),
			Price:  int32(lua.LVAsNumber(row.RawGetString("price"))),
			Closed: lua.LVAsBool(row.RawGetString("closed")),
			Daily:  uint16(max(lua.LVAsNumber(row.RawGetString("count")), 1)),
		})
	})
	return goods
}

func luaRockPaperScissorsTerms(L *lua.LState) RockPaperScissorsTerms {
	var terms RockPaperScissorsTerms
	if ud, ok := L.Get(2).(*lua.LUserData); ok {
		terms.Host, _ = ud.Value.(*Npc)
	}
	if L.GetTop() < 3 {
		return terms
	}
	tbl := L.CheckTable(3)
	terms.Fee = int32(lua.LVAsNumber(tbl.RawGetString("fee")))
	certificates, ok := tbl.RawGetString("certificates").(*lua.LTable)
	if !ok {
		return terms
	}
	for i := 1; i <= certificates.Len(); i++ {
		terms.Certificates = append(terms.Certificates, uint32(lua.LVAsNumber(certificates.RawGetInt(i))))
	}
	return terms
}

func (ch *Character) luaContentFuncs() map[string]lua.LGFunction {
	return map[string]lua.LGFunction{
		"open_rock_paper_scissors": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			npcID, ok := LuaCheckNpcID(L, 2)
			if !ok {
				return 0
			}
			L.Push(lua.LBool(ch.dialog.OpenRockPaperScissors(L, npcID, luaRockPaperScissorsTerms(L)) == nil))
			return 1
		},
		"refuse_rock_paper_scissors": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			reason := L.CheckString(2)
			if reason != "meso" && reason != "slot" {
				L.ArgError(2, "refuse_rock_paper_scissors: meso or slot expected")
				return 0
			}
			game := ch.dialog.RockPaperScissors()
			if game != nil {
				game.Refuse(reason == "meso")
			}
			L.Push(lua.LBool(game != nil))
			return 1
		},
		"open_admin_shop": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			npcID, ok := LuaCheckNpcID(L, 2)
			if !ok {
				return 0
			}
			shop := &AdminShop{NpcID: npcID, Goods: luaAdminShopGoods(L, 3), AsksWish: L.OptBool(4, false)}
			if ud, ok := L.Get(2).(*lua.LUserData); ok {
				shop.Host, _ = ud.Value.(*Npc)
			}
			if L.GetTop() >= 5 {
				answer := pconst.AdminShopResult(L.CheckInt(5))
				shop.Answer = &answer
			}
			L.Push(lua.LBool(ch.dialog.OpenAdminShop(L, shop) == nil))
			return 1
		},
		"claim_accepted": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnClaimAccepted(ch, L.CheckBool(2), uint32(L.CheckInt(3)))
			return 0
		},
		"claim_refused": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnClaimRefused(ch, pconst.ClaimResult(L.CheckInt(2)))
			return 0
		},
		"can_seat": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			L.Push(lua.LBool(ch.CanSeat()))
			return 1
		},
		"tournament_round": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnTournamentRound(ch, uint8(L.CheckInt(2)))
			return 0
		},
		"tournament_walkover": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			round := L.CheckInt(2)
			switch round {
			case 2, 4, 8, 16:
				ch.listener.OnTournamentWalkover(ch, uint8(round))
			default:
				L.ArgError(2, "tournament_walkover: 2, 4, 8 or 16 expected")
			}
			return 0
		},
		"tournament_refused": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			refusal := pconst.TournamentRefusalLackOfPlayers
			if L.CheckString(2) == "prize" {
				refusal = pconst.TournamentRefusalNoPrize
			}
			ch.listener.OnTournamentRefused(ch, refusal)
			return 0
		},
		"tournament_prize_saved": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.listener.OnTournamentPrizeSaved(ch, L.CheckBool(2))
			return 0
		},
	}
}
