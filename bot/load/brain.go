package load

import (
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/parse"
)

// Brain is the decision script every bot runs: its activity tree (`tree`) turns a snapshot of the bot into the
// activity the bot is in, one action, and the branch that chose it. Each bot runs it in its own Lua state, so the
// script's state is that bot's memory. `brain.lua` puts the tree together from the modules beside it, which it
// requires by their path (`node/hunt.lua` is `node.hunt`); every file is compiled once for all bots. The variant
// names the version of the script under trial, which the script reads as VARIANT.
type Brain struct {
	proto   *lua.FunctionProto
	modules map[string]*lua.FunctionProto
	world   *World
	variant string
}

func NewBrain(dir, variant string, world *World) (*Brain, error) {
	br := &Brain{modules: make(map[string]*lua.FunctionProto), world: world, variant: variant}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".lua" {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		chunk, err := parse.Parse(strings.NewReader(string(src)), path)
		if err != nil {
			return err
		}
		proto, err := lua.Compile(chunk, path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ".lua"), "/", ".")
		if name == "brain" {
			br.proto = proto
		} else {
			br.modules[name] = proto
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if br.proto == nil {
		return nil, fmt.Errorf("no brain.lua in %s", dir)
	}
	return br, nil
}

// state makes the Lua state of one bot with the world queries the script may call.
func (br *Brain) state(a *BotActor) (*lua.LState, error) {
	L := lua.NewState(lua.Options{CallStackSize: 64, RegistrySize: 1024 * 4})
	w := br.world
	L.SetGlobal("VARIANT", lua.LString(br.variant))
	L.SetGlobal("grounds", L.NewFunction(func(L *lua.LState) int {
		lo, hi := L.CheckInt(1), L.CheckInt(2)
		from := uint32(L.CheckInt(3))
		reach := w.reachable(from)
		s, skill := a.stats(), a.strongest()
		yields := make(map[uint32]float64)
		t := L.NewTable()
		for _, g := range w.grounds {
			if g.level < float64(lo) || g.level > float64(hi) {
				continue
			}
			if !reach[g.mapID] {
				continue
			}
			var yield float64
			for id, n := range g.mobs {
				y, ok := yields[id]
				if !ok {
					y = s.yield(a, w.wz.Monsters[id], skill)
					yields[id] = y
				}
				yield += y * float64(n)
			}
			row := L.NewTable()
			row.RawSetString("yield", lua.LNumber(yield/float64(g.spawns)))
			row.RawSetString("map", lua.LNumber(g.mapID))
			row.RawSetString("town", lua.LNumber(g.town))
			row.RawSetString("level", lua.LNumber(g.level))
			row.RawSetString("min_level", lua.LNumber(g.minLevel))
			row.RawSetString("max_level", lua.LNumber(g.maxLevel))
			row.RawSetString("spawns", lua.LNumber(g.spawns))
			row.RawSetString("undead", lua.LNumber(g.undead))
			row.RawSetString("touch", lua.LNumber(g.touch))
			row.RawSetString("acc", lua.LNumber(g.accuracy))
			row.RawSetString("exp", lua.LNumber(g.exp))
			row.RawSetString("hp", lua.LNumber(g.hp))
			row.RawSetString("dec_hp", lua.LNumber(g.decHP))
			row.RawSetString("weak", ratios(L, g.weak))
			row.RawSetString("immune", ratios(L, g.immune))
			t.Append(row)
		}
		L.Push(t)
		return 1
	}))
	L.SetGlobal("walk_time", L.NewFunction(func(L *lua.LState) int {
		from, to := uint32(L.CheckInt(1)), uint32(L.CheckInt(2))
		start := w.arrival(from, "sp")
		if from == a.b.Map {
			start, _ = a.b.Position(w.wz)
		}
		d, ok := w.walkTime(a.b, from, start, to)
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(lua.LNumber(d.Seconds()))
		return 1
	}))
	L.SetGlobal("route", L.NewFunction(func(L *lua.LState) int {
		step, ok := w.route(uint32(L.CheckInt(1)), uint32(L.CheckInt(2)))
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(lua.LString(step.portal))
		L.Push(lua.LNumber(step.steps))
		return 2
	}))
	L.SetGlobal("shops", L.NewFunction(func(L *lua.LState) int {
		t := L.NewTable()
		for _, sh := range w.shops[uint32(L.CheckInt(1))] {
			row := L.NewTable()
			row.RawSetString("npc", lua.LNumber(sh.npc))
			row.RawSetString("map", lua.LNumber(sh.mapID))
			items := L.NewTable()
			for id, price := range sh.items {
				items.RawSetInt(int(id), lua.LNumber(price))
			}
			row.RawSetString("items", items)
			t.Append(row)
		}
		L.Push(t)
		return 1
	}))
	L.SetGlobal("sailing", L.NewFunction(func(L *lua.LState) int {
		t, ok := w.lines[L.CheckString(1)]
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		at := a.now.Add(time.Duration(float64(L.CheckNumber(2)) * float64(time.Second)))
		opens, lands := t.sailing(at)
		L.Push(lua.LNumber(opens.Sub(a.now).Seconds()))
		L.Push(lua.LNumber(lands.Sub(a.now).Seconds()))
		return 2
	}))
	L.SetGlobal("price", L.NewFunction(func(L *lua.LState) int {
		price, ok := w.prices[uint32(L.CheckInt(1))]
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(lua.LNumber(price))
		return 1
	}))
	L.SetGlobal("taxi", L.NewFunction(func(L *lua.LState) int {
		t, ok := w.rideFrom(uint32(L.CheckInt(1)), uint32(L.CheckInt(2)))
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		row := L.NewTable()
		row.RawSetString("npc", lua.LNumber(t.npc))
		row.RawSetString("map", lua.LNumber(t.mapID))
		column := 0
		if c := constant.ClassType(a.b.Class); c == constant.ClassBeginner || c == constant.ClassNoblesse {
			column = 1
		}
		fares := L.NewTable()
		for to, fare := range t.fares {
			fares.RawSetInt(int(to), lua.LNumber(fare[column]))
		}
		row.RawSetString("fares", fares)
		L.Push(row)
		return 1
	}))
	L.SetGlobal("npc_map", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNumber(w.npcs[uint32(L.CheckInt(1))]))
		return 1
	}))
	L.SetGlobal("town_of", L.NewFunction(func(L *lua.LState) int {
		town, ok := w.towns[uint32(L.CheckInt(1))]
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(lua.LNumber(town))
		return 1
	}))
	L.SetGlobal("scroll_town", L.NewFunction(func(L *lua.LState) int {
		town, ok := w.scrollTown(uint32(L.CheckInt(1)), uint32(L.CheckInt(2)))
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(lua.LNumber(town))
		return 1
	}))
	L.SetGlobal("return_map", L.NewFunction(func(L *lua.LState) int {
		m := w.wz.Maps[uint32(L.CheckInt(1))]
		if m == nil || m.ReturnMapId <= 0 || w.wz.Maps[uint32(m.ReturnMapId)] == nil {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(lua.LNumber(m.ReturnMapId))
		return 1
	}))
	L.SetGlobal("item", L.NewFunction(func(L *lua.LState) int {
		L.Push(itemTable(L, w.wz, uint32(L.CheckInt(1))))
		return 1
	}))
	L.SetGlobal("skill", L.NewFunction(func(L *lua.LState) int {
		L.Push(skillTable(L, a, uint32(L.CheckInt(1))))
		return 1
	}))
	L.SetGlobal("zone", L.NewFunction(func(L *lua.LState) int {
		lo, hi := w.zone(uint32(L.CheckInt(1)), L.CheckInt(2), L.CheckInt(3))
		L.Push(lua.LNumber(lo))
		L.Push(lua.LNumber(hi))
		return 2
	}))
	L.SetGlobal("spot", L.NewFunction(func(L *lua.LState) int {
		p := w.spot(uint32(L.CheckInt(1)))
		L.Push(lua.LNumber(p.X))
		L.Push(lua.LNumber(p.Y))
		return 2
	}))
	L.SetGlobal("blocked", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LBool(a.blocked(parseAction(L.CheckTable(1)).key())))
		return 1
	}))
	L.SetGlobal("log", L.NewFunction(func(L *lua.LState) int {
		a.note(L.CheckString(1))
		return 0
	}))
	a.partyCalls(L)
	for name, proto := range br.modules {
		L.PreloadModule(name, func(L *lua.LState) int {
			L.Push(L.NewFunctionFromProto(proto))
			L.Call(0, 1)
			return 1
		})
	}
	L.Push(L.NewFunctionFromProto(br.proto))
	if err := L.PCall(0, 0, nil); err != nil {
		L.Close()
		return nil, err
	}
	return L, nil
}

