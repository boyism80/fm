package load

import (
	"bytes"
	"cmp"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
	"github.com/robfig/cron/v3"
)

// Maps whose return map is this have none.
const noReturnMap = 999999999

// ground is a map the brain may hunt on, summed up from its WZ spawns.
type ground struct {
	mapID  uint32
	town   uint32
	level  float64
	spawns int
	// mobs are every mob the map spawns, the bosses and the timed ones it does not hunt as well: each strikes the bot
	// there.
	mobs map[uint32]int
}

// How long a warp through a portal takes, from the request to standing in the next map.
const warpTime = 500 * time.Millisecond

// Shops in buildings this many portals from a town count as the town's shops.
const townReach = 2

// shop is an NPC shop of a town, the map it stands in, and what it sells at which price. One with no WZ shop sells by
// its NPC's words (talk): a menu with an entry (from 1) for each item, a number asked of how many, at most most a talk,
// daily of an item a day (none for no bound), and only to a character that has done quest.
type shop struct {
	npc   uint32
	mapID uint32
	items map[uint32]int
	talk  bool
	menu  map[uint32]int
	daily map[uint32]int
	most  int
	quest uint32
}

// taxi is the driver standing in a town and the map it stands in, and what its list shows for each town it drives
// to: the full fare and a beginner's.
type taxi struct {
	npc   uint32
	mapID uint32
	fares map[uint32][2]int
}

// timetable is when a line's ship docks, how long after that the clerk takes tickets, when it leaves, and how
// long it sails.
type timetable struct {
	docks  cron.Schedule
	entry  time.Duration
	leaves time.Duration
	sails  time.Duration
}

// sailing is the ship a bot reaching the gate at `at` can board: when boarding opens and when the ship lands.
func (t timetable) sailing(at time.Time) (time.Time, time.Time) {
	dock := t.docks.Next(at.Add(-t.entry))
	return dock, dock.Add(t.leaves + t.sails)
}

// The timetable a ship line's script keeps: the dock cron and the milliseconds to the end of boarding, the
// takeoff, and the landing.
var (
	dockCron   = regexp.MustCompile(`local DOCK_CRON = "([^"]+)"`)
	entryMs    = regexp.MustCompile(`local STOP_ENTRY_MS = (\d+)`)
	takeoffMs  = regexp.MustCompile(`local TAKEOFF_MS = (\d+)`)
	sailMs     = regexp.MustCompile(`local SAIL_MS = (\d+)`)
	cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
)

// What a script that sells by words holds: a row of its goods in menu order (item, price, and how many a day), the
// quest a buyer must have done, the most the number it asks lets through, and the trade itself.
var (
	goodsRow  = regexp.MustCompile(`item = (\d+),\s*cost = (\d+)(?:,\s*max = (\d+))?`)
	questGate = regexp.MustCompile(`me:quest\((\d+)\):completed\(\)`)
	numberMax = regexp.MustCompile(`(?s)me:dialog_number\(.*?,\s*\d+,\s*\d+,\s*(\d+)\)`)
)

// fareRow is a row of a taxi script's routes: { map, fare, beginner fare }.
var fareRow = regexp.MustCompile(`\{\s*(\d+),\s*(\d+),\s*(\d+)\s*\}`)

// gearID is an equipment or scroll id a script names.
var gearID = regexp.MustCompile(`\b(?:1\d{6}|204\d{4})\b`)

// questItem is a row of the startup script: an item that drops only for a character on its quest.
var questItem = regexp.MustCompile(`register_quest_item\((\d+),\s*(\d+)\)`)

// What an NPC script asks of the player: its calls on it, the move to a map (at a portal, or the map's first), and
// the level below which it refuses.
var (
	playerCall = regexp.MustCompile(`me:(\w+)\(`)
	mapCall    = regexp.MustCompile(`me:map\((\d+)(?:,\s*(\d+))?\)`)
	levelBar   = regexp.MustCompile(`me:level\(\)\s*<\s*(\d+)`)
)

// gateCalls are the calls of an NPC that takes anyone of its level on: its words, a yes, the level, the move.
var gateCalls = map[string]bool{"dialog": true, "dialog_yes_no": true, "level": true, "map": true}

// How long the talk with a gate's NPC takes: the click, its words, and the yes.
const gateTalk = 3 * time.Second

