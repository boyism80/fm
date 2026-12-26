package game

import (
	"fmt"
	"time"

	"github.com/boyism80/fm/core/luax"
	lua "github.com/yuin/gopher-lua"
)

func (n *Npc) LuaTypeName() string {
	return "LuaNpc"
}

func (n *Npc) LuaBuiltinFuncs() map[string]lua.LGFunction {
	return map[string]lua.LGFunction{
		"id": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			if npc.wz != nil && npc.wz.BaseSpawn != nil {
				L.Push(lua.LNumber(npc.wz.BaseSpawn.ID))
			} else {
				L.Push(lua.LNumber(0))
			}
			return 1
		},
		"show": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			npc.Show(L.CheckBool(2))
			return 0
		},
		"hidden": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			L.Push(lua.LBool(npc.hidden))
			return 1
		},
		"leave_after": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			npc.LeaveAfter(time.Duration(L.CheckInt64(2))*time.Millisecond, L.CheckString(3))
			return 0
		},
		"show_effect": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			action := L.CheckString(2)
			if L.GetTop() >= 3 {
				viewer := luax.Check[Character](L, 3)
				viewer.listener.OnNpcEffect(viewer, npc, action)
				return 0
			}
			npc.ShowEffect(action)
			return 0
		},
		"dialogues": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			lines := L.NewTable()
			texts := npc.gameWorld.GetResources().Strings.NpcStrings[npc.wz.BaseSpawn.ID]
			for i := 0; ; i++ {
				line, ok := texts[fmt.Sprintf("d%d", i)]
				if !ok {
					break
				}
				lines.Append(lua.LString(line))
			}
			L.Push(lines)
			return 1
		},
		"wz": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			if npc.wz == nil {
				L.Push(lua.LNil)
				return 1
			}
			L.Push(luax.NewLuable(L, npc.wz))
			return 1
		},
		"player_name": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			if npc.player == nil {
				L.Push(lua.LString(""))
				return 1
			}
			L.Push(lua.LString(npc.player.Name))
			return 1
		},
		"owned_by": func(L *lua.LState) int {
			npc := luax.Check[Npc](L, 1)
			ch := luax.Check[Character](L, 2)
			L.Push(lua.LBool(npc.player != nil && npc.player.CharacterID == ch.GetID()))
			return 1
		},
	}
}

func LuaCheckNpcID(L *lua.LState, idx int) (uint32, bool) {
	switch v := L.Get(idx).(type) {
	case lua.LNumber:
		return uint32(v), true
	case *lua.LUserData:
		if npc, ok := v.Value.(*Npc); ok && npc.wz != nil && npc.wz.BaseSpawn != nil {
			return uint32(npc.wz.BaseSpawn.ID), true
		}
	}
	L.ArgError(idx, "Npc or npc id expected")
	return 0, false
}

func (n *Npc) String() string {
	return n.LuaTypeName()
}

func (n *Npc) Type() lua.LValueType {
	return lua.LTUserData
}