func ratios(L *lua.LState, m map[string]float64) *lua.LTable {
	t := L.NewTable()
	for k, v := range m {
		t.RawSetString(k, lua.LNumber(v))
	}
	return t
}

func itemTable(L *lua.LState, resources *wz.Resources, id uint32) lua.LValue {
	model := resources.Items[id]
	if model == nil {
		return lua.LNil
	}
	t := L.NewTable()
	t.RawSetString("price", lua.LNumber(model.GetPrice()))
	t.RawSetString("capacity", lua.LNumber(model.GetCapacity()))
	t.RawSetString("rechargeable", lua.LBool(model.GetTraits()&constant.ItemTraitRechargeable != 0))
	for _, key := range []string{"hp", "mp", "hp_rate", "mp_rate", "move_to", "unit_price"} {
		t.RawSetString(key, lua.LNumber(0))
	}
	if c, ok := model.(*wz.Consume); ok {
		t.RawSetString("hp", lua.LNumber(c.ActiveEffect.HP))
		t.RawSetString("mp", lua.LNumber(c.ActiveEffect.MP))
		t.RawSetString("hp_rate", lua.LNumber(c.ActiveEffect.HPRate))
		t.RawSetString("mp_rate", lua.LNumber(c.ActiveEffect.MPRate))
		t.RawSetString("move_to", lua.LNumber(c.MoveTo))
		t.RawSetString("unit_price", lua.LNumber(c.UnitPrice))
	}
	return t
}