// World is what every bot knows of the game before playing: hunting grounds, towns and their shops, the lowest price
// a shop sells each item for, return scrolls, ship timetables, and the portal ways between maps. It is built once
// from WZ and the scripts and only read afterwards.
type World struct {
	wz      *wz.Resources
	grounds []ground
	shops   map[uint32][]shop
	prices  map[uint32]int
	// points are the least the shops ask for a point of HP and of MP, what the HP and MP a potion no shop sells fills is
	// worth (Lua point_prices).
	points wz.PointPrices
	// sales is what the cash shop sells one of for good for the least NX, by item.
	sales map[uint32]*wz.Commodity
	// teachers is the cash item on sale that teaches a pet each skill for the least NX (Item.wz/Cash/0519.img).
	teachers map[constant.PetSkill]uint32
	taxis    map[uint32]taxi
	lines    map[string]timetable
	npcs     map[uint32]uint32
	towns    map[uint32]uint32
	gates    map[uint32][]gate
	// bars are the levels the gates ask, lowest first: a bot passes the gates of the first `opened` of them.
	bars []int
	// rewards is what its quests give, the most of each one quest gives. traded is what a player comes by at a cost the
	// bot may not read: what a shop off its towns sells and its scripts hand over in an exchange. The shops of its
	// towns sell at prices.
	rewards map[uint32]int
	traded  map[uint32]bool
	// barters is what the scripts of its NPCs, quests and items ask for each item they hand over (readBarters).
	barters map[uint32][]barter
	rates   config.BotRates
	// lore is what bots found hunting each ground before this run, by class.
	lore *lore

	mu        sync.Mutex
	routes    map[routeKey]routeStep
	reach     map[reachKey]map[uint32]bool
	crossings map[crossing]func() walk
}

// gate is an NPC that takes a player of at least `level` from the map it stands in to portal `portal` of map `to`
// after its words and a yes, as Jeff does up the El Nath Mountains: a way the portals do not give.
type gate struct {
	npc    uint32
	at     types.Point[int16]
	to     uint32
	portal uint8
	level  int
}

// crossing is a walk across one map from a point into one of its portals, or to the NPC of one of its gates.
type crossing struct {
	mapID uint32
	from  types.Point[int16]
	to    wz.Portal
	gate  gate
}

// target is the map a crossing takes the bot to.
func (c crossing) target() uint32 {
	if c.gate.npc != 0 {
		return c.gate.to
	}
	return uint32(c.to.TargetMapId)
}

// landing is where a crossing leaves the bot in its target map.
func (w *World) landing(c crossing) types.Point[int16] {
	if c.gate.npc == 0 {
		return w.arrival(c.target(), c.to.Target)
	}
	if p, ok := w.wz.Maps[c.gate.to].Portals[c.gate.portal]; ok {
		return p.Position
	}
	return w.spot(c.gate.to)
}

type routeKey struct {
	from, to uint32
	opened   int
}

type reachKey struct {
	from   uint32
	opened int
}

// walk is how long a crossing takes, and whether the client's walk gets there at all.
type walk struct {
	time time.Duration
	ok   bool
}

// routeStep is the first way out of the walk route finds, a portal or a gate's NPC, with the whole walk.
type routeStep struct {
	portal string
	npc    uint32
	steps  int
	path   []crossing
	ok     bool
}

