package bot

import (
	"cmp"
	"maps"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

// Map.wz/Physics.img as the client reads it, with its default shoe (mass 100, every other factor 1) at 100% speed
// and jump. The jump, rope, and climb factors are literals of the client's movement code.
const (
	walkForce        = 140000.0
	WalkSpeed        = 125.0
	walkDrag         = 80000.0
	floatDrag2       = 10000.0
	floatCoefficient = 0.01
	gravityAcc       = 2000.0
	fallSpeed        = 670.0
	jumpSpeed        = 555.0
	shoeMass         = 100.0
	jumpBoost        = 0.8
	jumpDownSpeed    = -0.35355339 * jumpSpeed
	ropeJumpSpeed    = 0.5 * jumpSpeed
	ropeJumpBoost    = 1.3 * WalkSpeed
	climbStep        = 3.0
	floatDrag1       = 100000.0
	maxFriction      = 2.0
	minFriction      = 0.05
	conveyorAgainst  = 0.2
	swimForce        = 120000.0
	swimSpeed        = 140.0
	swimSpeedDec     = 0.9
	swimJump         = 0.7
	swimStroke       = 5.0
	swimHover        = 0.3
	swimDive         = 1.5
)

// HitPush is how hard a hit that lands pushes the character away from the mob, and up by as much
// (UserLocal_SetDamaged 0x7ADF5D).
const HitPush = 270.0

const (
	MoveTick  = 30
	moveFlush = 500
	climbRate = climbStep * 1000 / MoveTick

	moveLimit    = 300000
	trialTime    = 15000
	chainSegment = 120.0
	ropeSegment  = 90.0

	attrNormal    = 0
	attrTeleport  = 4
	attrFlashJump = 6
	attrJumpDown  = 15
	teleportDrop  = 80.0
	teleportGap   = 300

	portalReachX = 20.0
	portalReachY = 50.0
	touchReach   = 50.0
	portalLift   = 10.0

	runUp       = 40.0
	leapDrop    = 200.0
	ropeDrop    = 600.0
	takeoffStep = 4.0
	plainLeaps  = 3

	ropeReach = 10.0
	edgeInset = stopSlack + 1
	stopSlack = 2.0
)

type moveKind uint8

const (
	moveWalkOff moveKind = iota
	moveRunJump
	moveJump
	moveJumpDown
	moveGrab
	moveRopeTop
	moveRopeBottom
	moveRopeJump
	movePortal
	moveFlashJump
	moveTeleport
	moveBoard
	moveAlight
)

type moveAction struct {
	kind    moveKind
	x, y    float64
	takeoff float64
	dir     int
	turn    int
	rope    wz.LadderRope
	catch   bool
	rise    bool
	portal  innerPortal
}

type innerPortal struct {
	name     string
	from, to types.Point[int16]
}

type moveEdge struct {
	act     moveAction
	to      int
	at      float64
	cost    float64
	fragile bool
	flight  func() []flightPoint
}

type flightPoint struct {
	at   types.Point[int16]
	time float64
	knockCost
}

type knockCost struct {
	loss   float64
	lost   bool
	flight float64
}

func (c knockCost) durations() (back, flight time.Duration, ok bool) {
	return time.Duration(c.loss * float64(time.Millisecond)), time.Duration(c.flight * float64(time.Millisecond)), !c.lost
}

type knockSides [2]knockCost

func (s knockSides) side(left bool) knockCost {
	if left {
		return s[0]
	}
	return s[1]
}

func (s knockSides) worse() knockCost {
	return knockCost{loss: max(s[0].loss, s[1].loss), lost: s[0].lost || s[1].lost, flight: max(s[0].flight, s[1].flight)}
}

func (c knockCost) and(o knockCost) knockCost {
	return knockCost{loss: c.loss + o.loss, lost: c.lost || o.lost, flight: c.flight + o.flight}
}

type gauntlet struct {
	strikes, loss float64
	lost          bool
}

func (g *gauntlet) pass(fire Fire, p types.Point[int16], after, ms float64, c knockCost) {
	if !c.lost && c.loss == 0 {
		return
	}
	g.add(fire(p, after).Rate*ms, c)
}

func (g *gauntlet) grab(fire Fire, p types.Point[int16], after float64, c knockCost) {
	if !c.lost && c.loss == 0 {
		return
	}
	g.add(fire(p, after).Aloft, c)
}

func (g *gauntlet) add(strikes float64, c knockCost) {
	if strikes == 0 {
		return
	}
	g.strikes += strikes
	g.loss += strikes * c.loss
	g.lost = g.lost || c.lost
}

const hopeless = 3600 * 1000

func (g gauntlet) cost() knockCost {
	if g.strikes == 0 {
		return knockCost{}
	}
	return knockCost{loss: min(math.Expm1(g.strikes)*g.loss/g.strikes, hopeless), lost: g.lost}
}

type routeNode struct {
	chain  int
	rope   wz.LadderRope
	lo, hi float64
	exit   *wz.Portal
}

type footholdChain struct {
	footholds   []wz.Foothold
	left, right float64
	top, bottom float64
	heights     []int16
}

type leap struct {
	run       bool
	dir, turn int
	flight    []leapPoint
	apex      int
}

type leapPoint struct{ x, y float64 }

func (l leap) falls(y float64) int {
	lo, hi := l.apex+1, len(l.flight)
	for lo < hi {
		if mid := (lo + hi) / 2; l.flight[mid].y < y {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

var routeMaps = &routeCache{maps: make(map[routeKey]weak.Pointer[routeMap])}

type routeCache struct {
	mu   sync.Mutex
	maps map[routeKey]weak.Pointer[routeMap]
}

type routeKey struct {
	mapID               uint32
	speed, jump         int
	flash               uint32
	flashLevel          int
	teleport            uint32
	teleportLevel       int
	teleportRange       int
	rideSpeed, rideJump int
}

func (c *routeCache) find(key routeKey, m *wz.Map) *routeMap {
	g := c.hold(key)
	g.built.Do(func() { g.build(m) })
	return g
}

func (c *routeCache) hold(key routeKey) *routeMap {
	c.mu.Lock()
	defer c.mu.Unlock()
	if g := c.maps[key].Value(); g != nil {
		return g
	}
	g := &routeMap{key: key}
	c.maps[key] = weak.Make(g)
	runtime.AddCleanup(g, c.forget, key)
	return g
}

func (c *routeCache) forget(key routeKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maps[key].Value() == nil {
		delete(c.maps, key)
	}
}

var travels = &travelCache{rows: make(map[rowKey]map[types.Point[int16]]travelTime), falls: make(map[fallKey]knockSides)}

type travelCache struct {
	mu    sync.Mutex
	rows  map[rowKey]map[types.Point[int16]]travelTime
	falls map[fallKey]knockSides
}

type rowKey struct {
	route routeKey
	from  types.Point[int16]
}

type travelTime struct {
	time time.Duration
	ok   bool
}

type fallKey struct {
	route routeKey
	at    types.Point[int16]
}

type routeMap struct {
	built                 sync.Once
	key                   routeKey
	foot                  *routeMap
	tree                  *types.QuadTreeNode[int16, wz.Foothold]
	footholds             map[int16]wz.Foothold
	ropes                 []wz.LadderRope
	portals               []innerPortal
	exits                 []wz.Portal
	exitNodes             map[uint8]int
	fs                    float64
	speed                 float64
	jump                  float64
	swim                  bool
	flash                 uint32
	flashLevel            int
	flashX, flashY        float64
	flashReach, flashTime float64
	teleport              uint32
	teleportLevel         int
	teleportRange         float64
	zmass                 int16
	mbr                   types.Rect[int]
	chains                []footholdChain
	chainOf               map[int16]int
	nodes                 []routeNode
	chainNodes            [][]int
	ropeNodes             map[int16][]int
	links                 []moveEdges
	leaps, catches        []leap
	falls                 memo[types.Point[int16], knockSides]
	waterCuts             memo[int, bool]
}

type memo[K comparable, V any] struct {
	slots []atomic.Pointer[memoEntry[K, V]]
}

type memoEntry[K comparable, V any] struct {
	key   K
	value V
	next  *memoEntry[K, V]
}

func (m *memo[K, V]) find(slot int, key K) (V, bool) {
	for e := m.slots[slot%len(m.slots)].Load(); e != nil; e = e.next {
		if e.key == key {
			return e.value, true
		}
	}
	var none V
	return none, false
}

func (m *memo[K, V]) keep(slot int, key K, value V) {
	at := &m.slots[slot%len(m.slots)]
	e := &memoEntry[K, V]{key: key, value: value}
	for {
		e.next = at.Load()
		if at.CompareAndSwap(e.next, e) {
			return
		}
	}
}

const (
	fallSlots  = 1 << 12
	waterSlots = 1 << 16
)

type moveEdges struct {
	found sync.Once
	edges []moveEdge
}

func (g *routeMap) build(m *wz.Map) {
	key := g.key
	g.fs, g.speed, g.jump = 1, float64(key.speed)/100, float64(key.jump)/100
	if key.rideSpeed != 0 {
		g.speed, g.jump = float64(key.rideSpeed)/100, float64(key.rideJump)/100
		foot := key
		foot.rideSpeed, foot.rideJump = 0, 0
		g.foot = routeMaps.find(foot, m)
		key.flash, key.teleport = 0, 0
	}
	g.footholds, g.chainOf = make(map[int16]wz.Foothold), make(map[int16]int)
	g.exitNodes = make(map[uint8]int)
	g.ropeNodes = make(map[int16][]int)
	g.falls.slots = make([]atomic.Pointer[memoEntry[types.Point[int16], knockSides]], fallSlots)
	if key.flash != 0 {
		g.flash, g.flashLevel = key.flash, key.flashLevel
		g.flashX, g.flashY = float64(350+40*(key.flashLevel/4)), float64(-250-20*(key.flashLevel/4))
	}
	g.teleport, g.teleportLevel, g.teleportRange = key.teleport, key.teleportLevel, float64(key.teleportRange)
	id := key.mapID
	if m == nil || m.Footholds == nil {
		return
	}
	g.swim = m.Swim
	if m.FS > 0 {
		g.fs = m.FS
	}
	g.leaps = g.flights(0)
	g.catches = g.leaps
	g.flashReach, g.flashTime = g.flashHop()
	if g.swim {
		g.waterCuts.slots = make([]atomic.Pointer[memoEntry[int, bool]], waterSlots)
		g.catches = g.flights(-1)
	}
	g.tree, g.ropes = m.Footholds, m.LadderRopes
	for _, at := range slices.Sorted(maps.Keys(m.Portals)) {
		from := m.Portals[at]
		if from.Leaves(id) {
			g.exits = append(g.exits, from)
		}
		if from.TargetMapId != int32(id) || from.ScriptName != "" {
			continue
		}
		for _, to := range m.Portals {
			if to.Name == from.Target && to.ID != from.ID {
				g.portals = append(g.portals, innerPortal{name: from.Name, from: from.Position, to: to.Position})
				break
			}
		}
	}
	var all []wz.Foothold
	m.Footholds.QueryRange(m.Footholds.Bounds, &all)
	g.zmass = math.MaxInt16
	// The client bounds the map 30 px inside the ends of its footholds, 300 px over the highest and 10 under the
	// lowest, then within its VR where the map gives one (sub_86B860 0x86C0E4, 0x86C49C).
	g.mbr = types.Rect[int]{Left: math.MaxInt, Top: math.MaxInt, Right: math.MinInt, Bottom: math.MinInt}
	for _, fh := range all {
		g.footholds[fh.ID] = fh
		g.zmass = min(g.zmass, fh.ZMass)
		g.mbr.Left, g.mbr.Right = min(g.mbr.Left, int(min(fh.X1, fh.X2))+30), max(g.mbr.Right, int(max(fh.X1, fh.X2))-30)
		g.mbr.Top, g.mbr.Bottom = min(g.mbr.Top, int(min(fh.Y1, fh.Y2))-300), max(g.mbr.Bottom, int(max(fh.Y1, fh.Y2))+10)
	}
	if m.VRLeft != 0 {
		g.mbr.Left = max(g.mbr.Left, m.VRLeft+20)
	}
	if m.VRRight != 0 {
		g.mbr.Right = min(g.mbr.Right, m.VRRight-20)
	}
	if m.VRTop != 0 {
		g.mbr.Top = max(g.mbr.Top, m.VRTop+65)
	}
	if m.VRBottom != 0 {
		g.mbr.Bottom = min(g.mbr.Bottom, m.VRBottom)
	}
	for _, id := range slices.Sorted(maps.Keys(g.footholds)) {
		if fh := g.footholds[id]; fh.Wall || fh.X1 >= fh.X2 {
			continue
		}
		if _, ok := g.chainOf[id]; ok {
			continue
		}
		c := footholdChain{left: math.Inf(1), right: math.Inf(-1), top: math.Inf(1), bottom: math.Inf(-1)}
		for _, at := range slices.Sorted(maps.Keys(g.chain(id))) {
			g.chainOf[at] = len(g.chains)
			c.footholds = append(c.footholds, g.footholds[at])
			c.left, c.right = min(c.left, float64(g.footholds[at].X1)), max(c.right, float64(g.footholds[at].X2))
			c.top, c.bottom = min(c.top, float64(min(g.footholds[at].Y1, g.footholds[at].Y2))), max(c.bottom, float64(max(g.footholds[at].Y1, g.footholds[at].Y2)))
		}
		c.heights = make([]int16, int(c.right-c.left)+1)
		for _, fh := range slices.Backward(c.footholds) {
			for x := int(fh.X1); x <= int(fh.X2); x++ {
				c.heights[x-int(c.left)] = fh.SurfaceY(int16(x))
			}
		}
		g.chains = append(g.chains, c)
	}

	g.chainNodes = make([][]int, len(g.chains))
	for c, span := range g.chains {
		n := max(1, int(math.Ceil((span.right-span.left)/chainSegment)))
		width := (span.right - span.left) / float64(n)
		for i := range n {
			g.chainNodes[c] = append(g.chainNodes[c], len(g.nodes))
			g.nodes = append(g.nodes, routeNode{chain: c, lo: span.left + float64(i)*width, hi: span.left + float64(i+1)*width})
		}
	}
	for _, rope := range g.ropes {
		n := max(1, int(math.Ceil(float64(rope.Y2-rope.Y1)/ropeSegment)))
		height := float64(rope.Y2-rope.Y1) / float64(n)
		for i := range n {
			g.ropeNodes[rope.ID] = append(g.ropeNodes[rope.ID], len(g.nodes))
			g.nodes = append(g.nodes, routeNode{chain: -1, rope: rope, lo: float64(rope.Y1) + float64(i)*height, hi: float64(rope.Y1) + float64(i+1)*height})
		}
	}
	for i, p := range g.exits {
		g.exitNodes[p.ID] = len(g.nodes)
		g.nodes = append(g.nodes, routeNode{chain: -1, rope: wz.LadderRope{X: p.Position.X, Y1: p.Position.Y, Y2: p.Position.Y}, exit: &g.exits[i]})
	}
	g.links = make([]moveEdges, len(g.nodes))
}

func (g *routeMap) flashHop() (float64, float64) {
	if g.flash == 0 || g.swim {
		return 0, 0
	}
	w := &walker{g: g, fh: 1, limit: trialTime}
	force, limit := g.walkPower()
	w.vx = min(limit, math.Sqrt(2*force/shoeMass*runUp))
	if !w.flashUp(1) {
		return 0, 0
	}
	for w.y < 0 {
		if !w.step(1, 0, false) {
			return 0, 0
		}
	}
	return w.x, float64(w.spent)
}

func (g *routeMap) flights(grab int) []leap {
	fly := func(l leap) (leap, float64) {
		w := &walker{g: g, fh: 1, limit: trialTime}
		if l.run {
			force, limit := g.walkPower()
			w.vx = min(limit, math.Sqrt(2*force/shoeMass*runUp))
		}
		l.flight = []leapPoint{{}}
		level := 0.0
		jump := moveAction{dir: l.dir, turn: l.turn}
		for tick, ok := 0, w.step(l.dir, grab, true); ok; tick, ok = tick+1, w.step(jump.steer(tick), grab, false) {
			l.flight = append(l.flight, leapPoint{x: w.x, y: w.y})
			if w.y <= 0 {
				level = w.x
			}
			if w.y < l.flight[l.apex].y {
				l.apex = len(l.flight) - 1
			}
			if w.y > ropeDrop {
				break
			}
		}
		return l, level
	}
	stand, last := fly(leap{dir: 1})
	run, _ := fly(leap{dir: 1, run: true})
	up, _ := fly(leap{})
	leaps := []leap{stand, run, up}
	for turn := 1; ; turn++ {
		l, level := fly(leap{dir: 1, turn: turn})
		if level <= 0 || level >= last {
			return leaps
		}
		leaps, last = append(leaps, l), level
	}
}

func (g *routeMap) leapEdges(n int) []moveEdge {
	floors, ropes := g.about(n)
	found := make(map[ground]bool)
	var links []moveEdge
	try := func(to ground, s stretch, catch bool) {
		half := (s.hi - s.lo) / 2
		for i := 0.0; !found[to]; i++ {
			off := min(i*takeoffStep, half)
			for _, x := range []float64{s.lo + half - off, s.lo + half + off} {
				act := moveAction{kind: moveJump, x: x, dir: s.dir, turn: s.turn, catch: catch}
				if s.run {
					act.kind, act.x, act.takeoff = moveRunJump, x-float64(s.dir)*runUp, x
				}
				if e, ok := g.try(n, act); ok {
					links = append(links, e)
					found[g.nodes[e.to].ground()] = true
				}
				if found[to] || off == 0 {
					break
				}
			}
			if off == half {
				return
			}
		}
	}
	for _, catch := range []bool{false, true} {
		leaps, goals, past := g.leaps, floors, []wz.LadderRope(nil)
		if catch {
			leaps, goals, past = g.catches, nil, ropes
			for _, rope := range ropes {
				goals = append(goals, ground{chain: -1, rope: rope.ID})
			}
			if g.swim {
				goals = append(goals, floors...)
			}
		}
		missing := func(to ground) bool { return to.chain != g.nodes[n].chain && !found[to] }
		for _, l := range leaps[:plainLeaps] {
			if !slices.ContainsFunc(goals, missing) {
				break
			}
			to := g.stretches(n, l, floors, past)
			for _, at := range goals {
				if s, ok := to[at]; ok {
					try(at, s, catch)
				}
			}
		}
		if !slices.ContainsFunc(goals, missing) {
			continue
		}
		longest := make(map[ground]stretch)
		for _, l := range leaps[plainLeaps:] {
			for at, s := range g.stretches(n, l, floors, past) {
				if old, ok := longest[at]; !ok || s.hi-s.lo > old.hi-old.lo {
					longest[at] = s
				}
			}
		}
		for _, at := range goals {
			if s, ok := longest[at]; ok {
				try(at, s, catch)
			}
		}
	}
	return links
}

type stretch struct {
	lo, hi float64
	run    bool
	dir    int
	turn   int
}

func (g *routeMap) stretches(n int, l leap, floors []ground, ropes []wz.LadderRope) map[ground]stretch {
	node := g.nodes[n]
	longest := make(map[ground]stretch)
	for _, dir := range []int{-1, 1} {
		if l.dir == 0 && dir > 0 {
			continue
		}
		lo, hi := g.inside(node.chain, node.lo), g.inside(node.chain, node.hi)
		if l.run {
			from, to := g.runs(node.chain, dir)
			lo, hi = max(lo, from), min(hi, to)
		}
		if lo > hi {
			continue
		}
		last, cur := ground{}, stretch{}
		steps := math.Ceil((hi - lo) / takeoffStep)
		for i := 0.0; i <= steps; i++ {
			x := lo + (hi-lo)*i/max(steps, 1)
			at, ok := g.meets(node.chain, x, l, float64(dir), floors, ropes)
			if !ok || at != last || i == 0 {
				last, cur = at, stretch{lo: x, run: l.run, dir: dir * l.dir, turn: l.turn}
			}
			cur.hi = x
			if old, known := longest[at]; ok && at.chain != node.chain && (!known || cur.hi-cur.lo > old.hi-old.lo) {
				longest[at] = cur
			}
		}
	}
	return longest
}

func (g *routeMap) runs(chain, dir int) (float64, float64) {
	span := &g.chains[chain]
	_, limit := g.walkPower()
	tick := limit * MoveTick / 1000
	if dir > 0 {
		return span.left + edgeInset + runUp, span.right - tick
	}
	return span.left + tick, span.right - edgeInset - runUp
}

func (g *routeMap) meets(chain int, x float64, l leap, dir float64, floors []ground, ropes []wz.LadderRope) (ground, bool) {
	start, ok := g.surface(chain, x)
	if !ok {
		return ground{}, false
	}
	var found ground
	first := math.Inf(1)
	for _, to := range floors {
		floor := &g.chains[to.chain]
		for i := l.falls(floor.top - start); i < len(l.flight) && float64(i) < first; i++ {
			p, q := l.flight[i-1], l.flight[i]
			if start+p.y > floor.bottom {
				break
			}
			x0, x1 := x+dir*p.x, x+dir*q.x
			if max(x0, x1) < floor.left || min(x0, x1) > floor.right {
				continue
			}
			above, _ := g.surface(to.chain, min(max(x0, floor.left), floor.right))
			below, _ := g.surface(to.chain, min(max(x1, floor.left), floor.right))
			if start+p.y > above || start+q.y < below {
				continue
			}
			u := 0.0
			if gap := above - start - p.y; gap > 0 {
				u = gap / (gap + start + q.y - below)
			}
			if at := x0 + u*(x1-x0); at >= floor.left && at <= floor.right && float64(i)+u < first {
				found, first = to, float64(i)+u
			}
		}
	}
	for _, rope := range ropes {
		for i := l.falls(float64(rope.Y1) - start); i < len(l.flight) && float64(i) < first; i++ {
			p, q := l.flight[i-1], l.flight[i]
			if start+p.y > float64(rope.Y2) {
				break
			}
			x0, x1 := x+dir*p.x, x+dir*q.x
			if min(x0, x1)-ropeReach <= float64(rope.X) && float64(rope.X) <= max(x0, x1)+ropeReach {
				found, first = ground{chain: -1, rope: rope.ID}, float64(i)
			}
		}
	}
	return found, !math.IsInf(first, 1)
}

func (g *routeMap) about(n int) ([]ground, []wz.LadderRope) {
	node := g.nodes[n]
	reach := g.reach()
	top, bottom := math.Inf(1), math.Inf(-1)
	for _, fh := range g.chains[node.chain].footholds {
		if float64(fh.X2) >= node.lo && float64(fh.X1) <= node.hi {
			top, bottom = min(top, float64(min(fh.Y1, fh.Y2))), max(bottom, float64(max(fh.Y1, fh.Y2)))
		}
	}
	own := &g.chains[node.chain]
	near := func(left, right, high, low, drop float64) bool {
		if low < top-reach || high > bottom+drop || high > own.bottom && left >= own.left && right <= own.right {
			return false
		}
		run := g.catches[1]
		far := run.flight[min(run.falls(drop), len(run.flight)-1)].x
		return right >= node.lo-far && left <= node.hi+far
	}
	var floors []ground
	for c, floor := range g.chains {
		if near(floor.left, floor.right, floor.top, floor.bottom, leapDrop) {
			floors = append(floors, ground{chain: c})
		}
	}
	var ropes []wz.LadderRope
	for _, rope := range g.ropes {
		if near(float64(rope.X)-ropeReach, float64(rope.X)+ropeReach, float64(rope.Y1), float64(rope.Y2), ropeDrop) {
			ropes = append(ropes, rope)
		}
	}
	return floors, ropes
}

func (g *routeMap) edges(n int) []moveEdge {
	node := &g.nodes[n]
	links := &g.links[n]
	switch {
	case node.exit != nil:
		return nil
	case node.chain < 0 && g.foot != nil:
		return g.foot.edges(n)
	case node.chain < 0:
		nodes := g.ropeNodes[node.rope.ID]
		g.links[nodes[0]].found.Do(func() { g.ropeEdges(nodes) })
	default:
		links.found.Do(func() {
			for _, act := range g.actions(n) {
				if e, ok := g.try(n, act); ok {
					links.edges = append(links.edges, e)
				}
			}
			links.edges = append(links.edges, g.leapEdges(n)...)
		})
	}
	return links.edges
}

func (g *routeMap) ropeEdges(nodes []int) {
	found := make([][]moveEdge, len(nodes))
	sturdy := make(map[int]bool)
	for i, n := range nodes {
		for _, act := range g.actions(n) {
			e, ok := g.try(n, act)
			if !ok {
				continue
			}
			found[i] = append(found[i], e)
			if to := g.nodes[e.to]; to.chain >= 0 && !e.fragile {
				sturdy[to.chain] = true
			}
		}
	}
	for i, n := range nodes {
		for _, e := range found[i] {
			if !e.fragile || !sturdy[g.nodes[e.to].chain] {
				g.links[n].edges = append(g.links[n].edges, e)
			}
		}
	}
}

func (g *routeMap) actions(n int) []moveAction {
	node := g.nodes[n]
	var acts []moveAction
	if node.chain < 0 {
		rope := node.rope
		// A climb off an end starts at the end, so the rest of the rope is climbed from wherever the bot holds it: one
		// that started at the middle of the node had a bot near the top climb back down to it each time it searched its
		// way again, and never get up a rope a mob kept under fire.
		if node.lo <= float64(rope.Y1) && rope.UpperFloor {
			acts = append(acts, moveAction{kind: moveRopeTop, y: float64(rope.Y1), rope: rope})
		}
		if node.hi >= float64(rope.Y2) {
			acts = append(acts, moveAction{kind: moveRopeBottom, y: float64(rope.Y2), rope: rope})
		}
		heights := []float64{(node.lo + node.hi) / 2}
		if node.lo <= float64(rope.Y1) {
			heights = append(heights, float64(rope.Y1))
		}
		for _, h := range heights {
			for _, dir := range []int{-1, 1} {
				for _, catch := range []bool{false, true} {
					acts = append(acts, moveAction{kind: moveRopeJump, y: h, dir: dir, rope: rope, catch: catch})
				}
			}
		}
		return acts
	}

	span := g.chains[node.chain]
	x := (node.lo + node.hi) / 2
	s, _ := g.surface(node.chain, x)
	reach := g.reach()
	var near []wz.LadderRope
	for _, rope := range g.ropes {
		if math.Abs(float64(rope.X)-x) <= chainSegment+90 && float64(rope.Y2) >= s-reach-60 && float64(rope.Y1) <= s+50 {
			near = append(near, rope)
		}
	}
	jump := func(x float64, dir int) {
		x = g.inside(node.chain, x)
		acts = append(acts, moveAction{kind: moveJump, x: x, dir: dir})
		if dir == 0 {
			return
		}
		if from, to := g.runs(node.chain, dir); from <= to {
			x = min(max(x, from), to)
			acts = append(acts, moveAction{kind: moveRunJump, x: x - float64(dir)*runUp, takeoff: x, dir: dir})
		}
	}
	for _, dir := range []int{-1, 0, 1} {
		jump(x, dir)
	}
	jumpDown := func(x float64) {
		x = g.inside(node.chain, x)
		fh, ok := g.footholdAt(node.chain, x)
		if !ok || fh.ForbidFallDown {
			return
		}
		if _, _, ok := g.below(x, float64(fh.SurfaceY(int16(x)))+1, fh.ID); ok {
			acts = append(acts, moveAction{kind: moveJumpDown, x: x})
		}
	}
	jumpDown(x)
	if g.flash != 0 && !g.swim {
		for _, dir := range []int{-1, 1} {
			for _, from := range []float64{x, node.lo, node.hi} {
				acts = append(acts, moveAction{kind: moveFlashJump, x: g.inside(node.chain, from), dir: dir})
			}
		}
	}
	if g.teleport != 0 && !g.swim {
		for _, dir := range []int{-1, 1} {
			for _, rise := range []bool{false, true} {
				acts = append(acts, moveAction{kind: moveTeleport, x: x, dir: dir, rise: rise})
			}
		}
	}
	for d, other := range g.chains {
		if d == node.chain {
			continue
		}
		if lo, hi := max(node.lo, other.left), min(node.hi, other.right); lo <= hi {
			mid := (lo + hi) / 2
			here, _ := g.surface(node.chain, mid)
			there, _ := g.surface(d, mid)
			if there > here+8 && math.Abs(mid-x) > 10 {
				jumpDown(mid)
			}
		}
	}
	for _, dir := range []int{-1, 1} {
		end := span.left
		if dir > 0 {
			end = span.right
		}
		if end < node.lo || end > node.hi {
			continue
		}
		acts = append(acts, moveAction{kind: moveWalkOff, x: g.inside(node.chain, end-float64(dir)*40), dir: dir})
		jump(end, dir)
	}
	for _, rope := range near {
		rx := float64(rope.X)
		if rx >= node.lo && rx <= node.hi {
			if rs, ok := g.surface(node.chain, rx); ok {
				if float64(rope.Y1) < rs-8 && float64(rope.Y2) >= rs-reach {
					acts = append(acts, moveAction{kind: moveGrab, x: rx, dir: -1, rope: rope})
				}
				if float64(rope.Y1) >= rs && float64(rope.Y1) <= rs+10 {
					acts = append(acts, moveAction{kind: moveGrab, x: rx, dir: 1, rope: rope})
				}
			}
		}
	}
	for _, portal := range g.portals {
		px, x := float64(portal.from.X), g.inside(node.chain, float64(portal.from.X))
		if px < node.lo || px > node.hi || math.Abs(x-px) >= portalReachX {
			continue
		}
		if floor, ok := g.surface(node.chain, x); ok && math.Abs(floor-float64(portal.from.Y)) < portalReachY {
			acts = append(acts, moveAction{kind: movePortal, x: x, portal: portal})
		}
	}
	for _, p := range g.exits {
		px, py := float64(p.Position.X), float64(p.Position.Y)
		x := g.inside(node.chain, px)
		if floor, ok := g.surface(node.chain, x); ok && math.Abs(x-px) < touchReach && floor > py-touchReach && floor < py+touchReach+reach {
			acts = append(acts, moveAction{kind: moveJump, x: x})
		}
	}
	return acts
}

func (g *routeMap) try(n int, act moveAction) (moveEdge, bool) {
	node := g.nodes[n]
	var edge moveEdge
	var place routeNode
	for i, off := range []float64{0, -stopSlack, stopSlack} {
		trial := &walker{g: g, limit: trialTime}
		at := act
		if node.chain < 0 {
			at.y = min(max(at.y+off, float64(node.rope.Y1)), float64(node.rope.Y2))
			trial.y = at.y
			trial.hold(node.rope)
		} else {
			span := g.chains[node.chain]
			at.x = min(max(at.x+off, span.left), span.right)
			fh, ok := g.footholdAt(node.chain, at.x)
			if !ok {
				return moveEdge{}, false
			}
			trial.x = at.x
			trial.stand(fh)
		}
		rests := trial.do(at) && (trial.fh == 0 || trial.walkTo(trial.x) && trial.land())
		if !rests && trial.exited == nil {
			return moveEdge{}, false
		}
		to := trial.node()
		if to < 0 {
			return moveEdge{}, false
		}
		dest := g.nodes[to]
		if g.foot != nil && act.grabs() && dest.chain >= 0 {
			return moveEdge{}, false
		}
		if dest.chain == node.chain && (dest.chain >= 0 || dest.rope.ID == node.rope.ID) {
			return moveEdge{}, false
		}
		if i > 0 {
			if dest.chain != place.chain || dest.rope.ID != place.rope.ID || dest.exit != place.exit {
				return moveEdge{}, false
			}
			continue
		}
		place = dest
		edge = moveEdge{act: act, to: to, at: trial.x, cost: float64(trial.spent), flight: g.flight(trial, dest)}
		if dest.chain < 0 {
			edge.at = trial.y
		}
		if act.kind == moveRopeJump && dest.chain >= 0 {
			back := walkerAt(g, types.Point[int16]{X: int16(trial.x), Y: int16(trial.y)})
			back.knock(-float64(act.dir)*HitPush, -HitPush)
			edge.fragile = !back.settle() || back.fh == 0 || g.chainOf[back.fh] != dest.chain
		}
	}
	return edge, true
}

func (g *routeMap) flight(w *walker, dest routeNode) func() []flightPoint {
	var points []flightPoint
	for _, pkt := range w.packets {
		move, ok := pkt.(*request.MovePlayer)
		if !ok {
			continue
		}
		for _, frag := range move.Fragments {
			if path, ok := frag.(dto.PathMovement); ok && path.Path().Foothold == 0 {
				f := path.Path()
				points = append(points, flightPoint{at: types.Point[int16]{X: f.Position.X, Y: f.Position.Y}, time: float64(f.Duration)})
			}
		}
	}
	for _, f := range w.path {
		if f.fh == 0 {
			points = append(points, flightPoint{at: types.Point[int16]{X: f.x, Y: f.y}, time: float64(f.duration)})
		}
	}
	home := dest.ground()
	end := types.Point[int16]{X: int16(w.x), Y: int16(w.y)}
	return sync.OnceValue(func() []flightPoint {
		var flight []flightPoint
		for _, p := range points {
			if p.knockCost = g.knock(p.at, home, end); p.lost || p.loss > 0 {
				flight = append(flight, p)
			}
		}
		return flight
	})
}

func (w *walker) hitLoss(flight func() []flightPoint, after float64) knockCost {
	if w.fire == nil {
		return knockCost{}
	}
	var g gauntlet
	for _, fp := range flight() {
		g.pass(w.fire, fp.at, after, fp.time, fp.knockCost)
	}
	return g.cost()
}

func (g *routeMap) siblings(n int) []int {
	node := g.nodes[n]
	if node.chain < 0 {
		return g.ropeNodes[node.rope.ID]
	}
	return g.chainNodes[node.chain]
}

func (g *routeMap) nodeAt(chain int, x float64) int {
	nodes := g.chainNodes[chain]
	for _, n := range nodes {
		if x <= g.nodes[n].hi {
			return n
		}
	}
	return nodes[len(nodes)-1]
}

func (g *routeMap) ropeNodeAt(id int16, y float64) int {
	nodes := g.ropeNodes[id]
	for _, n := range nodes {
		if y <= g.nodes[n].hi {
			return n
		}
	}
	return nodes[len(nodes)-1]
}

func (g *routeMap) estimate(n int, at, tx, ty float64) float64 {
	node := g.nodes[n]
	x, y := float64(node.rope.X), at
	if node.chain >= 0 {
		x = at
		y, _ = g.surface(node.chain, at)
	}
	fastest := max(ropeJumpBoost*g.speed, g.teleportRange*1000/teleportGap)
	if g.flashTime > 0 {
		fastest = max(fastest, g.flashReach*1000/g.flashTime)
	}
	t := math.Abs(tx-x) / fastest
	if dy := ty - y; dy > 0 {
		t = max(t, dy/fallSpeed)
	} else {
		t = max(t, -dy/(jumpSpeed*g.jump))
	}
	return t * 1000
}

func (g *routeMap) floorTime(d float64) float64 {
	_, rate := g.walkPower()
	reach, took := g.teleportRange, float64(teleportGap)
	if g.teleport == 0 {
		reach, took = g.flashReach, g.flashTime
	}
	if reach <= 0 || took >= reach/rate*1000 {
		return d / rate * 1000
	}
	hops := math.Floor(d / reach)
	return hops*took + (d-hops*reach)/rate*1000
}

func (g *routeMap) query(left, top, right, bottom float64) []wz.Foothold {
	var found []wz.Foothold
	if g.tree != nil {
		g.tree.QueryRange(types.Rect[int16]{Left: int16(math.Floor(left)), Top: int16(math.Floor(top)), Right: int16(math.Ceil(right)), Bottom: int16(math.Ceil(bottom))}, &found)
	}
	return found
}

func (g *routeMap) below(x, y float64, skip int16) (wz.Foothold, float64, bool) {
	var found wz.Foothold
	top := math.Inf(1)
	if g.tree == nil {
		return found, top, false
	}
	for _, fh := range g.query(x, y, x, float64(g.tree.Bounds.Bottom)) {
		if fh.Wall || fh.X1 > fh.X2 || fh.ID == skip || x < float64(fh.X1) || x > float64(fh.X2) {
			continue
		}
		if y2 := float64(fh.SurfaceY(int16(x))); y2 >= y && y2 < top {
			found, top = fh, y2
		}
	}
	return found, top, found.ID != 0
}

func (g *routeMap) above(x, y, floor float64) (wz.Foothold, float64, bool) {
	var found wz.Foothold
	top := floor
	if g.tree == nil {
		return found, top, false
	}
	for _, fh := range g.query(x, floor, x, y) {
		if fh.Wall || fh.X1 >= fh.X2 || x < float64(fh.X1) || x > float64(fh.X2) {
			continue
		}
		if y2 := float64(fh.SurfaceY(int16(x))); y2 <= y && y2 > top {
			found, top = fh, y2
		}
	}
	return found, top, found.ID != 0
}

// landing is the first floor of near, the footholds about the move, that the move from (x0, y0) to (x1, y1) comes down
// through, other than skip, the x where it does, and the share of the move made before it. The client tests the whole
// move against each foothold (VecCtrl_CollideFootholds 0x7F8093), so a floor that rises under the move holds the bot
// even where its surface at the end of the move is over where the move began.
func (g *routeMap) landing(near []wz.Foothold, x0, y0, x1, y1 float64, skip int16) (wz.Foothold, float64, float64, bool) {
	var found wz.Foothold
	first, at := math.Inf(1), x1
	for _, fh := range near {
		if fh.Wall || fh.X1 >= fh.X2 || fh.ID == skip || !g.crosses(fh, x0, y0, x1, y1) {
			continue
		}
		ax, ay := float64(fh.X1), float64(fh.Y1)
		dx, dy := float64(fh.X2)-ax, float64(fh.Y2)-ay
		u := ((ax-x0)*dy - (ay-y0)*dx) / ((x1-x0)*dy - (y1-y0)*dx)
		if u < first {
			first, found = u, fh
			at = min(max(x0+u*(x1-x0), ax), float64(fh.X2))
		}
	}
	return found, at, first, found.ID != 0
}

func (g *routeMap) inside(chain int, x float64) float64 {
	span := g.chains[chain]
	if span.right-span.left < 2*edgeInset {
		return (span.left + span.right) / 2
	}
	return min(max(x, span.left+edgeInset), span.right-edgeInset)
}

func (g *routeMap) findRope(x1, y1, x2, y2 float64) (wz.LadderRope, bool) {
	for _, rope := range g.ropes {
		if float64(rope.X) >= min(x1, x2)-ropeReach && float64(rope.X) <= max(x1, x2)+ropeReach && min(y1, y2) <= float64(rope.Y2) && float64(rope.Y1) <= max(y1, y2) {
			return rope, true
		}
	}
	return wz.LadderRope{}, false
}

func (g *routeMap) findRopeByID(id int16) wz.LadderRope {
	for _, rope := range g.ropes {
		if rope.ID == id {
			return rope
		}
	}
	return wz.LadderRope{}
}

func (g *routeMap) footholdAt(c int, x float64) (wz.Foothold, bool) {
	for _, fh := range g.chains[c].footholds {
		if x >= float64(fh.X1) && x <= float64(fh.X2) {
			return fh, true
		}
	}
	return wz.Foothold{}, false
}

func (g *routeMap) fall(p types.Point[int16]) knockSides {
	slot := int(uint16(p.X)) + int(uint16(p.Y))*67
	sides, ok := g.falls.find(slot, p)
	if !ok {
		sides = g.throws(p)
		g.falls.keep(slot, p, sides)
	}
	return sides
}

func (g *routeMap) throws(p types.Point[int16]) knockSides {
	var sides knockSides
	home, on := walkerAt(g, p).ground()
	if !on {
		fh, _, ok := g.below(float64(p.X), float64(p.Y), 0)
		if !ok {
			return knockSides{{lost: true}, {lost: true}}
		}
		home = ground{chain: g.chainOf[fh.ID]}
	}
	for i, dir := range []float64{-1, 1} {
		knocked, ok := g.knocked(p, dir)
		if !ok {
			sides[i] = knockCost{lost: true}
			continue
		}
		sides[i].flight = float64(knocked.spent)
		if landed, _ := knocked.ground(); landed == home {
			continue
		}
		back, ok := walkerAt(g, types.Point[int16]{X: int16(knocked.x), Y: int16(knocked.y)}).timeTo(p)
		if !ok {
			sides[i] = knockCost{lost: true}
			continue
		}
		sides[i].loss = float64(back) / float64(time.Millisecond)
	}
	return sides
}

func (g *routeMap) knock(p types.Point[int16], home ground, to types.Point[int16]) knockCost {
	var c knockCost
	for _, dir := range []float64{-1, 1} {
		knocked, ok := g.knocked(p, dir)
		if !ok {
			return knockCost{lost: true}
		}
		if on, ok := knocked.ground(); ok && on == home {
			continue
		}
		back := (math.Abs(knocked.y-float64(to.Y))/climbRate + math.Abs(knocked.x-float64(to.X))/(WalkSpeed*g.speed)) * 1000
		c.loss = max(c.loss, back)
	}
	return c
}

func (g *routeMap) knocked(p types.Point[int16], dir float64) (*walker, bool) {
	w := walkerAt(g, p)
	w.knock(dir*HitPush, -HitPush)
	return w, w.settle()
}

func (g *routeMap) surface(c int, x float64) (float64, bool) {
	floor := &g.chains[c]
	if x < floor.left || x > floor.right {
		return math.Inf(1), false
	}
	return float64(floor.heights[int(x)-int(floor.left)]), true
}

func (g *routeMap) chain(id int16) map[int16]bool {
	chain := map[int16]bool{id: true}
	for _, dir := range []int{-1, 1} {
		for at := g.footholds[id]; ; {
			next, ok := g.joined(at, dir)
			if !ok || next.Wall || chain[next.ID] {
				break
			}
			if back, ok := g.joined(next, -dir); !ok || back.ID != at.ID {
				break
			}
			chain[next.ID] = true
			at = next
		}
	}
	return chain
}

func (g *routeMap) crosses(fh wz.Foothold, x0, y0, x1, y1 float64) bool {
	ax, ay, bx, by := float64(fh.X1), float64(fh.Y1), float64(fh.X2), float64(fh.Y2)
	from := (bx-ax)*(y0-ay) - (by-ay)*(x0-ax)
	to := (bx-ax)*(y1-ay) - (by-ay)*(x1-ax)
	if from > 0 || to < 0 || from == 0 && to == 0 {
		return false
	}
	return ((x1-x0)*(ay-y0)-(y1-y0)*(ax-x0))*((x1-x0)*(by-y0)-(y1-y0)*(bx-x0)) <= 0
}

func (g *routeMap) joined(fh wz.Foothold, dir int) (wz.Foothold, bool) {
	id, end := fh.Next, fh.X2
	if dir < 0 {
		id, end = fh.Prev, fh.X1
	}
	next, ok := g.footholds[id]
	switch {
	case !ok:
		return next, false
	case next.Wall:
		return next, next.X1 == end
	case dir > 0:
		return next, next.X1 < next.X2 && next.X1 == end
	default:
		return next, next.X1 < next.X2 && next.X2 == end
	}
}

type pathFragment struct {
	attr         uint8
	x, y, vx, vy int16
	fh, fallFrom int16
	stance       uint8
	duration     int16
}

type walker struct {
	g             *routeMap
	flashed       bool
	x, y          float64
	vx, vy        float64
	speed         float64
	fh            int16
	fallFrom      int16
	zmass         int16
	rope          int16
	left          bool
	spent         int
	limit         int
	start         types.Point[int16]
	path          []pathFragment
	elapsed       int
	keys          []uint8
	packets       []Outbound
	touch         *wz.Portal
	touched       bool
	exited        *wz.Portal
	strike        Striker
	fire          Fire
	busy          int
	slide         []Slip
	final         Striker
	finalIn       int
	held          int16
	ready         int
	mount         *routeMap
	saddle        Saddle
	boards        bool
	turning, rest int
	misled        map[routeAttempt]bool
}

type routeAttempt struct {
	node   int
	riding bool
	act    moveAction
}

type Saddle struct {
	Skill          uint32
	Level          uint8
	Vehicle        uint32
	Answered, Free time.Duration
}

type Fire func(at types.Point[int16], after float64) Shots

type Shots struct {
	Rate, Aloft, HP, MP float64
}

type Bodies struct {
	Touch       func(at types.Point[int16], after float64) (Touch, bool)
	Safe, Every float64
}

type Touch struct {
	HP, MP, Throws float64
	Left           bool
}

type Toll struct {
	HP, MP float64
	Thrown time.Duration
}

type Striker func(at types.Point[int16], left bool, flight time.Duration, fall Fall) (Strike, bool)

type Fall func(left bool) (back, flight time.Duration, ok bool)

type Strike struct {
	Packet     Outbound
	Action     time.Duration
	Final      Striker
	FinalAfter time.Duration
	Slide      []Slip
}

type Slip struct {
	X, Reach int
}

func newWalker(g *routeMap, from types.Point[int16], on, stood int16) *walker {
	w := &walker{g: g, x: float64(from.X), y: float64(from.Y), limit: moveLimit, start: from}
	if g.foot != nil {
		w.mount = g
	}
	if fh, ok := g.footholds[on]; ok && on > 0 {
		w.stand(fh)
	}
	if fh, ok := g.footholds[stood]; ok && on == 0 {
		w.zmass = fh.ZMass
	}
	for _, rope := range g.ropes {
		if on < 0 && rope.ID == -on {
			w.hold(rope)
		}
	}
	w.held = on
	return w
}

func walkerAt(g *routeMap, from types.Point[int16]) *walker {
	on := int16(0)
	if fh, top, ok := g.below(float64(from.X), float64(from.Y)-portalLift, 0); ok && top-float64(from.Y) <= 5 {
		on = fh.ID
	} else if rope, ok := g.findRope(float64(from.X), float64(from.Y), float64(from.X), float64(from.Y)); ok && rope.X == from.X {
		on = -rope.ID
	}
	return newWalker(g, from, on, 0)
}

func (w *walker) enter(p wz.Portal) bool {
	if exit, ok := w.g.exitNodes[p.ID]; ok && !w.g.swim {
		w.follow(exit, float64(p.Position.X), float64(p.Position.Y))
		return w.exited != nil && w.exited.ID == p.ID
	}
	if p.Touched() {
		w.touch = &p
	}
	if !w.moveTo(p.Position) {
		return w.exited != nil && w.exited.ID == p.ID
	}
	w.packets = append(w.packets, &request.Warp{Target: 0xFFFFFFFF, PortalName: p.Name, Position: p.Position})
	return true
}

func (w *walker) moveTo(target types.Point[int16]) bool {
	tx, ty := float64(target.X), float64(target.Y)
	under := portalReachY
	if w.touch != nil {
		under += w.g.reach()
	}
	goal, ty, ok := w.g.goal(tx, ty, under)
	if !ok {
		return false
	}
	if w.g.swim {
		return w.swimTo(goal, tx, ty)
	}
	return w.follow(goal, tx, ty)
}

func (w *walker) follow(goal int, tx, ty float64) bool {
	end := w.g.nodes[goal]

	// An action can keep landing somewhere its trials did not, as on conveyors where the bot never stands still or off
	// a rope's very top: the second time it does, the route search leaves it out and finds another way.
	missed := make(map[routeAttempt]int)
	w.misled = make(map[routeAttempt]bool)
	var route []routeStep
	for {
		if !w.land() {
			return false
		}
		if w.touched {
			return w.settle()
		}
		switch here := w.g.nodes[w.node()]; {
		case end.chain >= 0 && here.chain == end.chain && !w.leaves(end.chain, w.x, w.g.inside(end.chain, tx), nil):
			w.boards = w.mount != nil && !w.riding()
			if !w.walkTo(w.g.inside(end.chain, tx)) {
				return false
			}
			if w.fh == 0 {
				continue
			}
			if w.touch != nil && !w.touched && (!w.step(0, 0, true) || !w.land()) {
				return false
			}
			return (w.touch == nil || w.touched) && w.settle()
		case end.chain < 0 && w.rope != 0 && w.rope == end.rope.ID:
			return w.climbTo(ty) && w.settle()
		}
		if len(route) == 0 {
			if route = w.plan(goal, tx, ty); len(route) == 0 {
				return false
			}
		}
		next := route[0]
		route = route[1:]
		if next.act.leavesRope() {
			w.boards = w.mount != nil && (len(route) == 0 || route[0].act.kind == moveBoard)
			if w.boards && len(route) > 0 {
				route = route[1:]
			}
		}
		if !w.do(next.act) || !w.land() {
			return false
		}
		if at, _ := w.ground(); at != next.to {
			route = nil
			if missed[next.routeAttempt]++; missed[next.routeAttempt] == 2 {
				w.misled[next.routeAttempt] = true
			}
		}
	}
}

func (g *routeMap) goal(tx, ty, under float64) (int, float64, bool) {
	var floor wz.Foothold
	gap := math.Inf(1)
	for _, fh := range g.query(tx, ty-portalReachY, tx, ty+under) {
		if fh.Wall || fh.X1 >= fh.X2 || tx < float64(fh.X1) || tx > float64(fh.X2) {
			continue
		}
		if y := float64(fh.SurfaceY(int16(tx))); y >= ty-portalReachY && y < ty+under && math.Abs(y-ty) < gap {
			floor, gap = fh, math.Abs(y-ty)
		}
	}
	if floor.ID != 0 {
		return g.nodeAt(g.chainOf[floor.ID], tx), ty, true
	}
	if rope, ok := g.findRope(tx, ty, tx, ty+portalReachY-1); ok {
		ty = max(ty, float64(rope.Y1))
		return g.ropeNodeAt(rope.ID, ty), ty, true
	}
	return 0, ty, false
}

func (w *walker) timeTo(pos types.Point[int16]) (time.Duration, bool) {
	tx := float64(pos.X)
	goal, ty, ok := w.g.goal(tx, float64(pos.Y), portalReachY)
	if !ok {
		return 0, false
	}
	labels, ok := w.search(func(n int, at float64) float64 { return w.fastest().estimate(n, at, tx, ty) }, func(n int) bool { return n == goal })
	if !ok {
		return 0, false
	}
	return w.g.walkTime(labels, pos)
}

func (w *walker) plan(goal int, tx, ty float64) []routeStep {
	labels, ok := w.search(func(n int, at float64) float64 { return w.fastest().estimate(n, at, tx, ty) }, func(n int) bool { return n == goal })
	if !ok {
		return nil
	}
	var route []routeStep
	for l := labels.at(goal); l != nil; l = l.prev {
		if l.act != nil {
			route = append(route, *l.act)
		}
	}
	slices.Reverse(route)
	return route
}

type routeStep struct {
	routeAttempt
	to ground
}

type routeLabel struct {
	node     int
	riding   bool
	cost, at float64
	hits     float64
	exposed  bool
	prev     *routeLabel
	act      *routeStep
}

func (l *routeLabel) beats(o *routeLabel, lf, of float64) bool {
	if l.exposed != o.exposed {
		return !l.exposed
	}
	return lf < of
}

type routeState struct {
	node   int
	riding bool
}

type routeLabels map[routeState]*routeLabel

func (ls routeLabels) at(node int) *routeLabel {
	foot, ride := ls[routeState{node: node}], ls[routeState{node: node, riding: true}]
	if foot == nil || ride != nil && ride.beats(foot, ride.cost, foot.cost) {
		return ride
	}
	return foot
}

func (w *walker) fastest() *routeMap {
	if w.mount != nil {
		return w.mount
	}
	return w.g
}

func (w *walker) search(estimate func(n int, at float64) float64, stop func(n int) bool) (routeLabels, bool) {
	start := routeState{node: w.node(), riding: w.riding() != (w.turning > 0)}
	labels := routeLabels{start: {node: start.node, riding: start.riding, at: w.x}}
	afoot, aboard := *w, *w
	if w.riding() {
		afoot.g = w.g.foot
	}
	if w.mount != nil {
		aboard.g = w.mount
	}
	if w.rope != 0 {
		labels[start].at = w.y
	}
	open := []routeState{start}
	done := make(map[routeState]bool)
	spent := float64(w.spent)
	for {
		if len(open) == 0 {
			return labels, false
		}
		at, best, bestF := 0, (*routeLabel)(nil), math.Inf(1)
		for i, n := range open {
			l := labels[n]
			if f := l.cost + estimate(n.node, l.at); best == nil || l.beats(best, f, bestF) {
				at, best, bestF = i, l, f
			}
		}
		cur, l := open[at], best
		if stop(cur.node) {
			return labels, true
		}
		open = slices.Delete(open, at, at+1)
		done[cur] = true

		on := &afoot
		if cur.riding {
			on = &aboard
		}
		g, here := on.g, on.g.nodes[cur.node]
		rate := WalkSpeed * g.speed
		if here.chain < 0 {
			rate = climbRate
		}
		relax := func(to routeState, at, cost float64, act *moveAction, hit knockCost) {
			if node := g.nodes[to.node]; node.chain < 0 && node.exit == nil && (here.chain >= 0 || here.rope.ID != node.rope.ID) {
				hit = hit.and(on.grabExposure(node.rope.X, at, spent+l.cost+cost))
			}
			next := &routeLabel{node: to.node, riding: to.riding, cost: l.cost + cost + hit.loss, hits: l.hits + hit.loss, at: at, exposed: l.exposed || hit.lost, prev: l}
			old, seen := labels[to]
			if done[to] || seen && !next.beats(old, next.cost, old.cost) {
				return
			}
			if !seen {
				open = append(open, to)
			}
			if act != nil {
				next.act = &routeStep{routeAttempt: routeAttempt{node: cur.node, riding: cur.riding, act: *act}, to: g.nodes[to.node].ground()}
			}
			labels[to] = next
		}
		chain := here.chain
		exposure := func(x float64) knockCost {
			if chain < 0 || cur == start && spent == 0 {
				return knockCost{}
			}
			return on.exposure(chain, l.at, x, spent+l.cost)
		}
		if chain >= 0 && cur.riding {
			relax(routeState{node: cur.node}, l.at, RideRest, &moveAction{kind: moveAlight, x: l.at}, knockCost{})
		}
		if chain >= 0 && !cur.riding && w.mount != nil {
			relax(routeState{node: cur.node, riding: true}, l.at, 0, &moveAction{kind: moveBoard, x: l.at}, knockCost{})
		}
		for _, n := range g.siblings(cur.node) {
			at := min(max(l.at, g.nodes[n].lo), g.nodes[n].hi)
			if chain >= 0 && w.leaves(chain, l.at, at, nil) {
				continue
			}
			walk := math.Abs(at-l.at) / rate * 1000
			if chain >= 0 {
				walk = g.floorTime(math.Abs(at - l.at))
			}
			relax(routeState{node: n, riding: cur.riding}, at, walk, nil, exposure(at))
		}
		for _, e := range g.edges(cur.node) {
			if w.misled[routeAttempt{node: cur.node, riding: cur.riding, act: e.act}] {
				continue
			}
			from := e.act.x
			if chain < 0 {
				from = e.act.y
			}
			if chain >= 0 && w.leaves(chain, l.at, from, g.nodes[e.to].exit) {
				continue
			}
			walk := math.Abs(from-l.at) / rate * 1000
			if chain >= 0 {
				walk = g.floorTime(math.Abs(from - l.at))
			}
			hit := exposure(from).and(w.hitLoss(e.flight, spent+l.cost+walk))
			cost, riding := walk+e.cost, cur.riding && g.nodes[e.to].chain >= 0
			if cur.riding && !riding && g.nodes[e.to].exit == nil {
				cost += RideRest
			}
			relax(routeState{node: e.to, riding: riding}, e.at, cost, &e.act, hit)
		}
	}
}

func (w *walker) do(act moveAction) bool {
	switch act.kind {
	case moveRopeTop, moveRopeBottom, moveRopeJump:
		if w.rope != act.rope.ID || !w.climbTo(act.y) {
			return false
		}
	default:
		if w.riding() && act.kind == moveGrab && !w.alightOnWay(act.x) {
			return false
		}
		if !w.walkTo(act.x) || !w.changed(w.riding() && act.grabs()) {
			return false
		}
		if w.fh == 0 {
			return w.land()
		}
	}

	switch act.kind {
	case moveBoard:
		w.boards = true
		return true
	case moveAlight:
		if !w.changed(true) {
			return false
		}
		if w.riding() {
			w.alight()
		}
		return true
	}
	air, grab := 0, 0
	if act.catch {
		grab = -1
	}
	switch act.kind {
	case moveWalkOff:
		air = act.dir
		for w.fh != 0 {
			if !w.step(act.dir, 0, false) {
				return false
			}
		}
	case moveRunJump:
		for w.fh != 0 && float64(act.dir)*(act.takeoff-w.x) > 0 {
			if !w.step(act.dir, 0, false) {
				return false
			}
		}
		if w.fh != 0 && !w.step(act.dir, grab, true) {
			return false
		}
	case moveJump:
		if !w.step(act.dir, grab, true) {
			return false
		}
	case moveFlashJump:
		air = act.dir
		if !w.flashUp(act.dir) {
			return false
		}
	case moveJumpDown:
		if !w.step(0, 1, true) {
			return false
		}
	case moveTeleport:
		dx, dy := act.dir, 0
		if act.rise {
			dx, dy = 0, act.dir
		}
		if !w.teleport(dx, dy) {
			return false
		}
		for w.spent < w.ready {
			if !w.step(0, 0, false) {
				return false
			}
		}
		return true
	case moveGrab:
		jump := false
		if act.dir < 0 {
			grab, jump = -1, float64(act.rope.Y2) < w.y-20 || float64(act.rope.Y1) > w.y
		}
		if !w.step(0, act.dir, jump) {
			return false
		}
	case moveRopeTop:
		if !w.climbTo(math.Inf(-1)) {
			return false
		}
	case movePortal:
		// The client sends the portal while its path may still be held; the bot sends the path first so the
		// server's 150 px check sees where it stands. The client lands at the target 120 ms later.
		if len(w.path) > 0 {
			w.flush()
		}
		w.packets = append(w.packets, &request.UseInnerPortal{PortalName: act.portal.name, FromX: int16(w.x), FromY: int16(w.y), ToX: act.portal.to.X, ToY: act.portal.to.Y})
		for range 4 {
			if !w.step(0, 0, false) {
				return false
			}
		}
		w.x, w.y = float64(act.portal.to.X), float64(act.portal.to.Y)-portalLift
		w.fh, w.fallFrom, w.vx, w.vy, w.speed = 0, 0, 0, 0, 0
	case moveRopeBottom:
		if !w.climbTo(math.Inf(1)) {
			return false
		}
	case moveRopeJump:
		air = act.dir
		if !w.step(act.dir, 0, true) {
			return false
		}
	}
	if w.riding() && act.grabs() && w.fh == 0 && w.turning == 0 {
		w.alight()
	}
	for tick := 0; w.fh == 0 && w.rope == 0; tick++ {
		if act.kind == moveJump || act.kind == moveRunJump {
			air = act.steer(tick)
		}
		if !w.step(air, grab, false) {
			return false
		}
	}
	return true
}

func (a moveAction) leavesRope() bool {
	return a.kind == moveRopeTop || a.kind == moveRopeBottom || a.kind == moveRopeJump && !a.catch
}

func (a moveAction) grabs() bool {
	return a.catch && a.kind != moveRopeJump || a.kind == moveGrab
}

const (
	RideAnswer = 200
	RideRest   = 540
)

func (w *walker) riding() bool {
	return w.g.foot != nil
}

func (w *walker) turn() {
	switch {
	case w.riding():
		w.g = w.g.foot
	case w.mount != nil && w.rope == 0:
		w.g = w.mount
	default:
		return
	}
	w.rest = RideRest
}

func (w *walker) change() {
	w.rest = max(w.rest-MoveTick, 0)
	if w.turning > 0 {
		if w.turning -= MoveTick; w.turning <= 0 {
			w.turning = 0
			w.turn()
		}
	}
	if !w.boards || w.rope != 0 || w.rest > 0 || w.turning > 0 {
		return
	}
	w.boards = false
	if w.riding() || w.mount == nil {
		return
	}
	if len(w.path) > 0 {
		w.flush()
	}
	w.packets = append(w.packets, &request.ActiveSkill{SkillID: w.saddle.Skill, SkillLevel: w.saddle.Level})
	w.turning = RideAnswer
}

func (w *walker) changed(rested bool) bool {
	for w.fh != 0 && (w.boards || w.turning > 0 || rested && w.rest > 0) {
		if !w.step(0, 0, false) {
			return false
		}
	}
	return true
}

func (w *walker) alight() {
	if len(w.path) > 0 {
		w.flush()
	}
	w.packets = append(w.packets, &request.CancelBuff{SourceID: int32(w.saddle.Skill)})
	w.turning = RideAnswer
}

func (w *walker) alightOnWay(x float64) bool {
	_, limit := w.g.walkPower()
	for w.fh != 0 && math.Abs(x-w.x) > limit*RideAnswer/1000 {
		if !w.stride(x) {
			return false
		}
	}
	if !w.changed(true) {
		return false
	}
	w.alight()
	return true
}

func (a moveAction) steer(tick int) int {
	switch {
	case a.turn == 0:
		return a.dir
	case tick < a.turn:
		return -a.dir
	}
	return 0
}

type ground struct {
	chain int
	rope  int16
}

func (n routeNode) ground() ground {
	return ground{chain: n.chain, rope: n.rope.ID}
}

func (w *walker) ground() (ground, bool) {
	switch {
	case w.rope != 0:
		return ground{chain: -1, rope: w.rope}, true
	case w.fh != 0:
		return ground{chain: w.g.chainOf[w.fh]}, true
	}
	return ground{}, false
}

func (w *walker) holds(vx, vy float64) bool {
	start, on := w.ground()
	if !on {
		fh, _, ok := w.g.below(w.x, w.y, w.fallFrom)
		if !ok {
			return false
		}
		start = ground{chain: w.g.chainOf[fh.ID]}
	}
	w.knock(vx, vy)
	if !w.settle() {
		return false
	}
	at, on := w.ground()
	return on && at == start
}

func (w *walker) exposure(chain int, x1, x2, after float64) knockCost {
	if w.fire == nil {
		return knockCost{}
	}
	var hits gauntlet
	lo, hi := min(x1, x2), max(x1, x2)
	for x := math.Floor(lo/exposeStep) * exposeStep; x <= hi; x += exposeStep {
		y, ok := w.g.surface(chain, x)
		if !ok || x < lo {
			continue
		}
		p := types.Point[int16]{X: int16(x), Y: int16(y)}
		hits.pass(w.fire, p, after, exposeStep/(WalkSpeed*w.g.speed)*1000, w.g.fall(p).worse())
	}
	return hits.cost()
}

func (w *walker) grabExposure(x int16, y, after float64) knockCost {
	if w.fire == nil {
		return knockCost{}
	}
	var hits gauntlet
	p := types.Point[int16]{X: x, Y: int16(y)}
	hits.grab(w.fire, p, after, w.g.fall(p).worse())
	return hits.cost()
}

const exposeStep = 10

func (w *walker) node() int {
	switch {
	case w.exited != nil:
		return w.g.exitNodes[w.exited.ID]
	case w.rope != 0:
		return w.g.ropeNodeAt(w.rope, w.y)
	case w.fh != 0:
		return w.g.nodeAt(w.g.chainOf[w.fh], w.x)
	}
	return -1
}

func (w *walker) walkTo(x float64) bool {
	for !w.stopped(x) {
		if w.fh == 0 {
			return true
		}
		if dir := cmp.Compare(x-w.x, 0); w.g.teleport != 0 && w.spent >= w.ready && math.Abs(x-w.x) >= w.g.teleportRange {
			if fh, _, _, ok := w.teleportLanding(dir, 0); ok && w.g.chainOf[fh.ID] == w.g.chainOf[w.fh] {
				if !w.teleport(dir, 0) {
					return false
				}
				continue
			}
		}
		if dir := cmp.Compare(x-w.x, 0); w.g.flashReach > 0 && math.Abs(x-w.x) >= w.g.flashReach && w.hopsTo(dir, x) {
			if !w.flashUp(dir) {
				return false
			}
			for w.fh == 0 && w.rope == 0 {
				if !w.step(dir, 0, false) {
					return false
				}
			}
			if w.fh == 0 {
				return true
			}
			continue
		}
		if !w.stride(x) {
			return false
		}
	}
	return true
}

func (w *walker) stopped(x float64) bool {
	return math.Abs(x-w.x) <= stopSlack && (w.speed == 0 || w.g.footholds[w.fh].Force != 0)
}

func (w *walker) stride(x float64) bool {
	dir := cmp.Compare(x-w.x, 0)
	if math.Abs(x-w.x) <= stopSlack {
		dir = 0
	}
	force, limit := w.g.walkPower()
	brake := max(force, w.g.walkDrag()) / shoeMass
	const t = MoveTick / 1000.0
	stopsAt := func(key int) bool {
		next := min(max(w.speed+float64(key)*force/shoeMass*t, -limit), limit)
		if key == 0 {
			next = w.speed - math.Copysign(min(math.Abs(w.speed), w.g.walkDrag()/shoeMass*t), w.speed)
		}
		stop := w.x + (w.speed+next)/2*t + math.Copysign(next*next/(2*brake), next)
		return math.Copysign(1, next)*(stop-x) <= stopSlack
	}
	key := -cmp.Compare(w.speed, 0)
	for _, k := range []int{dir, 0} {
		if stopsAt(k) {
			key = k
			break
		}
	}
	return w.step(key, 0, false)
}

func (w *walker) climbTo(y float64) bool {
	if w.rope == 0 {
		return true
	}
	top := float64(w.g.findRopeByID(w.rope).Y1)
	for w.rope != 0 && (math.Abs(w.y-y) > climbStep/2 || y <= top && w.y > top) {
		if !w.step(0, cmp.Compare(y, w.y), false) {
			return false
		}
	}
	return true
}

func (w *walker) land() bool {
	for w.fh == 0 && w.rope == 0 {
		if !w.step(0, 0, false) {
			return false
		}
	}
	return true
}

func (w *walker) settle() bool {
	for w.fh == 0 && w.rope == 0 || w.fh != 0 && w.speed != 0 && w.g.footholds[w.fh].Force == 0 {
		if !w.step(w.brake(), 0, false) {
			return false
		}
	}
	// The client records a tick before it takes the floor or rope it came to in it (VecCtrl_SetFootholdOrRope
	// 0x7F9379), so standing or holding there goes out with the next tick.
	on := w.fh
	if w.rope != 0 {
		on = -w.rope
	}
	if w.held != on && !w.step(0, 0, false) {
		return false
	}
	for w.final != nil {
		if !w.tick(0, 0, false) {
			return false
		}
	}
	if len(w.path) > 0 {
		w.flush()
	}
	return true
}

func (w *walker) brake() int {
	const t = MoveTick / 1000.0
	force, _ := w.g.walkPower()
	if w.fh == 0 || math.Abs(w.speed) <= force/shoeMass*t {
		return 0
	}
	return -cmp.Compare(w.speed, 0)
}

func (w *walker) step(x, y int, jump bool) bool {
	if w.busy <= 0 && w.turning == 0 && w.rest == 0 {
		w.attack(w.strike)
	}
	for jump && w.busy > 0 {
		if !w.tick(0, 0, false) {
			return false
		}
	}
	if w.busy > 0 {
		x, y = 0, 0
	}
	return w.tick(x, y, jump)
}

func (w *walker) attack(by Striker) {
	if by == nil || w.rope != 0 {
		return
	}
	flight := time.Duration(0)
	if w.fh == 0 {
		flight = time.Duration(max(w.flight(), MoveTick)) * time.Millisecond
	}
	at := types.Point[int16]{X: int16(w.x), Y: int16(w.y)}
	s, ok := by(at, w.left, flight, func(left bool) (time.Duration, time.Duration, bool) { return w.g.fall(at).side(left).durations() })
	if !ok {
		return
	}
	if len(w.path) > 0 {
		w.flush()
	}
	w.packets = append(w.packets, s.Packet)
	w.act(s)
}

func (w *walker) flight() int {
	trial := w.trial()
	trial.limit = w.spent + trialTime
	for trial.fh == 0 && trial.rope == 0 && trial.tick(0, 0, false) {
	}
	return trial.spent - w.spent
}

func (w *walker) act(s Strike) {
	w.busy = int(s.Action / time.Millisecond)
	w.final, w.finalIn = s.Final, int(s.FinalAfter/time.Millisecond)
	w.slide = s.Slide
}

func (w *walker) slip() {
	s := w.slide[0]
	w.slide = w.slide[1:]
	x, reach := w.x+float64(s.X), float64(s.Reach)
	below, by, down := w.g.below(x, w.y, 0)
	down = down && by-w.y <= reach
	above, ay, up := w.g.above(x, w.y, w.y-reach)
	fh, y := below, by
	switch {
	case up && (!down || w.y-ay < by-w.y):
		fh, y = above, ay
	case !down:
		w.slide = nil
		return
	}
	w.x, w.y = x, y
	w.fh, w.fallFrom, w.zmass = fh.ID, 0, fh.ZMass
}

func (w *walker) tick(x, y int, jump bool) bool {
	w.busy -= MoveTick
	w.change()
	if w.final != nil {
		if w.finalIn -= MoveTick; w.finalIn <= 0 {
			final := w.final
			w.final = nil
			w.attack(final)
		}
	}
	px, py := w.x, w.y
	var key uint8
	if x < 0 {
		key |= 8
	}
	if x > 0 {
		key |= 4
	}
	if y < 0 {
		key |= 2
	}
	if y > 0 {
		key |= 1
	}
	w.keys = append(w.keys, key)

	spent := 0
	switch {
	case w.rope != 0:
		w.climb(x, y, jump)
	case jump && y > 0 && w.fh != 0:
		w.fallFrom, w.fh = w.fh, 0
		w.vx, w.vy = 0, jumpDownSpeed
		spent = w.fall(x, y)
	case jump && w.fh != 0:
		w.jump(x)
		spent = w.fall(x, y)
	case jump && w.g.swim:
		w.vy = -swimSpeed * w.g.speed * swimStroke
		spent = w.fall(x, y)
	case w.fh != 0:
		w.walk(x)
	default:
		spent = w.fall(x, y)
	}
	if x != 0 {
		w.left = x < 0
	}
	if len(w.slide) > 0 {
		w.slip()
	}
	w.record(x, MoveTick-spent)
	if w.rope == 0 && y != 0 {
		w.grab(y, px, py)
	}

	if w.touch != nil && w.touches(*w.touch) {
		w.touched = true
	}
	// The client takes a touched portal to another map wherever the character comes into its box, walking, jumping or
	// knocked alike (UserLocal_Update 0x7A3623): the path up to there goes out, then the request for the portal.
	for _, p := range w.g.exits {
		if w.touches(p) {
			if len(w.path) > 0 {
				w.flush()
			}
			w.packets = append(w.packets, &request.Warp{Target: 0xFFFFFFFF, PortalName: p.Name, Position: p.Position})
			w.exited = &p
			break
		}
	}

	w.spent += MoveTick
	return w.spent <= w.limit && !w.out()
}

func (w *walker) leaves(chain int, x1, x2 float64, exit *wz.Portal) bool {
	for _, p := range w.g.exits {
		if exit != nil && exit.ID == p.ID {
			continue
		}
		lo, hi := max(min(x1, x2), float64(p.Position.X)-touchReach), min(max(x1, x2), float64(p.Position.X)+touchReach)
		if lo > hi {
			continue
		}
		y, ok := w.g.surface(chain, (lo+hi)/2)
		if ok && math.Abs(y-float64(p.Position.Y)) < touchReach {
			return true
		}
	}
	return false
}

func (w *walker) touches(p wz.Portal) bool {
	x, y := float64(p.Position.X), float64(p.Position.Y)
	return w.x >= x-touchReach && w.x < x+touchReach && w.y >= y-touchReach && w.y < y+touchReach
}

func (w *walker) out() bool {
	return w.exited != nil || w.g.tree != nil && w.y > float64(w.g.tree.Bounds.Bottom)+100
}

func (w *walker) jump(input int) {
	w.fh = 0
	w.vy = -jumpSpeed * w.g.jump
	if w.g.swim {
		w.vy *= swimJump
	}
	if input == 0 {
		return
	}
	dir, limit := float64(input), WalkSpeed*w.g.speed
	if limit*jumpBoost > dir*w.vx {
		w.vx += dir * limit * jumpBoost
	}
	if dir*w.vx > limit {
		w.vx = dir * limit
	}
}

func (w *walker) climb(x, y int, jump bool) {
	rope := w.g.findRopeByID(w.rope)
	if jump && x != 0 {
		w.rope = 0
		w.vx, w.vy = float64(x)*ropeJumpBoost*w.g.speed, -ropeJumpSpeed*w.g.jump
		return
	}
	w.y += float64(y) * climbStep
	switch {
	case y < 0 && w.y < float64(rope.Y1) && rope.UpperFloor:
		w.y, w.rope = float64(rope.Y1)-5, 0
	case y < 0 && w.y < float64(rope.Y1):
		w.y = float64(rope.Y1)
	case y > 0 && w.y > float64(rope.Y2):
		w.y, w.rope = float64(rope.Y2)+1, 0
	}
}

func (w *walker) grab(y int, px, py float64) {
	switch {
	case w.g.foot != nil:
	case w.fh == 0 && y < 0 && w.vy > 0:
		if rope, ok := w.g.findRope(px, py, w.x, w.y); ok {
			w.hold(rope)
		}
	case w.fh != 0 && y < 0:
		if rope, ok := w.g.findRope(w.x, w.y-20, w.x, w.y); ok {
			w.y = min(float64(rope.Y2), w.y)
			w.hold(rope)
		}
	case w.fh != 0 && y > 0:
		if rope, ok := w.g.findRope(w.x, w.y, w.x, w.y+10); ok && w.y <= float64(rope.Y1) && float64(rope.Y1) <= w.y+10 {
			w.y = float64(rope.Y1)
			w.hold(rope)
		}
	}
}

func (w *walker) hold(rope wz.LadderRope) {
	if w.riding() {
		w.g = w.g.foot
	}
	w.rope, w.fh, w.fallFrom, w.zmass = rope.ID, 0, 0, 0
	w.x, w.vx, w.vy, w.speed = float64(rope.X), 0, 0, 0
}

func (w *walker) flashUp(dir int) bool {
	if !w.step(dir, 0, true) {
		return false
	}
	for w.fh == 0 && w.rope == 0 && w.vy < 0 {
		if !w.step(dir, 0, false) {
			return false
		}
	}
	if w.fh == 0 && w.rope == 0 {
		w.flashJump()
	}
	return true
}

func (w *walker) flashJump() {
	if len(w.path) > 0 {
		w.flush()
	}
	w.packets = append(w.packets, &request.ActiveSkill{SkillID: w.g.flash, SkillLevel: uint8(w.g.flashLevel)})
	dir := 1.0
	if w.left {
		dir = -1
	}
	w.vx, w.vy = dir*w.g.flashX, w.g.flashY
	w.flashed = true
}

func (w *walker) teleport(dx, dy int) bool {
	for w.spent < w.ready {
		if !w.step(0, 0, false) {
			return false
		}
	}
	fh, x, y, ok := w.teleportLanding(dx, dy)
	if !ok {
		return false
	}
	if len(w.path) > 0 {
		w.flush()
	}
	w.packets = append(w.packets, &request.ActiveSkill{SkillID: w.g.teleport, SkillLevel: uint8(w.g.teleportLevel)})
	w.x, w.y, w.speed = x, y, 0
	w.stand(fh)
	stance := uint8(constant.StanceStandingRight)
	if w.left {
		stance++
	}
	pos := types.Point[int16]{X: int16(w.x), Y: int16(w.y)}
	w.packets = append(w.packets, &request.MovePlayer{Position: w.start, Bounds: types.Rect[int16]{Left: min(w.start.X, pos.X), Top: min(w.start.Y, pos.Y), Right: max(w.start.X, pos.X), Bottom: max(w.start.Y, pos.Y)}, Fragments: []dto.MoveFragment{
		&dto.TeleportMovement{BasicMovement: &dto.BasicMovement{Command: attrTeleport, Stance: stance}, Position: pos, Foothold: fh.ID},
	}})
	w.start = pos
	w.ready = w.spent + teleportGap
	return true
}

func (w *walker) hopsTo(dir int, x float64) bool {
	chain := w.g.chainOf[w.fh]
	walks := func(trial *walker) bool {
		for trial.fh != 0 && !trial.stopped(x) {
			if !trial.stride(x) {
				return false
			}
		}
		return trial.fh != 0 && w.g.chainOf[trial.fh] == chain
	}

	hop := w.trial()
	if !hop.flashUp(dir) {
		return false
	}
	for hop.fh == 0 && hop.rope == 0 {
		if !hop.step(dir, 0, false) {
			return false
		}
	}
	if hop.fh == 0 || w.g.chainOf[hop.fh] != chain || float64(dir)*(x-hop.x) < -stopSlack || !walks(hop) {
		return false
	}
	walk := w.trial()
	return !walks(walk) || hop.spent < walk.spent
}

func (w *walker) trial() *walker {
	trial := *w
	trial.path, trial.keys, trial.packets = slices.Clone(w.path), slices.Clone(w.keys), nil
	trial.strike, trial.final, trial.fire = nil, nil, nil
	return &trial
}

func (w *walker) teleportLanding(dx, dy int) (wz.Foothold, float64, float64, bool) {
	var fh wz.Foothold
	if w.fh == 0 || w.g.teleport == 0 {
		return fh, 0, 0, false
	}
	reach := w.g.teleportRange
	x, y := w.x+float64(dx)*reach, w.y
	var ok bool
	switch {
	case dx != 0:
		var top float64
		if fh, top, ok = w.g.below(x, w.y-teleportDrop, 0); !ok || top > w.y+teleportDrop {
			return fh, 0, 0, false
		}
		if under, low, found := w.g.below(x, w.y, 0); found && low <= w.y+teleportDrop && low-w.y < w.y-top {
			fh, top = under, low
		}
		y = top
	case dy > 0:
		if fh, y, ok = w.g.above(x, w.y+reach, w.y); !ok || fh.ID == w.fh {
			if fh, y, ok = w.g.below(x, w.y+reach, w.fh); !ok || y > w.y+2*reach {
				return fh, 0, 0, false
			}
		}
	default:
		if fh, y, ok = w.g.below(x, w.y-reach, 0); !ok || y >= w.y || fh.ID == w.fh {
			return fh, 0, 0, false
		}
		if _, between, found := w.g.below(x, y, fh.ID); found && between < w.y {
			return fh, 0, 0, false
		}
	}
	return fh, x, y, true
}

func (w *walker) footing() Footing {
	switch {
	case w.rope != 0:
		return OnRope
	case w.fh != 0:
		return OnFloor
	}
	return InAir
}

func (w *walker) knock(vx, vy float64) {
	if vx == 0 && vy == 0 {
		return
	}
	w.fh, w.rope, w.fallFrom = 0, 0, 0
	gain := func(v, push float64) float64 {
		switch {
		case push < 0 && v > push:
			return max(v+push, push)
		case push > 0 && v < push:
			return min(v+push, push)
		}
		return v
	}
	w.vx, w.vy = gain(w.vx, vx), gain(w.vy, vy)
}

func (w *walker) walk(input int) {
	const t = MoveTick / 1000.0
	fh := w.g.footholds[w.fh]
	force, limit := w.g.walkPower()
	push := float64(input) * force
	if conveyor := math.Abs(math.Trunc(fh.Force)); conveyor > 0 {
		switch {
		case input == 0:
			push, limit = fh.Force*force, limit*conveyor
		case float64(input)*fh.Force > 0:
			push, limit = push*2*conveyor, limit*2*conveyor
		default:
			push, limit = push*conveyorAgainst/conveyor, limit*conveyorAgainst/conveyor
		}
	}
	drag := w.g.walkDrag() / shoeMass * t
	speed := w.speed
	switch {
	case speed > limit:
		speed = max(speed-drag, limit)
	case speed < -limit:
		speed = min(speed+drag, -limit)
	}
	switch {
	case push > 0 && speed < limit:
		speed = min(speed+push/shoeMass*t, limit)
	case push < 0 && speed > -limit:
		speed = max(speed+push/shoeMass*t, -limit)
	case push == 0 && speed > 0:
		speed = max(speed-drag, 0)
	case push == 0 && speed < 0:
		speed = min(speed+drag, 0)
	}
	cos := float64(fh.X2-fh.X1) / math.Hypot(float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1))
	w.x += (w.speed + speed) / 2 * t * cos
	w.speed = speed

	for w.x > float64(fh.X2) || w.x < float64(fh.X1) {
		dir := cmp.Compare(w.x, float64(fh.X2))
		end, endY := fh.X2, fh.Y2
		if w.x < float64(fh.X1) {
			end, endY = fh.X1, fh.Y1
		}
		next, ok := w.g.joined(fh, dir)
		switch {
		case ok && next.Wall && min(next.Y1, next.Y2) < endY:
			w.x, w.speed = float64(end), 0
		case ok && !next.Wall:
			fh = next
		default:
			w.stand(fh)
			w.fh, w.y = 0, float64(endY)
			for _, wall := range w.g.query(min(float64(end), w.x), w.y, max(float64(end), w.x), w.y) {
				if wall.Wall && w.blocks(wall, float64(end), w.y, w.x, w.y) {
					w.x, w.speed, w.vx = float64(wall.X1)+math.Copysign(0.5, float64(end)-w.x), 0, 0
				}
			}
			return
		}
	}
	w.stand(fh)
}

func (w *walker) blocks(fh wz.Foothold, x0, y0, x, y float64) bool {
	return fh.X1 >= fh.X2 && (fh.ZMass == w.zmass || fh.ZMass == w.g.zmass) && w.g.crosses(fh, x0, y0, x, y)
}

func (w *walker) fall(input, vertical int) int {
	const t = MoveTick / 1000.0
	vx, vy := w.vx, w.vy
	switch {
	case w.g.swim:
		vx, vy = w.swim(input, vertical)
	case input != 0:
		limit := WalkSpeed / walkForce * floatDrag2 * w.g.fs
		force := 2 * floatDrag2 * w.g.fs / shoeMass * t
		if input > 0 && vx < limit {
			vx = min(vx+force, limit)
		}
		if input < 0 && vx > -limit {
			vx = max(vx-force, -limit)
		}
	default:
		drag := floatDrag2 * w.g.fs / shoeMass * t
		if vy < fallSpeed {
			drag *= floatCoefficient
		}
		if vx > 0 {
			vx = max(vx-drag, 0)
		} else {
			vx = min(vx+drag, 0)
		}
	}
	if !w.g.swim && vy < fallSpeed {
		vy = min(vy+gravityAcc*t, fallSpeed)
	}
	x := w.x + (w.vx+vx)/2*t
	y := w.y + (w.vy+vy)/2*t
	if mbr := w.g.mbr; w.g.tree != nil {
		switch {
		case x < float64(mbr.Left):
			x, vx = float64(mbr.Left), 0
		case x > float64(mbr.Right):
			x, vx = float64(mbr.Right), 0
		}
		if y < float64(mbr.Top) {
			y, vy = float64(mbr.Top), 0
		}
	}
	left, top, right, bottom := min(w.x, x), min(w.y, y), max(w.x, x), max(w.y, y)
	near := w.g.query(left, top, right, bottom)
	for _, fh := range near {
		if !w.blocks(fh, w.x, w.y, x, y) {
			continue
		}
		if fh.Wall {
			x, vx = float64(fh.X1)+math.Copysign(0.5, w.x-x), 0
		} else {
			y, vy = max(y, float64(fh.SurfaceY(int16(x)))+0.5), 0
		}
	}
	if x < left || x > right || y < top || y > bottom {
		near = w.g.query(min(w.x, x), min(w.y, y), max(w.x, x), max(w.y, y))
	}
	// A floor the move crosses from above catches the character on the way up as well, as one rising along a slope
	// it was thrown up (VecCtrl_CollideFootholds 0x7F8093 tests no speed, nor does its caller sub_7FB9A6).
	if fh, at, u, ok := w.g.landing(near, w.x, w.y, x, y, w.fallFrom); ok {
		// The client keeps of the speed it touches the floor with half the part along the floor, none if the side
		// key holds against it, and records the touch before it takes the floor, so the fall ends there at that
		// speed and others see no drop through the floor (VecCtrl_CollideFootholds 0x7F8904,
		// VecCtrl_SetFootholdOrRope 0x7F9379).
		length := math.Hypot(float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1))
		ux, uy := float64(fh.X2-fh.X1)/length, float64(fh.Y2-fh.Y1)/length
		along := ux*(w.vx+(vx-w.vx)*u) + uy*(w.vy+(vy-w.vy)*u)
		if float64(input)*along < 0 {
			along = 0
		} else {
			along /= 2
		}
		touch := int(MoveTick * u)
		w.x, w.y, w.vx, w.vy, w.speed = at, float64(fh.SurfaceY(int16(at))), along*ux, along*uy, along
		w.record(input, touch)
		w.stand(fh)
		return touch
	}
	w.x, w.y, w.vx, w.vy = x, y, vx, vy
	return 0
}

func (w *walker) swim(input, vertical int) (float64, float64) {
	const t = MoveTick / 1000.0
	drag := floatDrag1 * w.g.fs / shoeMass * t
	force := swimForce / shoeMass * t
	limit := swimSpeed * w.g.speed
	vx, vy := w.vx, w.vy
	switch {
	case vx > limit:
		vx = max(vx-drag, limit)
	case vx < -limit:
		vx = min(vx+drag, -limit)
	}
	switch {
	case input > 0 && vx < limit:
		vx = min(vx+force, limit)
	case input < 0 && vx > -limit:
		vx = max(vx-force, -limit)
	case input == 0 && vx > 0:
		vx = max(vx-drag, 0)
	case input == 0 && vx < 0:
		vx = min(vx+drag, 0)
	}

	switch {
	case vy > limit:
		vy = max(vy-drag, limit)
	case vy < -limit:
		vy = min(vy+drag, -limit)
	}
	sink, rise := limit, force
	switch {
	case vertical < 0:
		sink, rise = limit*swimHover, force/2
	case vertical > 0:
		sink, rise = limit*swimDive, force/2
	}
	if vy < sink {
		vy = min(vy+rise, sink)
	} else {
		vy = max(vy-force, sink)
	}
	return vx, vy
}

func (g *routeMap) reach() float64 {
	rise := jumpSpeed * g.jump
	return rise*rise/(2*gravityAcc) + 13
}

func (g *routeMap) walkPower() (float64, float64) {
	force, limit := walkForce*g.fs, WalkSpeed*g.speed
	if g.swim {
		return force * swimSpeedDec, limit * swimSpeedDec
	}
	return force, limit
}

func (g *routeMap) walkDrag() float64 {
	friction := min(max(g.fs, minFriction), maxFriction)
	if friction < 1 {
		friction /= 2
	}
	return friction * walkDrag
}

func (w *walker) stand(fh wz.Foothold) {
	length := math.Hypot(float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1))
	w.fh, w.fallFrom, w.zmass = fh.ID, 0, fh.ZMass
	w.y = float64(fh.SurfaceY(int16(w.x)))
	w.vx = w.speed * float64(fh.X2-fh.X1) / length
	w.vy = w.speed * float64(fh.Y2-fh.Y1) / length
}

func (w *walker) record(x, duration int) {
	var stance uint8
	switch rope := w.g.findRopeByID(w.rope); {
	case w.rope != 0 && rope.Ladder:
		stance = constant.StanceLadderRight
	case w.rope != 0:
		stance = constant.StanceRopeRight
	case w.fh != 0 && w.busy > -MoveTick:
		stance = constant.StanceAttackRight
	case w.fh != 0 && x != 0:
		stance = constant.StanceWalkRight
	case w.fh != 0:
		stance = constant.StanceStandingRight
	default:
		stance = constant.StanceJumpRight
	}
	if w.left {
		stance++
	}
	attr := uint8(attrNormal)
	switch {
	case w.flashed:
		attr, w.flashed = attrFlashJump, false
	case w.fallFrom != 0:
		attr = attrJumpDown
	}
	fh := w.fh
	if w.rope != 0 {
		fh = -w.rope
	}
	w.held = fh
	f := pathFragment{attr: attr, x: int16(w.x), y: int16(w.y), vx: int16(w.vx), vy: int16(w.vy), fh: fh, fallFrom: w.fallFrom, stance: stance, duration: int16(duration)}
	if n := len(w.path); n > 0 {
		last := w.path[n-1]
		if last.attr == f.attr && last.fh == f.fh && last.fallFrom == f.fallFrom && last.stance == f.stance &&
			cmp.Compare(last.vx, 0) == cmp.Compare(f.vx, 0) && cmp.Compare(last.vy, 0) == cmp.Compare(f.vy, 0) {
			f.duration += last.duration
			w.path = w.path[:n-1]
		}
	}
	w.path = append(w.path, f)

	w.elapsed += duration
	if w.elapsed >= moveFlush {
		w.flush()
	}
}

func (w *walker) flush() {
	pkt := &request.MovePlayer{Position: w.start, KeyStates: w.keys, Bounds: types.Rect[int16]{Left: w.start.X, Top: w.start.Y, Right: w.start.X, Bottom: w.start.Y}}
	for _, f := range w.path {
		basic := &dto.BasicMovement{Command: f.attr, Stance: f.stance}
		pos := types.Vector2[int16]{X: f.x, Y: f.y}
		vel := types.Vector2[int16]{X: f.vx, Y: f.vy}
		switch f.attr {
		case attrJumpDown:
			pkt.Fragments = append(pkt.Fragments, &dto.JumpDownMovement{BasicMovement: basic, Position: pos, Velocity: vel, Foothold: f.fh, FallFoothold: f.fallFrom, Duration: f.duration})
		case attrFlashJump:
			// The client writes a relative move as the speed it starts at (MovePath_EncodeElements 0x5C75AF).
			pkt.Fragments = append(pkt.Fragments, &dto.RelativeLifeMovement{BasicMovement: basic, Position: vel, Duration: f.duration})
		default:
			pkt.Fragments = append(pkt.Fragments, &dto.AbsoluteLifeMovement{BasicMovement: basic, Position: pos, Velocity: vel, Foothold: f.fh, Duration: f.duration})
		}
		pkt.Bounds.Left, pkt.Bounds.Right = min(pkt.Bounds.Left, f.x), max(pkt.Bounds.Right, f.x)
		pkt.Bounds.Top, pkt.Bounds.Bottom = min(pkt.Bounds.Top, f.y), max(pkt.Bounds.Bottom, f.y)
	}
	w.packets = append(w.packets, pkt)
	last := w.path[len(w.path)-1]
	w.start = types.Point[int16]{X: last.x, Y: last.y}
	w.path, w.keys, w.elapsed = nil, nil, 0
}