func skillTable(L *lua.LState, a *BotActor, id uint32) lua.LValue {
	d := a.skill(id)
	sk := a.wz.Skills[id]
	if d == nil || sk == nil {
		return lua.LNil
	}
	t := L.NewTable()
	t.RawSetString("level", lua.LNumber(a.b.Skills[id]))
	t.RawSetString("mp", lua.LNumber(d.MPCon))
	t.RawSetString("hp", lua.LNumber(d.HP))
	t.RawSetString("damage", lua.LNumber(d.Damage))
	t.RawSetString("mad", lua.LNumber(d.MAD))
	t.RawSetString("mob_count", lua.LNumber(d.MobCount))
	t.RawSetString("attack_count", lua.LNumber(d.AttackCount))
	t.RawSetString("time", lua.LNumber(d.Time.Seconds()))
	t.RawSetString("attack", lua.LBool(a.strikes(id)))
	t.RawSetString("party", lua.LBool(sk.PartyArea))
	t.RawSetString("elem", lua.LString(sk.ElemAttr))
	return t
}

// Decide runs the script on a fresh snapshot of the bot. `observe(s)` first takes in what happened, so no event is
// lost to whatever acts. Then it descends the activity tree (`tree`) and moves the bot to the nodes it settles on.
// The reflexes of those nodes (`reflexes`, outer nodes first) may cut in without leaving the activity. When none
// acts, the leaf plans: its `act(s)` answers one action or a list of them, and is asked only as the bot comes to the
// leaf or its plan runs out, so keep is true while the leaf's plan runs on. A leaf that answers nothing changed what
// the tree stands on (it chose a ground, finished its errands), so the tree is descended again, up to treePasses
// times.
func (br *Brain) Decide(a *BotActor, events []string) (plan []*order, keep bool) {
	if a.L == nil {
		L, err := br.state(a)
		if err != nil {
			a.note("brain: " + err.Error())
			return nil, false
		}
		a.L = L
	}
	L := a.L
	s := a.snapshot(L, events)
	if observe := L.GetGlobal("observe"); observe != lua.LNil {
		if err := L.CallByParam(lua.P{Fn: observe, NRet: 0, Protect: true}, s); err != nil {
			a.note("brain: " + err.Error())
			return nil, false
		}
	}
	root, ok := L.GetGlobal("tree").(*lua.LTable)
	if !ok {
		a.note("brain: no activity tree")
		return nil, false
	}

	for range treePasses {
		nodes, names, err := br.descend(L, root, s)
		if err != nil {
			a.note("brain: " + err.Error())
			return nil, false
		}
		leaf := nodes[len(nodes)-1]
		stayed := len(a.activity.nodes) > 0 && a.activity.nodes[len(a.activity.nodes)-1] == leaf
		if err := br.move(L, a, nodes, s); err != nil {
			a.note("brain: " + err.Error())
			return nil, false
		}
		a.activity.path = strings.Join(names, "/")

		for _, n := range nodes {
			reflexes, ok := n.RawGetString("reflexes").(*lua.LTable)
			if !ok {
				continue
			}
			for i := 1; i <= reflexes.Len(); i++ {
				ret, via, err := br.answer(L, reflexes.RawGetInt(i), s)
				if err != nil {
					a.note("brain: " + err.Error())
					return nil, false
				}
				if t, ok := ret.(*lua.LTable); ok {
					return parsePlan(t, via, true), false
				}
			}
		}

		if stayed && a.orders.active() {
			return nil, true
		}
		ret, via, err := br.answer(L, leaf.RawGetString("act"), s)
		if err != nil {
			a.note("brain: " + err.Error())
			return nil, false
		}
		if t, ok := ret.(*lua.LTable); ok {
			return parsePlan(t, via, false), false
		}
	}
	a.note("brain: the activity tree settled on no action")
	return nil, false
}