func NewWorld(resources *wz.Resources, scripts string, rates config.BotRates) *World {
	w := &World{wz: resources, rates: rates, shops: make(map[uint32][]shop), prices: make(map[uint32]int), points: resources.PointPrices(), sales: make(map[uint32]*wz.Commodity), teachers: make(map[constant.PetSkill]uint32), taxis: make(map[uint32]taxi), lines: make(map[string]timetable), npcs: make(map[uint32]uint32), towns: make(map[uint32]uint32), gates: make(map[uint32][]gate), routes: make(map[routeKey]routeStep), reach: make(map[reachKey]map[uint32]bool), crossings: make(map[crossing]func() walk)}
	w.lore, _ = readLore("")
	for _, m := range resources.Maps {
		for _, sp := range m.NpcSpawns {
			if at, ok := w.npcs[sp.ID]; !ok || m.ID < at {
				w.npcs[sp.ID] = m.ID
			}
		}
	}
	// A town is a WZ town the maps around it send a player back to. WZ marks the buildings of a town as towns of their
	// own that each return to itself (Ellinia's shops, Omega Sector's), and gives some towns no return map (Mu Lung).
	for _, m := range resources.Maps {
		if town := resources.Maps[uint32(m.ReturnMapId)]; town != nil && town.IsTown && town.ID != m.ID {
			w.towns[town.ID] = town.ID
		}
	}
	towns := slices.Sorted(maps.Keys(w.towns))
	for _, town := range towns {
		w.collectShops(town, scripts)
	}
	for _, sn := range slices.Sorted(maps.Keys(resources.Commodities)) {
		c := resources.Commodities[sn]
		if !c.OnSale || c.Count != 1 || c.Period != 0 || c.Price == 0 || len(c.Package) > 0 {
			continue
		}
		if old, ok := w.sales[c.ItemID]; !ok || c.Price < old.Price {
			w.sales[c.ItemID] = c
		}
	}
	for _, id := range slices.Sorted(maps.Keys(w.sales)) {
		model, ok := resources.Items[id].(*wz.CashItem)
		if !ok || model.PetSkill == 0 || !model.PetSkillAdd {
			continue
		}
		if old, ok := w.teachers[model.PetSkill]; !ok || w.sales[id].Price < w.sales[old].Price {
			w.teachers[model.PetSkill] = id
		}
	}
	// A town's taxi is the driver standing in it whose list shows other towns; its script builds the list from rows of
	// { map, fare, beginner fare }. The name does not tell: Lith Harbor's driver has none of a taxi, and the deluxe
	// taxis of Lith Harbor and Ellinia drive only to the Ant Tunnel.
	for _, town := range towns {
		m := resources.Maps[town]
		for _, sp := range m.NpcSpawns {
			data, err := os.ReadFile(filepath.Join(scripts, "npc", strconv.Itoa(int(sp.ID))+".lua"))
			if err != nil {
				continue
			}
			fares := make(map[uint32][2]int)
			for _, row := range fareRow.FindAllStringSubmatch(string(data), -1) {
				to, _ := strconv.Atoi(row[1])
				full, _ := strconv.Atoi(row[2])
				beginner, _ := strconv.Atoi(row[3])
				if town := uint32(to); w.towns[town] == town && town != m.ID {
					fares[town] = [2]int{full, beginner}
				}
			}
			if len(fares) > 0 {
				w.taxis[m.ID] = taxi{npc: sp.ID, mapID: m.ID, fares: fares}
				break
			}
		}
	}
	w.collectGates(scripts)
	// A ship line is a state machine script that keeps its own timetable, or a route of the shared ferry library that
	// keeps one for all its lines; the server runs its cron on local time.
	routes, _ := os.ReadFile(filepath.Join(scripts, "lib", "ferry_route.lua"))
	files, _ := filepath.Glob(filepath.Join(scripts, "state_machine", "*.lua"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text := string(data)
		if strings.Contains(text, `require("script/lib/ferry_route")`) {
			text = string(routes)
		}
		cronRow, entry, takeoff, sail := dockCron.FindStringSubmatch(text), entryMs.FindStringSubmatch(text), takeoffMs.FindStringSubmatch(text), sailMs.FindStringSubmatch(text)
		if cronRow == nil || entry == nil || takeoff == nil || sail == nil {
			continue
		}
		docks, err := cronParser.Parse(cronRow[1])
		if err != nil {
			continue
		}
		ms := func(row []string) time.Duration {
			n, _ := strconv.Atoi(row[1])
			return time.Duration(n) * time.Millisecond
		}
		w.lines[strings.TrimSuffix(filepath.Base(file), ".lua")] = timetable{docks: docks, entry: ms(entry), leaves: ms(takeoff), sails: ms(sail)}
	}
	// The game server registers them as it starts, for resources do not tell them (Resources.DropQuest).
	startup, _ := os.ReadFile(filepath.Join(scripts, "startup.lua"))
	for _, row := range questItem.FindAllStringSubmatch(string(startup), -1) {
		item, _ := strconv.Atoi(row[1])
		quest, _ := strconv.Atoi(row[2])
		resources.QuestItems[uint32(item)] = uint32(quest)
	}
	w.rewards, w.traded = make(map[uint32]int), make(map[uint32]bool)
	for _, sh := range resources.Shops {
		for _, it := range sh.Items {
			w.traded[it.ItemID] = true
		}
	}
	// A quest gives its reward to whoever the server lets start it: in its dates, at a level a character reaches, from
	// an NPC that stands in a map.
	now := time.Now()
	for _, q := range resources.Quests {
		r := q.Start.Requirements
		if q.Meta.Blocked || !r.Start.IsZero() && now.Before(r.Start) || !r.End.IsZero() && !now.Before(r.End) || r.LevelMin >= len(resources.ExpTable) {
			continue
		}
		if _, ok := w.npcs[r.NPC]; r.NPC != 0 && !ok {
			continue
		}
		for _, it := range slices.Concat(q.Start.Actions.Item, q.Complete.Actions.Item) {
			if it.Count > 0 && it.Prop.RandomWeight() == 0 {
				w.rewards[it.ItemID] = max(w.rewards[it.ItemID], it.Count)
			}
		}
	}
	// What a script hands over in an exchange: an NPC's that stands in a map, a quest's, and an item's that opens into
	// others (the incubator), save a script only staff run. The scripts name their items in tables the exchange draws
	// from, so every equipment and scroll a giving script names counts.
	givers, _ := filepath.Glob(filepath.Join(scripts, "npc", "*.lua"))
	for i := len(givers) - 1; i >= 0; i-- {
		npc, _ := strconv.Atoi(strings.TrimSuffix(filepath.Base(givers[i]), ".lua"))
		if _, ok := w.npcs[uint32(npc)]; !ok {
			givers = slices.Delete(givers, i, i+1)
		}
	}
	for _, dir := range []string{"quest", "item"} {
		files, _ := filepath.Glob(filepath.Join(scripts, dir, "*.lua"))
		givers = append(givers, files...)
	}
	// What a run of the script reads of its exchanges is priced (barters); all it names is traded, what no run reaches
	// (by a question it cannot answer or a draw of chance) and what is asked of no source the bot prices with it.
	w.barters = make(map[uint32][]barter)
	for _, file := range givers {
		data, err := os.ReadFile(file)
		if err != nil || !bytes.Contains(data, []byte("exchange(")) || bytes.Contains(data, []byte("me:role()")) {
			continue
		}
		read := readBarters(file)
		for id, list := range read {
			w.barters[id] = append(w.barters[id], list...)
		}
		for _, id := range gearID.FindAll(data, -1) {
			n, _ := strconv.Atoi(string(id))
			w.traded[uint32(n)] = true
		}
	}
	for _, m := range resources.Maps {
		if g, ok := w.summarize(m); ok {
			w.grounds = append(w.grounds, g)
		}
	}
	slices.SortFunc(w.grounds, func(p, q ground) int { return int(p.level*100) - int(q.level*100) })
	return w
}

// ReadLore reads what bots found hunting each ground in the runs before (lore) from path, where this run adds what its
// bots find (SaveLore); none where path is empty or holds nothing yet.
func (w *World) ReadLore(path string) error {
	l, err := readLore(path)
	if err != nil {
		return err
	}
	w.lore = l
	return nil
}

// SaveLore writes the lore with what this run's bots found added to it.
func (w *World) SaveLore() error {
	return w.lore.save()
}

// collectGates finds the gates: the NPCs whose script moves the player to one map, asking nothing but a yes and,
// when it refuses below a level, that level.
func (w *World) collectGates(scripts string) {
	rules := make(map[uint32]*gate)
	rule := func(npc uint32) *gate {
		if g, ok := rules[npc]; ok {
			return g
		}
		rules[npc] = nil
		data, err := os.ReadFile(filepath.Join(scripts, "npc", strconv.Itoa(int(npc))+".lua"))
		if err != nil {
			return nil
		}
		text := string(data)
		moves := mapCall.FindAllStringSubmatch(text, -1)
		if len(moves) != 1 {
			return nil
		}
		for _, call := range playerCall.FindAllStringSubmatch(text, -1) {
			if !gateCalls[call[1]] {
				return nil
			}
		}
		to, _ := strconv.Atoi(moves[0][1])
		portal, _ := strconv.Atoi(moves[0][2])
		g := &gate{npc: npc, to: uint32(to), portal: uint8(portal)}
		if bar := levelBar.FindStringSubmatch(text); bar != nil {
			g.level, _ = strconv.Atoi(bar[1])
		}
		if w.wz.Maps[g.to] == nil {
			return nil
		}
		rules[npc] = g
		return g
	}
	for _, id := range slices.Sorted(maps.Keys(w.wz.Maps)) {
		m := w.wz.Maps[id]
		for _, key := range slices.Sorted(maps.Keys(m.NpcSpawns)) {
			sp := m.NpcSpawns[key]
			g := rule(sp.ID)
			if g == nil || g.to == id {
				continue
			}
			at := *g
			at.at = types.Point[int16]{X: sp.Position.X, Y: sp.CollisionY}
			w.gates[id] = append(w.gates[id], at)
			if !slices.Contains(w.bars, at.level) {
				w.bars = append(w.bars, at.level)
			}
		}
	}
	slices.Sort(w.bars)
}

// opened is how many of the gates' levels a bot of level `level` has reached.
func (w *World) opened(level int) int {
	n := 0
	for n < len(w.bars) && w.bars[n] <= level {
		n++
	}
	return n
}

// exits are the ways out of map `id` from point `at`: its plain portals, and the gates of the first `opened` levels.
func (w *World) exits(id uint32, at types.Point[int16], opened int) []crossing {
	m := w.wz.Maps[id]
	if m == nil {
		return nil
	}
	var out []crossing
	for _, key := range slices.Sorted(maps.Keys(m.Portals)) {
		p := m.Portals[key]
		if _, ok := w.leads(p); ok {
			out = append(out, crossing{mapID: id, from: at, to: p})
		}
	}
	for _, g := range w.gates[id] {
		if w.opened(g.level) <= opened {
			out = append(out, crossing{mapID: id, from: at, gate: g})
		}
	}
	return out
}

// collectShops finds the shops of a town: in the town and in the buildings a few portals from it, leaving out other
// towns. An NPC with no WZ shop whose script trades meso for goods it lists is a shop that sells by words (talkShop).
func (w *World) collectShops(town uint32, scripts string) {
	depth := map[uint32]int{town: 0}
	queue := []uint32{town}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		m := w.wz.Maps[cur]
		if m == nil {
			continue
		}
		if _, taken := w.towns[cur]; !taken || cur == town {
			w.towns[cur] = town
		}
		for _, sp := range m.NpcSpawns {
			var sh shop
			if s := w.wz.Shops[sp.ID]; s != nil {
				sh = shop{npc: s.NpcID, mapID: cur, items: make(map[uint32]int, len(s.Items))}
				for _, it := range s.Items {
					sh.items[it.ItemID] = it.Price
				}
			} else if talk, ok := talkShop(sp.ID, cur, scripts); ok {
				sh = talk
			} else {
				continue
			}
			for id, price := range sh.items {
				if old, ok := w.prices[id]; price > 0 && (!ok || price < old) {
					w.prices[id] = price
				}
			}
			w.shops[town] = append(w.shops[town], sh)
		}
		if depth[cur] == townReach {
			continue
		}
		for _, p := range m.Portals {
			if p.ScriptName != "" || p.TargetMapId < 0 || p.TargetMapId == noReturnMap || p.Name == "" {
				continue
			}
			next := uint32(p.TargetMapId)
			nm := w.wz.Maps[next]
			if _, seen := depth[next]; seen || nm == nil || len(nm.MobSpawns) > 0 || w.towns[next] == next {
				continue
			}
			depth[next] = depth[cur] + 1
			queue = append(queue, next)
		}
	}
}

