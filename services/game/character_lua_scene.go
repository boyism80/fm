package game

import (
	"github.com/boyism80/fm/core/luax"
	pconst "github.com/boyism80/fm/protocol/constant"
	lua "github.com/yuin/gopher-lua"
)

var forcedStatNames = map[string]pconst.ForcedStat{
	"str":   pconst.ForcedStatStr,
	"dex":   pconst.ForcedStatDex,
	"int":   pconst.ForcedStatInt,
	"luk":   pconst.ForcedStatLuk,
	"watk":  pconst.ForcedStatWeaponAttack,
	"wdef":  pconst.ForcedStatWeaponDefense,
	"matk":  pconst.ForcedStatMagicAttack,
	"mdef":  pconst.ForcedStatMagicDefense,
	"acc":   pconst.ForcedStatAccuracy,
	"avoid": pconst.ForcedStatAvoidability,
	"speed": pconst.ForcedStatSpeed,
	"jump":  pconst.ForcedStatJump,
}

func luaForcedStats(L *lua.LState, idx int) ForcedStats {
	values := ForcedStats{}
	L.CheckTable(idx).ForEach(func(key, value lua.LValue) {
		stat, known := forcedStatNames[key.String()]
		number, ok := value.(lua.LNumber)
		if !known || !ok || number < 1 || number > 0xFFFF {
			L.ArgError(idx, "force_stats: bad stat "+key.String())
			return
		}
		values[stat] = uint16(number)
	})
	return values
}

func (ch *Character) luaSceneFuncs() map[string]lua.LGFunction {
	return map[string]lua.LGFunction{
		"force_stats": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.stats.Force(luaForcedStats(L, 2))
			return 0
		},
		"release_stats": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.stats.Release()
			return 0
		},
		"lock_screen": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			if L.CheckBool(2) {
				L.Push(lua.LBool(ch.scene.Lock()))
				return 1
			}
			ch.scene.Unlock()
			L.Push(lua.LTrue)
			return 1
		},
		"show_minimap": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.scene.ShowMinimap(L.CheckBool(2))
			return 0
		},
		"show_others": func(L *lua.LState) int {
			ch := luax.Check[Character](L, 1)
			ch.scene.ShowOthers(L.CheckBool(2))
			return 0
		},
	}
}