// rule asks the script's rule `rules[name](s, to, why, town)` for the next step of an order, from a fresh snapshot:
// an action and the branch that chose it, or nil when the rule has none.
func (br *Brain) rule(a *BotActor, name string, act *Action) (*Action, string) {
	L := a.L
	rules, ok := L.GetGlobal("rules").(*lua.LTable)
	if !ok {
		a.note("brain: no rules")
		return nil, ""
	}
	s := a.snapshot(L, nil)
	town := lua.LValue(lua.LNil)
	if act.Town != 0 {
		town = lua.LNumber(act.Town)
	}
	if err := L.CallByParam(lua.P{Fn: rules.RawGetString(name), NRet: 2, Protect: true}, s, lua.LNumber(act.Map), lua.LString(act.Why), town); err != nil {
		a.note("brain: " + err.Error())
		return nil, ""
	}
	ret, via := L.Get(-2), L.Get(-1)
	L.Pop(2)
	t, ok := ret.(*lua.LTable)
	if !ok {
		return nil, ""
	}
	return parseAction(t), via.String()
}

// treePasses is how many times one decision descends the tree while leaves answer nothing.
const treePasses = 3

// descend walks the tree from the root, at each node into the first child whose `when(s)` holds (a child with no
// `when` always does), down to a leaf.
func (br *Brain) descend(L *lua.LState, root *lua.LTable, s *lua.LTable) ([]*lua.LTable, []string, error) {
	var nodes []*lua.LTable
	var names []string
	for node := root; node != nil; {
		nodes = append(nodes, node)
		names = append(names, lua.LVAsString(node.RawGetString("name")))
		children, ok := node.RawGetString("children").(*lua.LTable)
		if !ok {
			break
		}
		node = nil
		for i := 1; i <= children.Len(); i++ {
			child, ok := children.RawGetInt(i).(*lua.LTable)
			if !ok {
				continue
			}
			when := child.RawGetString("when")
			if when == lua.LNil {
				node = child
				break
			}
			if err := L.CallByParam(lua.P{Fn: when, NRet: 1, Protect: true}, s); err != nil {
				return nil, nil, err
			}
			holds := lua.LVAsBool(L.Get(-1))
			L.Pop(1)
			if holds {
				node = child
				break
			}
		}
		if node == nil {
			return nil, nil, fmt.Errorf("no child of %s holds", strings.Join(names, "/"))
		}
	}
	return nodes, names, nil
}

// move takes the bot from the nodes it stood in to the given ones: it leaves the nodes it no longer stands in
// (`leave`, deepest first) and enters the new ones (`enter`, outer first).
func (br *Brain) move(L *lua.LState, a *BotActor, nodes []*lua.LTable, s *lua.LTable) error {
	kept := 0
	for kept < len(nodes) && kept < len(a.activity.nodes) && nodes[kept] == a.activity.nodes[kept] {
		kept++
	}
	for i := len(a.activity.nodes) - 1; i >= kept; i-- {
		if err := br.hook(L, a.activity.nodes[i], "leave", s); err != nil {
			return err
		}
	}
	for _, n := range nodes[kept:] {
		if err := br.hook(L, n, "enter", s); err != nil {
			return err
		}
	}
	a.activity.nodes = nodes
	return nil
}