// talkShop is the shop an NPC's script makes of its words, false for a script that sells nothing so. Its goods count
// among the lowest prices (World.prices) as those of any shop: left out, a dropped Elixir was worth nothing, and the
// bot neither looted it nor weighed it (docs/bot-history.ko.md 2026-12-17).
func talkShop(npc, mapID uint32, scripts string) (shop, bool) {
	data, err := os.ReadFile(filepath.Join(scripts, "npc", strconv.Itoa(int(npc))+".lua"))
	if err != nil {
		return shop{}, false
	}
	text := string(data)
	most := numberMax.FindStringSubmatch(text)
	rows := goodsRow.FindAllStringSubmatch(text, -1)
	if most == nil || len(rows) == 0 || !strings.Contains(text, "me:exchange(") {
		return shop{}, false
	}
	sh := shop{npc: npc, mapID: mapID, items: make(map[uint32]int), talk: true, menu: make(map[uint32]int), daily: make(map[uint32]int)}
	sh.most, _ = strconv.Atoi(most[1])
	if gate := questGate.FindStringSubmatch(text); gate != nil {
		quest, _ := strconv.Atoi(gate[1])
		sh.quest = uint32(quest)
	}
	for i, row := range rows {
		item, _ := strconv.Atoi(row[1])
		price, _ := strconv.Atoi(row[2])
		sh.items[uint32(item)] = price
		sh.menu[uint32(item)] = i + 1
		if row[3] != "" {
			sh.daily[uint32(item)], _ = strconv.Atoi(row[3])
		}
	}
	return sh, true
}

