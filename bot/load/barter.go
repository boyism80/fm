package load

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// barter is what a script asks for the items it hands over in one exchange: meso, and items by count, for count of
// the item.
type barter struct {
	meso  int
	items map[uint32]int
	count int
}

// A script runs through so many of its paths at most, each for so long and through so many questions: a menu it
// shows again until the player leaves it would run forever.
const (
	barterPaths     = 256
	barterRun       = 50 * time.Millisecond
	barterQuestions = 40
)

// errBarterTooLong ends a path that asked more questions than barterQuestions.
var errBarterTooLong = errors.New("too many questions")

// listChoice is a list menu's #L entry in its text, when the script gives the entries in no table.
var listChoice = regexp.MustCompile(`#L(\d+)#`)

// readBarters runs the script in file as a player would meet it, every hook it returns along every answer to its
// questions, and returns each exchange it asks for by the item it hands over. The player it runs for has everything
// a script checks it for: any level, class and quest, and all the meso and items it asks. An exchange made after the
// script drew a random number hands over what chance picks, which the player cannot buy, and does not count; nor does
// one whose cost names an item by its name.
func readBarters(file string) map[uint32][]barter {
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	found := make(map[uint32][]barter)
	L := lua.NewState()
	defer L.Close()

	anything := L.NewTable()
	anyMeta := L.NewTable()
	anyFn := L.NewFunction(func(L *lua.LState) int { L.Push(anything); return 1 })
	anyMeta.RawSetString("__index", L.NewFunction(func(L *lua.LState) int { L.Push(anything); return 1 }))
	anyMeta.RawSetString("__call", anyFn)
	anyMeta.RawSetString("__concat", L.NewFunction(func(L *lua.LState) int { L.Push(lua.LString("")); return 1 }))
	for _, op := range []string{"__add", "__sub", "__mul", "__div", "__mod", "__unm", "__pow"} {
		anyMeta.RawSetString(op, L.NewFunction(func(L *lua.LState) int { L.Push(lua.LNumber(0)); return 1 }))
	}
	anyMeta.RawSetString("__len", L.NewFunction(func(L *lua.LState) int { L.Push(lua.LNumber(0)); return 1 }))
	L.SetMetatable(anything, anyMeta)
	// Every field of `anything` is `anything`, and so is what calling it gives, so its methods are too; so are the
	// globals the game server registers (Class, InventoryType, ExchangeResult), whose values all equal each other.
	globals := L.NewTable()
	globals.RawSetString("__index", L.NewFunction(func(L *lua.LState) int { L.Push(anything); return 1 }))
	L.SetMetatable(L.Get(lua.GlobalsIndex), globals)

	modules := make(map[string]lua.LValue)
	L.SetGlobal("require", L.NewFunction(func(L *lua.LState) int {
		name := L.CheckString(1)
		if m, ok := modules[name]; ok {
			L.Push(m)
			return 1
		}
		fn, err := L.LoadFile(filepath.Join(root, name+".lua"))
		if err != nil {
			L.RaiseError("%v", err)
		}
		L.Push(fn)
		L.Call(0, 1)
		modules[name] = L.Get(-1)
		return 1
	}))

	// The answers of the path being run, the count of choices each question it asked had, and whether chance has
	// spoken on it yet.
	var path, choices []int
	random := false
	answer := func(n int) int {
		i := len(choices)
		if i >= barterQuestions {
			L.RaiseError("%v", errBarterTooLong)
		}
		choices = append(choices, n)
		if i < len(path) {
			return path[i]
		}
		return 0
	}
	mathLib := L.GetGlobal("math").(*lua.LTable)
	draw := mathLib.RawGetString("random")
	mathLib.RawSetString("random", L.NewFunction(func(L *lua.LState) int {
		random = true
		top := L.GetTop()
		L.Push(draw)
		for i := 1; i <= top; i++ {
			L.Push(L.Get(i))
		}
		L.Call(top, 1)
		return 1
	}))

	held := L.NewTable()
	heldMeta := L.NewTable()
	heldMeta.RawSetString("__index", L.NewFunction(func(L *lua.LState) int {
		if L.CheckString(2) == "count" {
			L.Push(L.NewFunction(func(L *lua.LState) int { L.Push(lua.LNumber(9999)); return 1 }))
			return 1
		}
		L.Push(anything)
		return 1
	}))
	L.SetMetatable(held, heldMeta)
	number := func(v float64) lua.LGFunction {
		return func(L *lua.LState) int { L.Push(lua.LNumber(v)); return 1 }
	}
	yes := func(L *lua.LState) int { L.Push(lua.LBool(answer(2) == 0)); return 1 }
	methods := map[string]lua.LGFunction{
		"dialog":         func(L *lua.LState) int { L.Push(lua.LTrue); return 1 },
		"dialog_yes_no":  yes,
		"dialog_accept":  yes,
		"dialog_input":   func(L *lua.LState) int { L.Push(lua.LString("")); return 1 },
		"dialog_number":  func(L *lua.LState) int { L.Push(lua.LNumber(max(L.OptInt(5, 1), 1))); return 1 },
		"level":          number(200),
		"meso":           number(2e9),
		"empty_slots":    number(96),
		"gender":         number(0),
		"hp":             number(30000),
		"mp":             number(30000),
		"fame":           number(30000),
		"str":            number(999),
		"dex":            number(999),
		"int":            number(999),
		"luk":            number(999),
		"has_item":       func(L *lua.LState) int { L.Push(lua.LTrue); return 1 },
		"can_hold":       func(L *lua.LState) int { L.Push(lua.LTrue); return 1 },
		"item_count":     number(9999),
		"remaining_slot": number(96),
		"item": func(L *lua.LState) int {
			t := L.NewTable()
			t.Append(held)
			L.Push(t)
			return 1
		},
		"dialog_list": func(L *lua.LState) int {
			if t, ok := L.Get(4).(*lua.LTable); ok && t.Len() > 0 {
				L.Push(lua.LNumber(answer(t.Len()) + 1))
				return 1
			}
			entries := listChoice.FindAllStringSubmatch(L.OptString(3, ""), -1)
			if len(entries) == 0 {
				L.Push(lua.LNil)
				return 1
			}
			n, _ := strconv.Atoi(entries[answer(len(entries))][1])
			L.Push(lua.LNumber(n + 1))
			return 1
		},
		"exchange": func(L *lua.LState) int {
			L.Push(anything)
			if random {
				return 1
			}
			cost, ok := barterSide(L.Get(2))
			if !ok {
				return 1
			}
			reward, ok := barterSide(L.Get(3))
			if !ok {
				return 1
			}
			for id, n := range reward.items {
				found[id] = append(found[id], barter{meso: cost.meso, items: cost.items, count: n})
			}
			return 1
		},
	}
	me := L.NewTable()
	meMeta := L.NewTable()
	meMeta.RawSetString("__index", L.NewFunction(func(L *lua.LState) int {
		if fn, ok := methods[L.CheckString(2)]; ok {
			L.Push(L.NewFunction(fn))
			return 1
		}
		L.Push(anything)
		return 1
	}))
	L.SetMetatable(me, meMeta)

	fn, err := L.LoadFile(file)
	if err != nil {
		return nil
	}
	L.Push(fn)
	if L.PCall(0, 1, nil) != nil {
		return nil
	}
	hooks, ok := L.Get(-1).(*lua.LTable)
	L.Pop(1)
	if !ok {
		return nil
	}
	hooks.ForEach(func(_, hook lua.LValue) {
		if _, ok := hook.(*lua.LFunction); !ok {
			return
		}
		queue := [][]int{nil}
		for runs := 0; len(queue) > 0 && runs < barterPaths; runs++ {
			path, queue = queue[0], queue[1:]
			choices, random = nil, false
			ctx, cancel := context.WithTimeout(context.Background(), barterRun)
			L.SetContext(ctx)
			_ = L.CallByParam(lua.P{Fn: hook, NRet: 0, Protect: true}, me, anything, anything)
			L.RemoveContext()
			cancel()
			for i := len(path); i < len(choices); i++ {
				for k := 1; k < choices[i]; k++ {
					next := make([]int, i+1)
					for j := range i {
						next[j] = 0
						if j < len(path) {
							next[j] = path[j]
						}
					}
					next[i] = k
					queue = append(queue, next)
				}
			}
		}
	})
	return found
}

// barterSide reads a side of an exchange the way the game server does: meso, and items keyed by their id; false for
// one that names an item by its name or is no table.
func barterSide(v lua.LValue) (barter, bool) {
	side := barter{items: make(map[uint32]int)}
	if v == lua.LNil {
		return side, true
	}
	t, ok := v.(*lua.LTable)
	if !ok {
		return side, false
	}
	if n, ok := t.RawGetString("meso").(lua.LNumber); ok {
		side.meso = int(n)
	}
	items, ok := t.RawGetString("item").(*lua.LTable)
	if !ok {
		return side, t.RawGetString("item") == lua.LNil
	}
	good := true
	items.ForEach(func(k, v lua.LValue) {
		id, ok1 := k.(lua.LNumber)
		n, ok2 := v.(lua.LNumber)
		if !ok1 || !ok2 {
			good = false
			return
		}
		if n > 0 {
			side.items[uint32(id)] = int(n)
		}
	})
	return side, good
}