// answer calls a leaf's act or a reflex: an action table, or nil when it has nothing to do, and the branch name.
func (br *Brain) answer(L *lua.LState, fn lua.LValue, s *lua.LTable) (lua.LValue, string, error) {
	if err := L.CallByParam(lua.P{Fn: fn, NRet: 2, Protect: true}, s); err != nil {
		return nil, "", err
	}
	ret, via := L.Get(-2), L.Get(-1)
	L.Pop(2)
	return ret, via.String(), nil
}

// hook calls the node's enter or leave function, when it has one.
func (br *Brain) hook(L *lua.LState, node *lua.LTable, name string, s *lua.LTable) error {
	fn := node.RawGetString(name)
	if fn == lua.LNil {
		return nil
	}
	return L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, s)
}

// parsePlan reads what a leaf or a reflex answered: one action, or a list of them in order, each with the branch
// that chose it (`via`, the answer's by default) and the earlier ones of the list it needs done first (`needs`).
func parsePlan(t *lua.LTable, via string, reflex bool) []*order {
	if t.RawGetString("kind") != lua.LNil {
		return []*order{{act: parseAction(t), via: via, reflex: reflex}}
	}
	var plan []*order
	for i := 1; i <= t.Len(); i++ {
		item, ok := t.RawGetInt(i).(*lua.LTable)
		if !ok {
			continue
		}
		ord := &order{act: parseAction(item), via: via, reflex: reflex}
		if v := item.RawGetString("via"); v != lua.LNil {
			ord.via = v.String()
		}
		if needs, ok := item.RawGetString("needs").(*lua.LTable); ok {
			for j := 1; j <= needs.Len(); j++ {
				if n := int(lua.LVAsNumber(needs.RawGetInt(j))); n >= 1 && n <= len(plan) {
					ord.needs = append(ord.needs, plan[n-1])
				}
			}
		}
		plan = append(plan, ord)
	}
	return plan
}

func parseAction(t *lua.LTable) *Action {
	num := func(key string) float64 { return float64(lua.LVAsNumber(t.RawGetString(key))) }
	act := &Action{
		Kind:   lua.LVAsString(t.RawGetString("kind")),
		Map:    uint32(num("map")),
		Pos:    types.Point[int16]{X: int16(num("x")), Y: int16(num("y"))},
		Portal: lua.LVAsString(t.RawGetString("portal")),
		NPC:    uint32(num("npc")),
		Item:   uint32(num("item")),
		Count:  int(num("count")),
		Skill:  uint32(num("skill")),
		Until:  make(map[string]float64),
		Order:  int(num("order")),
		Why:    lua.LVAsString(t.RawGetString("why")),
		Town:   uint32(num("town")),
		Wait:   time.Duration(num("seconds") * float64(time.Second)),
	}
	if list, ok := t.RawGetString("skills").(*lua.LTable); ok {
		list.ForEach(func(_, v lua.LValue) {
			if c, ok := v.(*lua.LTable); ok {
				act.Skills = append(act.Skills, attackChoice{ID: uint32(lua.LVAsNumber(c.RawGetString("id"))), Power: float64(lua.LVAsNumber(c.RawGetString("power")))})
			}
		})
	}
	if zone, ok := t.RawGetString("zone").(*lua.LTable); ok && zone.Len() == 2 {
		act.Zone = []int16{int16(lua.LVAsNumber(zone.RawGetInt(1))), int16(lua.LVAsNumber(zone.RawGetInt(2)))}
	}
	if until, ok := t.RawGetString("until").(*lua.LTable); ok {
		until.ForEach(func(k, v lua.LValue) { act.Until[k.String()] = float64(lua.LVAsNumber(v)) })
	}
	return act
}