// seller is the shop the NPC keeps.
func (w *World) seller(npc uint32) (shop, bool) {
	for _, shops := range w.shops {
		for _, sh := range shops {
			if sh.npc == npc {
				return sh, true
			}
		}
	}
	return shop{}, false
}

// openers are the quests a character of level has done that open the shops that sell by words (shop.quest): each one
// a shop asks for, with the quests it asks for before it, when the character is old enough to start them all. A player
// of the level of the grounds that need the shop's goods has long done them.
func (w *World) openers(level int) []uint32 {
	var done []uint32
	var chain func(id uint32) bool
	chain = func(id uint32) bool {
		q := w.wz.Quests[id]
		if q == nil || q.Start.Requirements.LevelMin > level {
			return false
		}
		for before := range q.Start.Requirements.Quest {
			if !chain(before) {
				return false
			}
		}
		if !slices.Contains(done, id) {
			done = append(done, id)
		}
		return true
	}
	for _, town := range slices.Sorted(maps.Keys(w.shops)) {
		for _, sh := range w.shops[town] {
			if sh.quest != 0 {
				chain(sh.quest)
			}
		}
	}
	return done
}

// summarize sums up a map's spawns into a hunting ground; a town, a boss map, a map with no way back to a town
// with a shop, or one the bot cannot walk to from that town is no ground.
func (w *World) summarize(m *wz.Map) (ground, bool) {
	if m.IsTown || len(m.MobSpawns) < 4 || m.ReturnMapId <= 0 || m.ReturnMapId == noReturnMap || m.FieldLimit != 0 {
		return ground{}, false
	}
	town, ok := w.supplier(uint32(m.ReturnMapId))
	if !ok {
		return ground{}, false
	}
	g := ground{mapID: m.ID, town: town, mobs: map[uint32]int{}}
	for _, sp := range m.MobSpawns {
		mob := w.wz.Monsters[sp.ID]
		if mob == nil {
			continue
		}
		g.mobs[sp.ID]++
		if mob.Boss || sp.MobTime > 0 {
			continue
		}
		g.spawns++
		g.level += float64(mob.Level)
	}
	if g.spawns < 4 {
		return ground{}, false
	}
	g.level /= float64(g.spawns)
	// A ground is there for a bot of any level: every gate is open.
	if !w.reachable(town, len(w.bars))[m.ID] {
		return ground{}, false
	}
	return g, true
}

