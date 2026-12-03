package load

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
	"github.com/robfig/cron/v3"
)

// Maps whose return map is this have none.
const noReturnMap = 999999999

// ground is a map the brain may hunt on, summed up from its WZ spawns.
type ground struct {
	mapID    uint32
	town     uint32
	level    float64
	minLevel int
	maxLevel int
	spawns   int
	undead   float64
	touch    int
	accuracy int
	exp      float64
	hp       float64
	weak     map[string]float64
	immune   map[string]float64
	decHP    int
	mobs     map[uint32]int
}

// How long a warp through a portal takes, from the request to standing in the next map.
const warpTime = 500 * time.Millisecond

// Shops in buildings this many portals from a town count as the town's shops.
const townReach = 2

// shop is an NPC shop of a town, the map it stands in, and what it sells at which price.
type shop struct {
	npc   uint32
	mapID uint32
	items map[uint32]int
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

// fareRow is a row of a taxi script's routes: { map, fare, beginner fare }.
var fareRow = regexp.MustCompile(`\{\s*(\d+),\s*(\d+),\s*(\d+)\s*\}`)

// World is what every bot knows of the game before playing: hunting grounds, towns and their shops, the lowest price
// a shop sells each item for, return scrolls, ship timetables, and the portal ways between maps. It is built once
// from WZ and the scripts and only read afterwards.
type World struct {
	wz      *wz.Resources
	grounds []ground
	shops   map[uint32][]shop
	prices  map[uint32]int
	taxis   map[uint32]taxi
	lines   map[string]timetable
	npcs    map[uint32]uint32
	towns   map[uint32]uint32

	mu        sync.Mutex
	routes    map[[2]uint32]routeStep
	reach     map[uint32]map[uint32]bool
	crossings map[crossing]walk
}

// crossing is a walk across one map from a point into one of its portals.
type crossing struct {
	mapID uint32
	from  types.Point[int16]
	to    wz.Portal
}

// walk is how long a crossing takes, and whether the client's walk gets there at all.
type walk struct {
	time time.Duration
	ok   bool
}

type routeStep struct {
	portal string
	steps  int
	path   []wz.Portal
	ok     bool
}

func NewWorld(resources *wz.Resources, scripts string) *World {
	w := &World{wz: resources, shops: make(map[uint32][]shop), prices: make(map[uint32]int), taxis: make(map[uint32]taxi), lines: make(map[string]timetable), npcs: make(map[uint32]uint32), towns: make(map[uint32]uint32), routes: make(map[[2]uint32]routeStep), reach: make(map[uint32]map[uint32]bool), crossings: make(map[crossing]walk)}
	for _, m := range resources.Maps {
		for _, sp := range m.NpcSpawns {
			if at, ok := w.npcs[sp.ID]; !ok || m.ID < at {
				w.npcs[sp.ID] = m.ID
			}
		}
	}
	// WZ marks the buildings of a town as towns too; a town is the one its own return scroll leads to.
	for _, m := range resources.Maps {
		if m.IsTown && uint32(m.ReturnMapId) == m.ID {
			w.collectShops(m.ID)
		}
	}
	// A town's taxi is the driver standing in it whose list shows other towns; its script builds the list from rows of
	// { map, fare, beginner fare }. The name does not tell: Lith Harbor's driver has none of a taxi, and the deluxe
	// taxis of Lith Harbor and Ellinia drive only to the Ant Tunnel.
	for _, m := range resources.Maps {
		if !m.IsTown || uint32(m.ReturnMapId) != m.ID {
			continue
		}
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
				if town := resources.Maps[uint32(to)]; town != nil && town.IsTown && uint32(town.ReturnMapId) == town.ID && town.ID != m.ID {
					fares[town.ID] = [2]int{full, beginner}
				}
			}
			if len(fares) > 0 {
				w.taxis[m.ID] = taxi{npc: sp.ID, mapID: m.ID, fares: fares}
				break
			}
		}
	}
	// A ship line is a state machine script that keeps its own timetable; the server runs its cron on local time.
	files, _ := filepath.Glob(filepath.Join(scripts, "state_machine", "*.lua"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text := string(data)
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
	for _, m := range resources.Maps {
		if g, ok := w.summarize(m); ok {
			w.grounds = append(w.grounds, g)
		}
	}
	slices.SortFunc(w.grounds, func(p, q ground) int { return int(p.level*100) - int(q.level*100) })
	return w
}

// collectShops finds the shops of a town: in the town and in the buildings a few portals from it, leaving out the
// buildings WZ gives to another town.
func (w *World) collectShops(town uint32) {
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
			s := w.wz.Shops[sp.ID]
			if s == nil {
				continue
			}
			sh := shop{npc: s.NpcID, mapID: cur, items: make(map[uint32]int, len(s.Items))}
			for _, it := range s.Items {
				sh.items[it.ItemID] = it.Price
				if old, ok := w.prices[it.ItemID]; it.Price > 0 && (!ok || it.Price < old) {
					w.prices[it.ItemID] = it.Price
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
			if _, seen := depth[next]; seen || nm == nil || len(nm.MobSpawns) > 0 || (nm.IsTown && nm.ReturnMapId != noReturnMap && uint32(nm.ReturnMapId) != town) {
				continue
			}
			depth[next] = depth[cur] + 1
			queue = append(queue, next)
		}
	}
}

// summarize sums up a map's spawns into a hunting ground; a town, a boss map, a map with no way back to a town
// with a shop, or one the bot cannot walk to from that town is no ground.
func (w *World) summarize(m *wz.Map) (ground, bool) {
	if m.IsTown || len(m.MobSpawns) < 4 || m.ReturnMapId <= 0 || m.ReturnMapId == noReturnMap || m.FieldLimit != 0 {
		return ground{}, false
	}
	town := uint32(m.ReturnMapId)
	if len(w.shops[town]) == 0 {
		return ground{}, false
	}
	g := ground{mapID: m.ID, town: town, minLevel: 999, weak: map[string]float64{}, immune: map[string]float64{}, decHP: m.DecHP, mobs: map[uint32]int{}}
	for _, sp := range m.MobSpawns {
		mob := w.wz.Monsters[sp.ID]
		if mob == nil || mob.Boss || sp.MobTime > 0 {
			continue
		}
		g.spawns++
		g.mobs[sp.ID]++
		g.level += float64(mob.Level)
		g.minLevel, g.maxLevel = min(g.minLevel, int(mob.Level)), max(g.maxLevel, int(mob.Level))
		g.exp += float64(mob.EXP)
		g.hp += float64(mob.MaxHP)
		g.touch = max(g.touch, mob.PADamage)
		g.accuracy = max(g.accuracy, mob.ACC)
		if mob.Undead {
			g.undead++
		}
		for elem, kind := range mob.ElemResist {
			switch kind {
			case 3:
				g.weak[elem]++
			case 1, 2:
				g.immune[elem]++
			}
		}
	}
	if g.spawns < 4 {
		return ground{}, false
	}
	n := float64(g.spawns)
	g.level, g.exp, g.hp, g.undead = g.level/n, g.exp/n, g.hp/n, g.undead/n
	for elem := range g.weak {
		g.weak[elem] /= n
	}
	for elem := range g.immune {
		g.immune[elem] /= n
	}
	if !w.reachable(town)[m.ID] {
		return ground{}, false
	}
	return g, true
}

// rideFrom is the taxi the bot can walk to from a map that drives toward map to: a taxi drives between the towns
// of its own land, so the walk from its stand must reach to as well. The taxi of the town the bot is in comes first.
func (w *World) rideFrom(from, to uint32) (taxi, bool) {
	reach := w.reachable(from)
	serves := func(t taxi) bool { return reach[t.mapID] && w.reachable(t.mapID)[to] }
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

// route is the next portal on the shortest walk of plain portals from one map to another.
func (w *World) route(from, to uint32) (routeStep, bool) {
	if from == to {
		return routeStep{ok: true}, true
	}
	key := [2]uint32{from, to}
	w.mu.Lock()
	step, ok := w.routes[key]
	w.mu.Unlock()
	if ok {
		return step, step.ok
	}
	step = w.search(from, to)
	w.mu.Lock()
	w.routes[key] = step
	w.mu.Unlock()
	return step, step.ok
}

// reachable is every map the plain portals link to from one map, whether or not the walk inside each map reaches
// them: a cheap first cut that `route` and the walk time then settle.
func (w *World) reachable(from uint32) map[uint32]bool {
	w.mu.Lock()
	seen, ok := w.reach[from]
	w.mu.Unlock()
	if ok {
		return seen
	}
	seen = map[uint32]bool{from: true}
	queue := []uint32{from}
	for len(queue) > 0 {
		m := w.wz.Maps[queue[0]]
		queue = queue[1:]
		if m == nil {
			continue
		}
		for _, p := range m.Portals {
			next, ok := w.leads(p)
			if ok && !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	w.mu.Lock()
	w.reach[from] = seen
	w.mu.Unlock()
	return seen
}

// search finds the walk of fewest portals from map `from`, entered at its spawn point, to map `to`. It goes through
// a portal only where the client's walk reaches it from where the bot came into the map, as a drop or a jump quest
// can leave no way back up. Trying the walk across a map is slow, so the search takes every crossing not yet tried
// as open and tries only those on the path it finds; a closed one sends it to search again without it.
func (w *World) search(from, to uint32) routeStep {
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
			for _, p := range w.wz.Maps[cur.mapID].Portals {
				target, ok := w.leads(p)
				if !ok {
					continue
				}
				next := place{mapID: target, at: w.arrival(target, p.Target)}
				c := crossing{mapID: cur.mapID, from: cur.at, to: p}
				if _, done := seen[next]; done {
					continue
				}
				w.mu.Lock()
				known, tried := w.crossings[c]
				w.mu.Unlock()
				if tried && !known.ok {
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
			portals := make([]wz.Portal, len(path))
			for i, c := range path {
				portals[i] = c.to
			}
			return routeStep{portal: portals[0].Name, steps: len(portals), path: portals, ok: true}
		}
	}
}

// scrollTown is the town a return scroll takes the bot to from map `from`: the map's return map for a nearest-town
// scroll, else the town it names, which the server allows only on the land of `from` (the land the walk from that
// town links to).
func (w *World) scrollTown(item, from uint32) (uint32, bool) {
	consume, ok := w.wz.Items[item].(*wz.Consume)
	m := w.wz.Maps[from]
	if !ok || consume.MoveTo <= 0 || m == nil {
		return 0, false
	}
	town := uint32(consume.MoveTo)
	if consume.MoveTo == wz.ConsumeMoveToReturnMap {
		town = uint32(m.ReturnMapId)
	} else if !w.reachable(town)[from] {
		return 0, false
	}
	if town == from || w.wz.Maps[town] == nil {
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
	step, ok := w.route(from, to)
	if !ok {
		return 0, false
	}
	var spent time.Duration
	at, pos := from, start
	for _, p := range step.path {
		c := w.cross(crossing{mapID: at, from: pos, to: p})
		if !c.ok {
			return 0, false
		}
		spent += c.time
		at = uint32(p.TargetMapId)
		pos = w.arrival(at, p.Target)
	}
	speed, _ := b.MoveStats()
	return spent*100/time.Duration(speed) + warpTime*time.Duration(len(step.path)), true
}

// cross is how the client walks across a map at the base speed.
func (w *World) cross(c crossing) walk {
	w.mu.Lock()
	known, ok := w.crossings[c]
	w.mu.Unlock()
	if ok {
		return known
	}
	var result walk
	result.time, result.ok = bot.WalkTime(w.wz, c.mapID, c.from, c.to)
	w.mu.Lock()
	w.crossings[c] = result
	w.mu.Unlock()
	return result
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

// zone is the x range of the i-th of n parts of a map, each part holding about as many spawn points.
func (w *World) zone(mapID uint32, i, n int) (int16, int16) {
	m := w.wz.Maps[mapID]
	if m == nil || n <= 1 {
		return -32768, 32767
	}
	var xs []int16
	for _, sp := range m.MobSpawns {
		xs = append(xs, sp.Position.X)
	}
	if len(xs) < n {
		return -32768, 32767
	}
	slices.Sort(xs)
	lo, hi := int16(-32768), int16(32767)
	if i > 0 {
		lo = (xs[len(xs)*i/n-1] + xs[len(xs)*i/n]) / 2
	}
	if i < n-1 {
		hi = (xs[len(xs)*(i+1)/n-1] + xs[len(xs)*(i+1)/n]) / 2
	}
	return lo, hi
}

// spot is where a warp into a map with no portal named leaves the bot, as a return scroll does: portal 0.
func (w *World) spot(mapID uint32) types.Point[int16] {
	m := w.wz.Maps[mapID]
	if m == nil {
		return types.Point[int16]{}
	}
	return m.Portals[0].Position
}