// snapshot is what the bot knows now, in the script's words.
func (a *BotActor) snapshot(L *lua.LState, events []string) *lua.LTable {
	b := a.b
	s := L.NewTable()
	me, _ := b.Position(a.wz)
	st := a.stats()
	set := func(t *lua.LTable, k string, v float64) { t.RawSetString(k, lua.LNumber(v)) }

	set(s, "map", float64(b.Map))
	set(s, "x", float64(me.X))
	set(s, "y", float64(me.Y))
	set(s, "hp", float64(b.HP))
	set(s, "max_hp", float64(b.MaxHP))
	set(s, "mp", float64(b.MP))
	set(s, "max_mp", float64(b.MaxMP))
	set(s, "level", float64(b.Level))
	set(s, "class", float64(b.Class))
	set(s, "meso", float64(b.Meso))
	set(s, "str", float64(st.str))
	set(s, "dex", float64(st.dex))
	set(s, "int", float64(st.intl))
	set(s, "luk", float64(st.luk))
	set(s, "pad", float64(st.pad))
	set(s, "mad", float64(st.mad))
	set(s, "pdd", float64(st.pdd))
	set(s, "acc", float64(st.acc))
	set(s, "eva", float64(st.eva))
	set(s, "weapon_type", float64(st.weaponType))
	set(s, "projectiles", float64(min(a.projectiles(), 1<<30)))
	recharges := L.NewTable()
	for id, room := range a.recharges() {
		recharges.RawSetInt(int(id), lua.LNumber(room))
	}
	s.RawSetString("recharges", recharges)
	set(s, "free_use", float64(a.freeSlots(constant.InventoryTypeConsume)))
	set(s, "free_etc", float64(a.freeSlots(constant.InventoryTypeETC)))
	set(s, "free_equip", float64(a.freeSlots(constant.InventoryTypeEquipment)))
	set(s, "mobs", float64(len(b.Mobs)))
	s.RawSetString("town", lua.LBool(a.wz.Maps[b.Map] != nil && a.wz.Maps[b.Map].IsTown))
	s.RawSetString("ranged", lua.LBool(a.ranged()))
	s.RawSetString("soul_arrow", lua.LBool(a.soulArrow()))
	s.RawSetString("dead", lua.LBool(b.HP == 0))
	size := 1
	if a.crew != nil {
		size = a.crew.size
	}
	set(s, "party_size", float64(size))
	set(s, "party_index", float64(a.member))
	set(s, "now", float64(a.now.UnixMilli())/1000)

	items := L.NewTable()
	for _, tab := range []constant.InventoryType{constant.InventoryTypeConsume, constant.InventoryTypeETC} {
		for slot, it := range b.Items[tab] {
			if slot > 0 {
				id := lua.LNumber(it.ItemID)
				items.RawSet(id, lua.LNumber(lua.LVAsNumber(items.RawGet(id))+lua.LNumber(it.Count)))
			}
		}
	}
	s.RawSetString("items", items)
	// What the loot the bot carries sells for: its etc items and the equipment it does not wear.
	loot := 0
	for _, tab := range []constant.InventoryType{constant.InventoryTypeETC, constant.InventoryTypeEquipment} {
		for slot, it := range b.Items[tab] {
			if model := a.wz.Items[it.ItemID]; slot > 0 && model != nil {
				loot += int(model.GetPrice()) * int(it.Count)
			}
		}
	}
	set(s, "loot", float64(loot))

	skills := L.NewTable()
	for id, lv := range b.Skills {
		if lv > 0 {
			skills.RawSetInt(int(id), lua.LNumber(lv))
		}
	}
	s.RawSetString("skills", skills)

	buffs := L.NewTable()
	for id, until := range a.buffs {
		if left := until.Sub(a.now); left > 0 {
			buffs.RawSetInt(int(id), lua.LNumber(left.Seconds()))
		}
	}
	s.RawSetString("buffs", buffs)

	ev := L.NewTable()
	for _, e := range events {
		ev.RawSetString(e, lua.LTrue)
	}
	s.RawSetString("events", ev)

	s.RawSetString("party", a.partyTable(L))

	if r := a.orders.running; r != nil {
		s.RawSetString("doing", lua.LString(r.act.Kind))
	}
	plan := L.NewTable()
	for _, ord := range a.orders.list {
		o := L.NewTable()
		set(o, "order", float64(ord.act.Order))
		o.RawSetString("kind", lua.LString(ord.act.Kind))
		o.RawSetString("state", lua.LString(orderStates[ord.state]))
		plan.Append(o)
	}
	s.RawSetString("plan", plan)
	return s
}

// note keeps the last lines the brain logged for the run report.
func (a *BotActor) note(line string) {
	log.Printf("%s: %s", a.b.Name, line)
	a.notes = append(a.notes, fmt.Sprintf("%s %s", a.now.Format(time.TimeOnly), line))
	if len(a.notes) > 20 {
		a.notes = a.notes[len(a.notes)-20:]
	}
}