// supplier is the town a player hunting the maps that return to map `home` buys from: home itself, or where home
// has no shop (Sleepywood keeps its one in the paid sauna) or is no town, the town fewest plain portals away that
// has one.
func (w *World) supplier(home uint32) (uint32, bool) {
	if len(w.shops[home]) > 0 {
		return home, true
	}
	seen := map[uint32]bool{home: true}
	queue := []uint32{home}
	for len(queue) > 0 {
		m := w.wz.Maps[queue[0]]
		queue = queue[1:]
		if m == nil {
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(m.Portals)) {
			next, ok := w.leads(m.Portals[id])
			if !ok || seen[next] {
				continue
			}
			if len(w.shops[next]) > 0 {
				return next, true
			}
			seen[next] = true
			queue = append(queue, next)
		}
	}
	return 0, false
}

// rideFrom is the taxi the bot can walk to from a map that drives toward map to: a taxi drives between the towns
// of its own land, so the walk from its stand must reach to as well. The taxi of the town the bot is in comes first.
func (w *World) rideFrom(from, to uint32, opened int) (taxi, bool) {
	reach := w.reachable(from, opened)
	serves := func(t taxi) bool { return reach[t.mapID] && w.reachable(t.mapID, opened)[to] }
	if t, ok := w.taxis[w.towns[from]]; ok && serves(t) {
		return t, true
	}
	for _, t := range w.taxis {
		if serves(t) {
			return t, true
		}
	}
	return taxi{}, false
}

// route is the first way out on the shortest walk of plain portals and the gates of the first `opened` levels from
// one map to another.
func (w *World) route(from, to uint32, opened int) (routeStep, bool) {
	if from == to {
		return routeStep{ok: true}, true
	}
	key := routeKey{from: from, to: to, opened: opened}
	w.mu.Lock()
	step, ok := w.routes[key]
	w.mu.Unlock()
	if ok {
		return step, step.ok
	}
	step = w.search(from, to, opened)
	w.mu.Lock()
	w.routes[key] = step
	w.mu.Unlock()
	return step, step.ok
}

// reachable is every map the plain portals and the gates of the first `opened` levels link to from one map, whether
// or not the walk inside each map reaches them: a cheap first cut that `route` and the walk time then settle.
func (w *World) reachable(from uint32, opened int) map[uint32]bool {
	key := reachKey{from: from, opened: opened}
	w.mu.Lock()
	seen, ok := w.reach[key]
	w.mu.Unlock()
	if ok {
		return seen
	}
	seen = map[uint32]bool{from: true}
	queue := []uint32{from}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, c := range w.exits(id, types.Point[int16]{}, opened) {
			if next := c.target(); !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	w.mu.Lock()
	w.reach[key] = seen
	w.mu.Unlock()
	return seen
}

// search finds the walk of fewest portals and gates of the first `opened` levels from map `from`, entered at its
// spawn point, to map `to`. It goes through
// a portal only where the client's walk reaches it from where the bot came into the map, as a drop or a jump quest
// can leave no way back up. Trying the walk across a map is slow, so the search takes every crossing not yet tried
// as open and tries only those on the path it finds; a closed one sends it to search again without it.
func (w *World) search(from, to uint32, opened int) routeStep {
	type place struct {
		mapID uint32
		at    types.Point[int16]
	}
	type visit struct {
		prev  place
		cross crossing
	}
	if w.wz.Maps[from] == nil {
		return routeStep{}
	}
	start := place{mapID: from, at: w.arrival(from, "sp")}
	for {
		seen := map[place]visit{start: {}}
		queue := []place{start}
		var path []crossing
		for len(queue) > 0 && path == nil {
			cur := queue[0]
			queue = queue[1:]
			for _, c := range w.exits(cur.mapID, cur.at, opened) {
				target := c.target()
				next := place{mapID: target, at: w.landing(c)}
				if _, done := seen[next]; done {
					continue
				}
				w.mu.Lock()
				known, tried := w.crossings[c]
				w.mu.Unlock()
				if tried && !known().ok {
					continue
				}
				seen[next] = visit{prev: cur, cross: c}
				if target != to {
					queue = append(queue, next)
					continue
				}
				for at := next; at != start; at = seen[at].prev {
					path = append(path, seen[at].cross)
				}
				slices.Reverse(path)
				break
			}
		}
		if path == nil {
			return routeStep{}
		}
		if !slices.ContainsFunc(path, func(c crossing) bool { return !w.cross(c).ok }) {
			return routeStep{portal: path[0].to.Name, npc: path[0].gate.npc, steps: len(path), path: path, ok: true}
		}
	}
}

// groundOn is the ground of map id, if it is one.
func (w *World) groundOn(id uint32) (ground, bool) {
	i := slices.IndexFunc(w.grounds, func(g ground) bool { return g.mapID == id })
	if i < 0 {
		return ground{}, false
	}
	return w.grounds[i], true
}

// passed is the maps the walk from map `from` to map `to` through the gates of the first `opened` levels enters
// before `to`.
func (w *World) passed(from, to uint32, opened int) []uint32 {
	step, ok := w.route(from, to, opened)
	if !ok || len(step.path) == 0 {
		return nil
	}
	maps := make([]uint32, 0, len(step.path)-1)
	for _, c := range step.path[:len(step.path)-1] {
		maps = append(maps, c.target())
	}
	return maps
}

// scrollTown is the town a return scroll takes the bot to from map `from`: the map's return map for a nearest-town
// scroll, else the town it names, which the server allows only on the land of `from` (the land the walk from that
// town links to). In that town or one of its buildings the scroll takes the bot nowhere it is not already.
func (w *World) scrollTown(item, from uint32) (uint32, bool) {
	consume, ok := w.wz.Items[item].(*wz.Consume)
	m := w.wz.Maps[from]
	if !ok || consume.MoveTo <= 0 || m == nil {
		return 0, false
	}
	town := uint32(consume.MoveTo)
	if consume.MoveTo == wz.ConsumeMoveToReturnMap {
		town = uint32(m.ReturnMapId)
	} else if !w.reachable(town, 0)[from] {
		return 0, false
	}
	if town == from || w.towns[from] == town || w.wz.Maps[town] == nil {
		return 0, false
	}
	return town, true
}

// leads is the map a portal takes a walking bot to, unless it runs a script or goes nowhere.
func (w *World) leads(p wz.Portal) (uint32, bool) {
	if p.ScriptName != "" || p.TargetMapId < 0 || p.TargetMapId == noReturnMap || p.Name == "" {
		return 0, false
	}
	target := uint32(p.TargetMapId)
	return target, w.wz.Maps[target] != nil
}

// walkTime is how long the bot takes from a point of map `from` to map `to` by the walk route finds: the client's
// walk across each map, faster by the bot's speed, and the warp at each portal. A map the walk cannot cross on the
// way leaves no walk, as the bot's move fails there too.
func (w *World) walkTime(b *bot.Bot, from uint32, start types.Point[int16], to uint32) (time.Duration, bool) {
	step, ok := w.route(from, to, w.opened(int(b.Level)))
	if !ok {
		return 0, false
	}
	var spent, talks time.Duration
	pos := start
	for _, c := range step.path {
		c.from = pos
		walked := w.cross(c)
		if !walked.ok {
			return 0, false
		}
		spent += walked.time
		if c.gate.npc != 0 {
			talks += gateTalk
		}
		pos = w.landing(c)
	}
	speed, _ := b.MoveStats()
	return spent*100/time.Duration(speed) + talks + warpTime*time.Duration(len(step.path)), true
}

// cross is how the client walks across a map at the base speed, tried once for all the bots that ask.
func (w *World) cross(c crossing) walk {
	w.mu.Lock()
	known, ok := w.crossings[c]
	if !ok {
		known = sync.OnceValue(func() walk {
			var result walk
			if c.gate.npc != 0 {
				result.time, result.ok = bot.WalkTimeTo(w.wz, c.mapID, c.from, c.gate.at)
			} else {
				result.time, result.ok = bot.WalkTime(w.wz, c.mapID, c.from, c.to)
			}
			return result
		})
		w.crossings[c] = known
	}
	w.mu.Unlock()
	return known()
}

// arrival is where a portal into a map leaves the bot: the first portal of the target name, as several may share it,
// or the spot a warp with no such portal leaves it on.
func (w *World) arrival(mapID uint32, target string) types.Point[int16] {
	m := w.wz.Maps[mapID]
	if m == nil {
		return types.Point[int16]{}
	}
	for _, id := range slices.Sorted(maps.Keys(m.Portals)) {
		if m.Portals[id].Name == target {
			return m.Portals[id].Position
		}
	}
	return w.spot(mapID)
}

// zonePart is a piece of a map a party member hunts: the floors in it, the lanes under its mobs, between lo and hi.
type zonePart struct {
	lanes  map[*lane]bool
	lo, hi int16
}

// zone is the part of a map a party member hunts, nil for all of it.
type zone []zonePart

// holds reports whether pos on map m lies in the zone: over one of its floors, between its ends.
func (z zone) holds(m *wz.Map, pos types.Point[int16]) bool {
	if z == nil {
		return true
	}
	l := lanes.find(m, pos)
	return slices.ContainsFunc(z, func(p zonePart) bool { return p.lanes[l] && pos.X >= p.lo && pos.X <= p.hi })
}

// floorGap is how far apart two lanes may lie, up or down and across, and still be one floor that one hunter keeps
// to: a step or a jump between them.
const floorGap = 100

// pieces are the parts of a map that n party members hunt, one each, nil for a map one hunts whole. The map comes
// apart by its floors, as a party spreads over a tiered ground (Blue Wyvern nest's three tiers, one member each) where
// one hunter would ride the ropes from tier to tier: each member keeps its floors and hunts them as flat ground. A
// floor past a member's even share of the spawn points is cut across, more members than parts cut the floors that
// hold the most spawn points a part further, and the parts go from top to bottom in runs that hold about as many.
func (w *World) pieces(mapID uint32, n int) []zone {
	m := w.wz.Maps[mapID]
	if m == nil || n <= 1 {
		return nil
	}

	type floor struct {
		lanes  map[*lane]bool
		xs     []int16
		y      float64
		lo, hi float64
	}
	var floors []*floor
	of := make(map[*lane]*floor)
	for _, sp := range m.MobSpawns {
		l := lanes.find(m, sp.Position)
		if l == nil {
			continue
		}
		f, ok := of[l]
		if !ok {
			f = &floor{lanes: map[*lane]bool{l: true}, lo: l.left, hi: l.right}
			of[l] = f
			floors = append(floors, f)
		}
		f.xs = append(f.xs, sp.Position.X)
		f.y += float64(sp.Position.Y)
	}
	if len(floors) == 0 {
		return nil
	}
	for _, f := range floors {
		f.y /= float64(len(f.xs))
	}
	// Lanes a step apart are one floor.
	for joined := true; joined; {
		joined = false
		for a := 0; a < len(floors) && !joined; a++ {
			for b := a + 1; b < len(floors) && !joined; b++ {
				p, q := floors[a], floors[b]
				if math.Abs(p.y-q.y) > floorGap || q.lo-p.hi > floorGap || p.lo-q.hi > floorGap {
					continue
				}
				p.y = (p.y*float64(len(p.xs)) + q.y*float64(len(q.xs))) / float64(len(p.xs)+len(q.xs))
				p.xs = append(p.xs, q.xs...)
				p.lo, p.hi = math.Min(p.lo, q.lo), math.Max(p.hi, q.hi)
				maps.Copy(p.lanes, q.lanes)
				floors = slices.Delete(floors, b, b+1)
				joined = true
			}
		}
	}
	slices.SortFunc(floors, func(p, q *floor) int { return cmp.Or(cmp.Compare(p.y, q.y), cmp.Compare(p.lo, q.lo)) })

	// How many parts each floor is cut across into. A floor that holds more than a member's even share is cut into
	// parts of about that share, so no member is left with a whole crowded floor while the others wait on small ones.
	// Members past the parts then go one at a time to the floor with the most spawn points a part.
	share := make([]int, len(floors))
	total := 0
	for _, f := range floors {
		total += len(f.xs)
	}
	even := (total + n - 1) / n
	parts := 0
	for k, f := range floors {
		share[k] = (len(f.xs) + even - 1) / even
		parts += share[k]
	}
	for range n - parts {
		best := 0
		for k, f := range floors {
			if len(f.xs)*share[best] > len(floors[best].xs)*share[k] {
				best = k
			}
		}
		share[best]++
	}

	// The parts from top to bottom, each floor's from left to right, with the spawn points each holds.
	type unit struct {
		part   zonePart
		spawns int
	}
	var units []unit
	for k, f := range floors {
		xs := slices.Sorted(slices.Values(f.xs))
		for part := range share[k] {
			from, to := len(xs)*part/share[k], len(xs)*(part+1)/share[k]
			lo, hi := int16(-32768), int16(32767)
			if part > 0 {
				lo = (xs[from-1] + xs[from]) / 2
			}
			if part < share[k]-1 {
				hi = (xs[to-1] + xs[to]) / 2
			}
			units = append(units, unit{part: zonePart{lanes: f.lanes, lo: lo, hi: hi}, spawns: to - from})
		}
	}

	// Each member takes a run of parts, the runs cut where the most any member holds is least: most[g][k] is the
	// least that the most of g members holds, the first k parts cut among them, and cut[g][k] where the last of them
	// starts.
	U := len(units)
	sum := make([]int, U+1)
	for k, u := range units {
		sum[k+1] = sum[k] + u.spawns
	}
	most := make([][]int, n+1)
	cut := make([][]int, n+1)
	for g := range most {
		most[g] = make([]int, U+1)
		cut[g] = make([]int, U+1)
		for k := range most[g] {
			most[g][k] = math.MaxInt
		}
	}
	most[0][0] = 0
	for g := 1; g <= n; g++ {
		for k := g; k <= U; k++ {
			for j := g - 1; j < k; j++ {
				if most[g-1][j] == math.MaxInt {
					continue
				}
				if v := max(most[g-1][j], sum[k]-sum[j]); v < most[g][k] {
					most[g][k], cut[g][k] = v, j
				}
			}
		}
	}
	pieces := make([]zone, 0, n)
	for end, g := U, n; g > 0; g-- {
		from := cut[g][end]
		var parts zone
		for _, u := range units[from:end] {
			parts = append(parts, u.part)
		}
		pieces = append(pieces, parts)
		end = from
	}
	return pieces
}

// spot is where a warp into a map with no portal named leaves the bot, as a return scroll does: portal 0.
func (w *World) spot(mapID uint32) types.Point[int16] {
	m := w.wz.Maps[mapID]
	if m == nil {
		return types.Point[int16]{}
	}
	return m.Portals[0].Position
}
