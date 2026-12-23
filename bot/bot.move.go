package bot

import (
	"cmp"
	"maps"
	"math"
	"runtime"
	"slices"
	"sync"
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
	// The client steps its physics every 30 ms and sends the local user's path every 500 ms.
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

	// teleportDrop is how far above or below its point a teleport across finds a floor (UserLocal_TeleportInField
	// 0x7AD9DD).
	teleportDrop = 80.0
	// teleportGap is how long after a teleport the next goes at the earliest: the skill is a request the client sends
	// one at a time, 300 ms apart (Skill_SendGenericPacket 0x7BFD9D).
	teleportGap = 300

	// The up key takes a portal whose box holds the character: 20 px to either side and 50 px above and below it
	// (PortalList_FindAt 0x602909, UserLocal_TryPortal 0x7A54B1). A touched portal's box is 50 px every way
	// (PortalList_FindTouched 0x6029B9).
	portalReachX = 20.0
	portalReachY = 50.0
	touchReach   = 50.0

	// The client puts a character that comes through a portal 10 px above the portal it comes out of, and lets it
	// land (UserLocal_TeleportInField 0x7AD9DD).
	portalLift = 10.0

	// runUp is how far the bot runs before a run jump. A jump is aimed at a floor up to leapDrop below its takeoff
	// and at a rope up to ropeDrop below it, from takeoffs takeoffStep apart.
	runUp       = 40.0
	leapDrop    = 200.0
	ropeDrop    = 600.0
	takeoffStep = 4.0

	// plainLeaps is how many leaps of a graph fly without a turn: standing, running, and straight up.
	plainLeaps = 3

	// ropeReach is how far to either side of the character a rope is caught, and edgeInset how far inside the end of
	// a floor the bot walks to, a little more than it stops off its mark.
	ropeReach = 10.0
	edgeInset = stopSlack + 1

	// stopSlack is how far off its mark the bot stops when it walks or climbs there.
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
)

// moveAction is one step of a route. It starts at x on a foothold chain, or at y on rope for the rope actions; a
// run jump runs from x and jumps at takeoff. dir is the side key, or the up or down key of a grab or a teleport (rise
// tells which a teleport takes); a jump holds the
// other side key for its first turn ticks in the air, which cuts it short; catch holds up in the air to catch a rope.
// A portal action enters portal, standing under it.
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

// innerPortal leads from the portal named name at from to the portal of the same map at to.
type innerPortal struct {
	name     string
	from, to types.Point[int16]
}

// moveEdge leaves a route node by act and ends at at in node to (x on a chain, y on a rope) after cost ms.
type moveEdge struct {
	act  moveAction
	to   int
	at   float64
	cost float64
	// fragile marks a jump off a rope that lands where a hit from the floor before it pushes the character back off.
	fragile bool
	// flight are the points the move leaves the character at in the air, where a hit finds it as at the end of a
	// move it sent, with what a hit there costs the move.
	flight func() []flightPoint
}

// flightPoint is a point of a move in the air, the ms the character flies around it, and the least time a hit there
// loses: none where the push still lands the character where the move goes, else the climb and walk back from where it
// lands. lost marks a push that throws it below every floor.
type flightPoint struct {
	at   types.Point[int16]
	time float64
	knockCost
}

// knockCost is what the push of a hit costs a character: the time it loses getting back to where it was going from
// where the push leaves it, or lost where the push throws it below every floor. flight is the ms the push keeps it in
// the air, where it lands on its own floor as well: a hunt loses them to each blow, a walk goes on through them.
type knockCost struct {
	loss   float64
	lost   bool
	flight float64
}

// durations are the way back and the flight of c, and false where c is lost (Fall).
func (c knockCost) durations() (back, flight time.Duration, ok bool) {
	return time.Duration(c.loss * float64(time.Millisecond)), time.Duration(c.flight * float64(time.Millisecond)), !c.lost
}

// knockSides is what the push of a hit costs a character at a point, the push to the left and the push to the right: a
// hit pushes the character away from the mob that lands it (UserLocal_SetDamaged 0x7ADF5D).
type knockSides [2]knockCost

// side is the cost of the push to the left, or to the right.
func (s knockSides) side(left bool) knockCost {
	if left {
		return s[0]
	}
	return s[1]
}

// worse is the cost of a push either way, where the side of the mob is not known: the more of the two.
func (s knockSides) worse() knockCost {
	return knockCost{loss: max(s[0].loss, s[1].loss), lost: s[0].lost || s[1].lost, flight: max(s[0].flight, s[1].flight)}
}

// and is what c and o cost together.
func (c knockCost) and(o knockCost) knockCost {
	return knockCost{loss: c.loss + o.loss, lost: c.lost || o.lost, flight: c.flight + o.flight}
}

// gauntlet is a stretch of a way under the mobs' fire: the strikes to expect on it at the points where one throws the
// character off the way, and the ms those lose in all (Fire).
type gauntlet struct {
	strikes, loss float64
	lost          bool
}

// pass adds the ms the character spends at p, where the push of a hit costs it c, under the fire it meets there after ms
// from now.
func (g *gauntlet) pass(fire Fire, p types.Point[int16], after, ms float64, c knockCost) {
	if !c.lost && c.loss == 0 {
		return
	}
	g.add(fire(p, after).Rate*ms, c)
}

// grab adds the strikes on their way to p when the character takes hold of a rope there, where the push of a hit costs
// it c: no mob starts an attack on a character that holds a rope, so only those started before it took hold land.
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

// hopeless is the ms a stretch costs at most: longer than any other way on a map takes.
const hopeless = 3600 * 1000

// cost is what the stretch costs on average. A character struck off it gets back and tries again until it passes with no
// strike, which happens once in e^strikes tries, so it loses the way back e^strikes - 1 times.
func (g gauntlet) cost() knockCost {
	if g.strikes == 0 {
		return knockCost{}
	}
	return knockCost{loss: min(math.Expm1(g.strikes)*g.loss/g.strikes, hopeless), lost: g.lost}
}

// routeNode is a stretch of a foothold chain from lo to hi in x, or of a rope (chain -1) from lo to hi in y.
type routeNode struct {
	chain  int
	rope   wz.LadderRope
	lo, hi float64
	// exit is the touched portal a node out of the map stands for: an action or a walk that comes into its box ends there.
	exit *wz.Portal
}

type footholdChain struct {
	footholds   []wz.Foothold
	left, right float64
	top, bottom float64
	// heights are the heights of the floor by the pixel from left.
	heights []int16
}

// leap is a way to jump off a floor toward a side (dir 1; 0 straight up) and its flight, where each tick has the
// character from its takeoff with nothing in the way.
type leap struct {
	run       bool
	dir, turn int
	// flight rises up to its point apex and falls from there.
	flight []leapPoint
	apex   int
}

type leapPoint struct{ x, y float64 }

// falls is the first tick after the top of the flight the leap is y below its takeoff at, or lower.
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

// routeMaps keeps the route graph of each map, speed, and jump while a bot walks by it: the bot holds its graph
// (Bot.graph), the cache only finds it for the next bot of the same key, and a graph no bot holds goes. Suites walk
// from their own actors, so the cache and each graph take a lock.
var routeMaps = &routeCache{maps: make(map[routeKey]weak.Pointer[routeMap])}

type routeCache struct {
	mu   sync.Mutex
	maps map[routeKey]weak.Pointer[routeMap]
}

// routeKey is a map walked at a speed and jump, and with the Flash Jump learned at its level; where a jump lands
// differs with them, so each has its own graph.
type routeKey struct {
	mapID       uint32
	speed, jump int
	flash       uint32
	flashLevel  int
	// teleport is the Teleport the character takes, 0 without one, at its level and how far it goes.
	teleport      uint32
	teleportLevel int
	teleportRange int
}

func (c *routeCache) find(key routeKey, m *wz.Map) *routeMap {
	g := c.hold(key)
	g.built.Do(func() { g.build(m) })
	return g
}

// hold is the graph of key, not built yet when no bot held it: building one is slow, and the bots on other maps go on
// meanwhile.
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

// forget drops the key of a graph no bot held any more, unless another graph took its place.
func (c *routeCache) forget(key routeKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maps[key].Value() == nil {
		delete(c.maps, key)
	}
}

// travels keeps what a forecast asked of a map's route graph after the graph goes, the walks between its points
// (Walks) and the falls from them (Falls): a forecast asks the same of the same points at each choice of ground,
// and by then the graph of a map no bot stands on is gone.
var travels = &travelCache{rows: make(map[rowKey]map[types.Point[int16]]travelTime), falls: make(map[fallKey]knockSides)}

type travelCache struct {
	mu sync.Mutex
	// rows are the walks from one point of a map to each of the points a forecast asked of it; a row, once kept, does
	// not change.
	rows  map[rowKey]map[types.Point[int16]]travelTime
	falls map[fallKey]knockSides
}

// rowKey is the walks on the route graph of a key from one point of its map.
type rowKey struct {
	route routeKey
	from  types.Point[int16]
}

type travelTime struct {
	time time.Duration
	ok   bool
}

// fallKey is a point of the map of a key where a hit finds the character.
type fallKey struct {
	route routeKey
	at    types.Point[int16]
}

// routeMap is the route graph of one map. An edge is found the first time a search leaves its node, by trying the
// action on a walker, so a search holds mu.
type routeMap struct {
	mu        sync.Mutex
	built     sync.Once
	key       routeKey
	tree      *types.QuadTreeNode[int16, wz.Foothold]
	footholds map[int16]wz.Foothold
	ropes     []wz.LadderRope
	portals   []innerPortal
	// exits are the touched portals the client takes a character out of the map through, in the order it looks.
	exits []wz.Portal
	// exitNodes are the nodes of the exits, by portal id.
	exitNodes map[uint8]int
	fs        float64
	speed     float64
	jump      float64
	swim      bool
	// flash is the Flash Jump the character takes in the air, 0 without one, and the speed it flies on at.
	flash          uint32
	flashLevel     int
	flashX, flashY float64
	// flashReach and flashTime are how far a Flash Jump taken running carries the character over level ground and
	// how long it is in the air, 0 without the skill (flashHop).
	flashReach, flashTime float64
	// teleport is the Teleport the character takes from a floor, 0 without one, its level, and how far it goes.
	teleport      uint32
	teleportLevel int
	teleportRange float64
	// zmass is the map's own group, the lowest that holds footholds: its walls and ceilings stop everyone
	// (VecCtrl_CollideFootholds 0x7F8093, set at 0x86C500).
	zmass int16
	// mbr is where the client holds a character in the air (VecCtrl_ClampToMBR 0x7F9011).
	mbr        types.Rect[int]
	waterCuts  map[int]bool
	chains     []footholdChain
	chainOf    map[int16]int
	nodes      []routeNode
	chainNodes [][]int
	ropeNodes  map[int16][]int
	links      map[int][]moveEdge
	// leaps are the jumps the character has at its speed and jump (flights), and catches the same with the up key held,
	// which in water slows the sinking and so carries farther.
	leaps, catches []leap
	// falls caches fall by point, as the graph's edges are.
	falls map[types.Point[int16]]knockSides
}

// build makes the graph of m for a character of the speed and jump of its key, which the client turns into factors of
// its walk, swim, and jump by a hundredth.
func (g *routeMap) build(m *wz.Map) {
	key := g.key
	g.fs, g.speed, g.jump = 1, float64(key.speed)/100, float64(key.jump)/100
	g.waterCuts, g.footholds, g.chainOf = make(map[int]bool), make(map[int16]wz.Foothold), make(map[int16]int)
	g.exitNodes = make(map[uint8]int)
	g.ropeNodes, g.links, g.falls = make(map[int16][]int), make(map[int][]moveEdge), make(map[types.Point[int16]]knockSides)
	// Flash Jump flies 350 px/s across and 250 px/s up, 40 and 20 more for every 4 levels of it
	// (UserLocal_TryFlashJump 0x7BEBC4).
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
}

// flashHop plays a Flash Jump taken running, before the graph has its floors: how far it carries the character back
// down to the height it jumped from, and in how many ms.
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

// flights plays every leap, with grab as the up key, before the graph has its floors: a walker jumping where nothing
// stops it flies as the trials do, whatever the map's friction or water makes of it. The turned leaps follow the
// plainLeaps, from the one that carries farthest to the one that comes down where it took off.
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

// leapEdges are the jumps from node n to each floor and rope about it. The flight of each leap tells what it comes to
// first from every takeoff along the node (meets): a floor it comes down on, or, with the up key held, a rope it falls
// past. The leap is tried from the middle of the longest stretch that comes to the floor or rope, then outward, as a
// wall on the way can take some of it. One no leap comes to as it flies, as a short floor every leap carries over
// from all of the node, is reached by turning in the air, by the turn that leaves the longest stretch.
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
	// A jump to a floor leaves the up key alone, which would catch a rope on the way; in water, where the key slows the
	// sinking, it carries to floors as well.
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

// stretch is a run of takeoffs from lo to hi a leap toward dir comes to one floor or rope from.
type stretch struct {
	lo, hi float64
	run    bool
	dir    int
	turn   int
}

// stretches is the longest stretch of node n the leap comes to each of floors and ropes from, to either side, other
// than the node's own floor.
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

// runs is where on chain a run toward dir can end in a jump: past its run-up, and short of the end by the tick the
// running bot passes its takeoff in, which would carry it off the floor.
func (g *routeMap) runs(chain, dir int) (float64, float64) {
	span := &g.chains[chain]
	_, limit := g.walkPower()
	tick := limit * MoveTick / 1000
	if dir > 0 {
		return span.left + edgeInset + runUp, span.right - tick
	}
	return span.left + tick, span.right - edgeInset - runUp
}

// meets is which of floors and ropes the leap off x on chain toward dir comes to first, falling; false for none.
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

// about are the floors, its own with them, and the ropes a leap from node n can come to: those it neither flies past
// nor rises short of, nor has all under its own floor.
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
		// No leap carries farther than the running one with the up key held.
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

// edges are the actions that leave node n for another chain or rope, each kept only when a trial shows where it
// ends.
func (g *routeMap) edges(n int) []moveEdge {
	if links, ok := g.links[n]; ok {
		return links
	}
	if g.nodes[n].chain < 0 {
		g.ropeEdges(g.nodes[n].rope.ID)
		return g.links[n]
	}
	var links []moveEdge
	for _, act := range g.actions(n) {
		if e, ok := g.try(n, act); ok {
			links = append(links, e)
		}
	}
	links = append(links, g.leapEdges(n)...)
	g.links[n] = links
	return links
}

// ropeEdges finds the edges of every node of the rope at once. A player jumps off a rope from high enough to land
// well onto the floor beside it, where a mob before it pushes it back without throwing it off; a jump that lands at
// the floor's end goes only where no jump from higher up lands better on that floor.
func (g *routeMap) ropeEdges(rope int16) {
	nodes := g.ropeNodes[rope]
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
		var links []moveEdge
		for _, e := range found[i] {
			if !e.fragile || !sturdy[g.nodes[e.to].chain] {
				links = append(links, e)
			}
		}
		g.links[n] = links
	}
}

// actions are the moves worth trying from node n: on a rope, stepping off its top or bottom and jumping off to
// either side; on a chain, jumps from its middle and ends, which fall to floors deeper than leapEdges aims at, a jump
// down, walking off its ends, and grabbing ropes at hand.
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
		// A player jumps off the very top of a rope as well, to reach a ledge beside it.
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
	// A node is a stretch of floor shorter than a teleport goes, so one from its middle each way does.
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
	// A touched portal over the floor is walked into, or jumped into where it hangs out of reach. Every node of the floor
	// has the way, as a walk to the node nearest the portal can end in the box already.
	for _, p := range g.exits {
		px, py := float64(p.Position.X), float64(p.Position.Y)
		x := g.inside(node.chain, px)
		if floor, ok := g.surface(node.chain, x); ok && math.Abs(x-px) < touchReach && floor > py-touchReach && floor < py+touchReach+reach {
			acts = append(acts, moveAction{kind: moveJump, x: x})
		}
	}
	return acts
}

// try carries out act on walkers standing at its start and as far to either side as the bot stops off where it walks
// or climbs to; the edge holds only when all of them end on the same chain or rope, or in the same touched portal out of
// the map. A run jump leaves where the
// running bot passes its takeoff, wherever it started, so the takeoff stays.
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
		// The bot lands with speed that can carry it off a short floor, so the action leads where it comes to rest.
		rests := trial.do(at) && (trial.fh == 0 || trial.walkTo(trial.x) && trial.land())
		if !rests && trial.exited == nil {
			return moveEdge{}, false
		}
		to := trial.node()
		if to < 0 {
			return moveEdge{}, false
		}
		dest := g.nodes[to]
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

// flight is where the fragments the walker recorded leave the character in the air on its way to dest, where it
// ends, and what a hit at each costs. The costs are found the first time a walk weighs a hit on the move: a search
// that weighs none, as one across the world or over a map the bot forecasts, never plays the pushes.
func (g *routeMap) flight(w *walker, dest routeNode) func() []flightPoint {
	var points []flightPoint
	for _, pkt := range w.packets {
		move, ok := pkt.(*request.MovePlayer)
		if !ok {
			continue
		}
		for _, frag := range move.Fragments {
			if f, ok := frag.(*dto.AbsoluteLifeMovement); ok && f.Foothold == 0 {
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

// hitLoss is the time the hits of the mobs that strike the character flying through flight cost the move, as fire tells.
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

// estimate is a lower bound of the ms from at in node n to the target: no move crosses faster than a jump off a
// rope sideways, a fall down, or a jump up.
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

// floorTime is how long, in ms, the character takes to cross d px of a floor: walking, or with Teleport or Flash Jump,
// teleporting or jumping as far as one carries at a time and walking the rest (walker.walkTo).
func (g *routeMap) floorTime(d float64) float64 {
	rate := WalkSpeed * g.speed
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

// below finds the foothold a fall at x from y lands on, passing through skip as a jump down does.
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

// above is the floor whose surface at x is the nearest at or over y and under floor, a foothold that runs left to
// right (sub_86CC50, which UserLocal_TeleportInField asks for the floor a teleport down lands on).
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

// inside is x pulled back from the ends of the chain: a walk stops a few pixels off its mark, so nothing the bot
// walks to sits at the very end of a chain, where it would step off.
func (g *routeMap) inside(chain int, x float64) float64 {
	span := g.chains[chain]
	if span.right-span.left < 2*edgeInset {
		return (span.left + span.right) / 2
	}
	return min(max(x, span.left+edgeInset), span.right-edgeInset)
}

// findRope finds the first rope within ropeReach of the x range whose span meets the y range, as the client searches.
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

// fall is what a hit pushing to the left and one pushing to the right, the push of a touch (HitPush), each cost a
// character standing at p, or holding the rope there: its flight, and the walk back to p from where it comes down off
// that floor or rope; lost where no route gets back from there.
func (g *routeMap) fall(p types.Point[int16]) knockSides {
	if c, ok := g.falls[p]; ok {
		return c
	}
	var sides knockSides
	home, on := walkerAt(g, p).ground()
	if !on {
		fh, _, ok := g.below(float64(p.X), float64(p.Y), 0)
		if !ok {
			sides = knockSides{{lost: true}, {lost: true}}
			g.falls[p] = sides
			return sides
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
	g.falls[p] = sides
	return sides
}

// knock is what the push of a touch from either side costs a character flying through p on its way to home: nothing
// where it comes down on home, else the time to get back to to from where it does, the most of the two ways. A flight
// prices the way back by its height and width alone: the routes back are a search of the graph whose edges this
// flight is part of.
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

// knocked is where the push of a touch toward dir (-1 left, 1 right) throws a character at p: on the floor or rope it
// comes down on, false where it comes down on none.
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

// chain is the run of footholds a walk follows from id both ways, without a wall or a gap. A link that holds only
// one way, as some maps have, ends the chain: the walk across it goes one way only.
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

// crosses reports a move from (x0, y0) to (x1, y1) passing through fh from its blocking side, as the client tests a
// fall: from above for ground, from below for a ceiling, and from one side for a wall, by the way it runs.
func (g *routeMap) crosses(fh wz.Foothold, x0, y0, x1, y1 float64) bool {
	ax, ay, bx, by := float64(fh.X1), float64(fh.Y1), float64(fh.X2), float64(fh.Y2)
	from := (bx-ax)*(y0-ay) - (by-ay)*(x0-ax)
	to := (bx-ax)*(y1-ay) - (by-ay)*(x1-ax)
	if from > 0 || to < 0 || from == 0 && to == 0 {
		return false
	}
	return ((x1-x0)*(ay-y0)-(y1-y0)*(ax-x0))*((x1-x0)*(by-y0)-(y1-y0)*(bx-x0)) <= 0
}

// joined is the foothold fh links to on the dir side when it starts where fh ends there; a wall counts.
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

// walker steps a character like the client's vector controller and keeps the move packets the client would send.
type walker struct {
	g *routeMap
	// flashed marks the tick the character took its Flash Jump in, which the path records as a move of its own.
	flashed  bool
	x, y     float64
	vx, vy   float64
	speed    float64
	fh       int16
	fallFrom int16
	zmass    int16
	rope     int16
	left     bool
	spent    int
	limit    int
	start    types.Point[int16]
	path     []pathFragment
	elapsed  int
	keys     []uint8
	packets  []Outbound
	// touch is the touched portal the walk goes to, and touched whether the character came into its box.
	touch   *wz.Portal
	touched bool
	// exited is the touched portal the client took the character out of the map through, where the walk ended.
	exited *wz.Portal
	strike Striker
	fire   Fire
	busy   int
	// slide is what is left of the slide of the last attack, a tick at a time.
	slide []Slip
	// final makes the Final Attack of the last attack, finalIn ms from now; nil where none follows it.
	final   Striker
	finalIn int
	// held is the foothold, or the rope's id negated, the last recorded fragment has the character on.
	held int16
	// ready is the time spent when the next teleport may go.
	ready int
	// misled are the actions of the move under way that did not take the bot where their trials did, from the node
	// it took them on; the route search leaves them out.
	misled map[routeAttempt]bool
}

// routeAttempt is an action taken from a node of the route graph.
type routeAttempt struct {
	node int
	act  moveAction
}

// Fire is the fire of the mobs at a point the character gets to after ms from now (Shots): a mob walks on meanwhile. A
// strike throws the character off a rope, and off a floor where the push carries it past its end, and the route search
// prices the way back (gauntlet). No mob starts an attack on a character that holds a rope, so a climb meets only the
// strikes on their way where it takes hold.
type Fire func(at types.Point[int16], after float64) Shots

// Shots is the fire at a point: how many times a ms the mobs strike the character there, how many of their strikes are
// on their way there, and the HP and MP their strikes take a ms.
type Shots struct {
	Rate, Aloft, HP, MP float64
}

// Striker decides at a tick of a planned walk whether the character attacks from where it stands then, facing the
// way it faces, on a floor or in the air: flight is how long it flies on before it lands, 0 on a floor. fall is what a
// hit there costs it, as Bot.Fall tells.
type Striker func(at types.Point[int16], left bool, flight time.Duration, fall Fall) (Strike, bool)

// Fall is the way back and the flight from where a hit pushing to the left, or to the right, throws a character at a
// point, ok false where it comes down on no floor it gets back from.
type Fall func(left bool) (back, flight time.Duration, ok bool)

// Strike is an attack a walk makes: its packet and the action's time. The client gives the action the arrow keys'
// place, so the character stops on a floor and flies on in the air (VecCtrlUser_ReadInput 0x809EF5), and starts no jump
// until the action ends (UserLocal_TryJump 0x7A3EC6). Final makes the Final Attack that follows it after FinalAfter,
// wherever the character is by then; it is nil where none does. Slide is how the client moves the character a tick at
// a time from the attack on, none for most attacks.
type Strike struct {
	Packet     Outbound
	Action     time.Duration
	Final      Striker
	FinalAfter time.Duration
	Slide      []Slip
}

// Slip is a tick of the slide an attack gives the character (UserLocal_TickSkillSlide 0x7A5D1B): it moves X along x
// onto the nearer floor within Reach below or above, and the slide ends where there is neither.
type Slip struct {
	X, Reach int
}

// newWalker starts a walk at from on what the character holds there as its last move sent it: the floor on, the rope
// -on, or nothing in the air. A rope crosses floors, so where it stands does not tell which it holds. In the air the
// walls and ceilings of the group of stood, the floor it last stood on, stop it, as they stop a jump of the walk.
func newWalker(g *routeMap, from types.Point[int16], on, stood int16) *walker {
	w := &walker{g: g, x: float64(from.X), y: float64(from.Y), limit: moveLimit, start: from}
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

// walkerAt puts a walker at a point no character stands at yet: on the floor there, or else holding the rope there.
// A bot that comes into a map stands at its portal, where the client put it above the portal and let it land, so a
// floor up to that lift over the point holds it as well.
func walkerAt(g *routeMap, from types.Point[int16]) *walker {
	on := int16(0)
	if fh, top, ok := g.below(float64(from.X), float64(from.Y)-portalLift, 0); ok && top-float64(from.Y) <= 5 {
		on = fh.ID
	} else if rope, ok := g.findRope(float64(from.X), float64(from.Y), float64(from.X), float64(from.Y)); ok && rope.X == from.X {
		on = -rope.ID
	}
	return newWalker(g, from, on, 0)
}

// enter takes the bot to a portal of the map and asks for it there, as the client does with the up key. A touched
// portal goes off once the character is in its box, in the air as well: the walk ends there, and a bot that stands
// under the box out of its reach jumps into it.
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
	w.packets = append(w.packets, &request.Warp{Target: 0xFFFFFFFF, PortalName: p.Name})
	return true
}

// moveTo takes the bot to target (follow). A target is reached
// where the up key would take a portal drawn there: on the floor nearest it within the portal box's height, like an
// NPC or a portal drawn above the floor, or else on a rope, or at a rope's top just under it, where the bot stops
// holding it.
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

// follow takes the bot to (tx, ty) in node goal along the cheapest route of walks, jumps, drops, climbs, and portals of
// the map, searching again after each action, then lets the client's last half second of path go out. A walk to a
// touched portal out of the map ends false once the client takes it (exited).
func (w *walker) follow(goal int, tx, ty float64) bool {
	end := w.g.nodes[goal]

	// An action can keep landing somewhere its trials did not, as on conveyors where the bot never stands still or off
	// a rope's very top: the second time it does, the route search leaves it out and finds another way.
	missed := make(map[routeAttempt]int)
	w.misled = make(map[routeAttempt]bool)
	// The route is followed to its end and searched again only where an action lands elsewhere than its trial did: it
	// priced the mobs on its way for when it gets to them, and one searched anew after each action turns back and forth
	// between two ways that cost it much the same.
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

// goal is the node the route to (tx, ty) ends in and the height it ends at there: of the floors from the portal box's
// height over the point to under below it, the one nearest the point, so a point on a floor is reached there and not
// on a floor just above it; or else a rope there.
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

// timeTo is how long the walk from where the walker is takes to pos with no mob in the way, by A* to the node pos is
// in; false where none gets there.
func (w *walker) timeTo(pos types.Point[int16]) (time.Duration, bool) {
	tx := float64(pos.X)
	goal, ty, ok := w.g.goal(tx, float64(pos.Y), portalReachY)
	if !ok {
		return 0, false
	}
	labels, ok := w.search(func(n int, at float64) float64 { return w.g.estimate(n, at, tx, ty) }, func(n int) bool { return n == goal })
	if !ok {
		return 0, false
	}
	return w.g.walkTime(labels, pos)
}

// plan searches the route graph by A* from where the bot is to goal and returns the actions of the route in order;
// moving along the same chain or rope between nodes needs none. No route gets there when it returns none.
func (w *walker) plan(goal int, tx, ty float64) []routeStep {
	labels, ok := w.search(func(n int, at float64) float64 { return w.g.estimate(n, at, tx, ty) }, func(n int) bool { return n == goal })
	if !ok {
		return nil
	}
	var route []routeStep
	for l := labels[goal]; l != nil; l = l.prev {
		if l.act != nil {
			route = append(route, *l.act)
		}
	}
	slices.Reverse(route)
	return route
}

// routeStep is an action of a route with the floor or rope it leads to.
type routeStep struct {
	routeAttempt
	to ground
}

// routeLabel is the cheapest way the route search found to a node: the node, its cost in ms, where in the node it
// arrives, the label it came from and the action that took it here, nil for a walk along the same chain or rope.
type routeLabel struct {
	node     int
	cost, at float64
	// hits is the part of cost the hits of the mobs on the way lose (gauntlet).
	hits float64
	// exposed is whether a mob strikes the character on the route where a hit throws it below every floor: a route that
	// is not beats any that is, however long. A hit that leaves it on a floor or a rope costs the route the time it loses
	// getting back (gauntlet).
	exposed bool
	prev    *routeLabel
	act     *routeStep
}

// beats reports whether a route to a node labelled l is better than one labelled o: unexposed first, then cheaper.
func (l *routeLabel) beats(o *routeLabel, lf, of float64) bool {
	if l.exposed != o.exposed {
		return !l.exposed
	}
	return lf < of
}

// search walks the route graph from where the bot is, cheapest first as estimate guides it, until stop takes a node
// it reaches; false where it reaches none such. With no estimate and no stop it costs every node it can reach.
func (w *walker) search(estimate func(n int, at float64) float64, stop func(n int) bool) (map[int]*routeLabel, bool) {
	start := w.node()
	labels := map[int]*routeLabel{start: {node: start, at: w.x}}
	if w.rope != 0 {
		labels[start].at = w.y
	}
	open := []int{start}
	done := make(map[int]bool)
	// Where the walk has come to when it searches, a mob has walked on for the time spent so far as well.
	spent := float64(w.spent)
	for {
		if len(open) == 0 {
			return labels, false
		}
		at, best, bestF := 0, (*routeLabel)(nil), math.Inf(1)
		for i, n := range open {
			l := labels[n]
			if f := l.cost + estimate(n, l.at); best == nil || l.beats(best, f, bestF) {
				at, best, bestF = i, l, f
			}
		}
		cur, l := open[at], best
		if stop(cur) {
			return labels, true
		}
		open = slices.Delete(open, at, at+1)
		done[cur] = true

		rate := WalkSpeed * w.g.speed
		if w.g.nodes[cur].chain < 0 {
			rate = climbRate
		}
		relax := func(to int, at, cost float64, act *moveAction, hit knockCost) {
			if node := w.g.nodes[to]; node.chain < 0 && node.exit == nil && (w.g.nodes[cur].chain >= 0 || w.g.nodes[cur].rope.ID != node.rope.ID) {
				hit = hit.and(w.grabExposure(node.rope.X, at, spent+l.cost+cost))
			}
			next := &routeLabel{node: to, cost: l.cost + cost + hit.loss, hits: l.hits + hit.loss, at: at, exposed: l.exposed || hit.lost, prev: l}
			old, seen := labels[to]
			if done[to] || seen && !next.beats(old, next.cost, old.cost) {
				return
			}
			if !seen {
				open = append(open, to)
			}
			if act != nil {
				next.act = &routeStep{routeAttempt: routeAttempt{node: cur, act: *act}, to: w.g.nodes[to].ground()}
			}
			labels[to] = next
		}
		// A walk on a floor past a point where a mob would strike the character off it costs the time the hit loses,
		// but the bot gets away from where it stands, however it stands there, at no cost: where the walk begins, not
		// where an action of it got to.
		chain := w.g.nodes[cur].chain
		exposure := func(x float64) knockCost {
			if chain < 0 || cur == start && spent == 0 {
				return knockCost{}
			}
			return w.exposure(chain, l.at, x, spent+l.cost)
		}
		for _, n := range w.g.siblings(cur) {
			at := min(max(l.at, w.g.nodes[n].lo), w.g.nodes[n].hi)
			if chain >= 0 && w.leaves(chain, l.at, at, nil) {
				continue
			}
			walk := math.Abs(at-l.at) / rate * 1000
			if chain >= 0 {
				walk = w.g.floorTime(math.Abs(at - l.at))
			}
			relax(n, at, walk, nil, exposure(at))
		}
		for _, e := range w.g.edges(cur) {
			if w.misled[routeAttempt{node: cur, act: e.act}] {
				continue
			}
			from := e.act.x
			if chain < 0 {
				from = e.act.y
			}
			if chain >= 0 && w.leaves(chain, l.at, from, w.g.nodes[e.to].exit) {
				continue
			}
			walk := math.Abs(from-l.at) / rate * 1000
			if chain >= 0 {
				walk = w.g.floorTime(math.Abs(from - l.at))
			}
			hit := exposure(from).and(w.hitLoss(e.flight, spent+l.cost+walk))
			relax(e.to, e.at, walk+e.cost, &e.act, hit)
		}
	}
}

// do walks or climbs to where act starts and carries it out, returning once the bot stands on a foothold again or
// holds a rope.
func (w *walker) do(act moveAction) bool {
	switch act.kind {
	case moveRopeTop, moveRopeBottom, moveRopeJump:
		if w.rope != act.rope.ID || !w.climbTo(act.y) {
			return false
		}
	default:
		if !w.walkTo(act.x) {
			return false
		}
		// Speed the bot landed with can carry it off the floor before it gets there, as it does a player; it lands
		// and the route is searched again from there.
		if w.fh == 0 {
			return w.land()
		}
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
		// The character stands until the skill may go again, which the move pays for, so the next teleports at once.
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

// steer is the side key a jump holds tick ticks into its flight.
func (a moveAction) steer(tick int) int {
	switch {
	case a.turn == 0:
		return a.dir
	case tick < a.turn:
		return -a.dir
	}
	return 0
}

// ground is a floor, a chain of footholds, or a rope (chain -1).
type ground struct {
	chain int
	rope  int16
}

// ground is the floor or rope the node is a stretch of.
func (n routeNode) ground() ground {
	return ground{chain: n.chain, rope: n.rope.ID}
}

// ground is what the bot is on; false in the air.
func (w *walker) ground() (ground, bool) {
	switch {
	case w.rope != 0:
		return ground{chain: -1, rope: w.rope}, true
	case w.fh != 0:
		return ground{chain: w.g.chainOf[w.fh]}, true
	}
	return ground{}, false
}

// holds reports whether the push (vx, vy) of a hit leaves the walker on the floor or rope it is on, however far along
// a slope; in the air, on the floor it comes down on.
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

// exposure is what the hits of the mobs that strike the character off its floor, as fire tells, cost a walk along chain
// between x1 and x2 (fall). It looks every exposeStep px, at the same points each time, so fall finds them cached.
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

// grabExposure is what taking hold of the rope at x at height y after ms from now costs: any hit throws the character
// off the rope.
func (w *walker) grabExposure(x int16, y, after float64) knockCost {
	if w.fire == nil {
		return knockCost{}
	}
	var hits gauntlet
	p := types.Point[int16]{X: x, Y: int16(y)}
	hits.grab(w.fire, p, after, w.g.fall(p).worse())
	return hits.cost()
}

// exposeStep is how far apart the points of a walk are that exposure checks.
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

// walkTo walks along the chain to x and stops there, within stopSlack, or stops early once it leaves the floor; it
// reports false once the walk runs out of time. A conveyor never lets the bot stand still, so on one it only needs to
// be at x.
func (w *walker) walkTo(x float64) bool {
	for !w.stopped(x) {
		if w.fh == 0 {
			return true
		}
		// A character with Teleport crosses the floor by it while the skill goes and x is the range away or more,
		// walking on between, as a player holding the arrow key does; a teleport that would land on another floor is
		// walked instead.
		if dir := cmp.Compare(x-w.x, 0); w.g.teleport != 0 && w.spent >= w.ready && math.Abs(x-w.x) >= w.g.teleportRange {
			if fh, _, _, ok := w.teleportLanding(dir, 0); ok && w.g.chainOf[fh.ID] == w.g.chainOf[w.fh] {
				if !w.teleport(dir, 0) {
					return false
				}
				continue
			}
		}
		// A character with Flash Jump crosses it so where x is a Flash Jump away or more and one gets it to x sooner
		// than walking (hopsTo).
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

// stopped reports whether the character stands still at x, within stopSlack.
func (w *walker) stopped(x float64) bool {
	return math.Abs(x-w.x) <= stopSlack && (w.speed == 0 || w.g.footholds[w.fh].Force != 0)
}

// stride walks a tick toward x: the bot holds toward it, lets go, or holds against its motion, whichever first keeps it
// from stopping past x, as a player brakes short of a ledge. Judged before the push, the bot overshoots a short walk
// and swings around x, and letting go alone carries a landing's speed off the edge.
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

// climbTo climbs the held rope toward y and returns once the bot is there or has left the rope at an end. The top
// of a rope with no floor above holds the bot, so a climb to it goes right up to the top, as a player holding the up
// key does: a jump off the top starts from there.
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

// settle holds the keys until the character rests on a floor or holds a rope, and sends the path walked up to there. A
// character still sliding when it lands, as after a knock, is braked as a player does (brake), and can slide off the
// floor's edge still and fall on, which the client plays too. A Final Attack still to come goes out first. The client
// goes on recording while the character does what comes next and sends the path on its flush time
// (MovePath_ShouldFlush 0x5C7864); the bot plans that next thing apart, so it ends the walk where the character comes
// to rest instead of standing out the flush time.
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

// brake is the arrow key that stops a character sliding on a floor the soonest: the one against its motion, until
// the friction alone stops it before that key would turn it around.
func (w *walker) brake() int {
	const t = MoveTick / 1000.0
	force, _ := w.g.walkPower()
	if w.fh == 0 || math.Abs(w.speed) <= force/shoeMass*t {
		return 0
	}
	return -cmp.Compare(w.speed, 0)
}

// step runs one tick with the arrow keys x and y and the jump key held; it reports false once the walk runs out of
// time or falls out of the map. An attack's action holds the keys off, and a jump waits for it to end.
func (w *walker) step(x, y int, jump bool) bool {
	if w.busy <= 0 {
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

// attack asks by whether the character attacks now. The client holds no attack on a rope (UserLocal_TryNormalAttack
// 0x7A792A). The path walked so far goes out first, so the server and the other clients have the character where it
// attacks from.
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

// flight is how long in ms the character, in the air, flies on before it lands on a floor or takes a rope with no key
// held, as it flies while an attack plays: trialTime at most.
func (w *walker) flight() int {
	trial := w.trial()
	trial.limit = w.spent + trialTime
	for trial.fh == 0 && trial.rope == 0 && trial.tick(0, 0, false) {
	}
	return trial.spent - w.spent
}

// act holds the keys off and the next attack back for the action of an attack, as the client does, and has its Final
// Attack follow it.
func (w *walker) act(s Strike) {
	w.busy = int(s.Action / time.Millisecond)
	w.final, w.finalIn = s.Final, int(s.FinalAfter/time.Millisecond)
	w.slide = s.Slide
}

// slip moves the character a tick of its slide: onto the nearer floor within reach below or above the new x, the one
// below on a tie, and ends the slide where there is neither (UserLocal_TickSkillSlide 0x7A5D1B).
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
			w.packets = append(w.packets, &request.Warp{Target: 0xFFFFFFFF, PortalName: p.Name})
			w.exited = &p
			break
		}
	}

	w.spent += MoveTick
	return w.spent <= w.limit && !w.out()
}

// leaves reports whether a walk along chain from x1 to x2 passes a touched portal that takes the character out of the
// map, other than exit, the one the walk goes to.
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

// touches reports whether the character is in the box where the client takes the touched portal p.
func (w *walker) touches(p wz.Portal) bool {
	x, y := float64(p.Position.X), float64(p.Position.Y)
	return w.x >= x-touchReach && w.x < x+touchReach && w.y >= y-touchReach && w.y < y+touchReach
}

// out reports whether the character left the map: through a touched portal the client took, or below every floor.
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

// climb moves along the held rope. The bot steps off the top only onto an upper floor and lets go below the
// bottom; a jump off the rope needs a side key and moves the bot only from the next tick.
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

// grab catches a rope the way the client does after a tick: up while falling catches one the fall passed, up on a
// foothold one overhead, and down on a foothold one whose top is at the feet.
func (w *walker) grab(y int, px, py float64) {
	switch {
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

// hold takes the rope. The client drops the zmass group on a rope, so a jump off it hits the walls and ceilings of
// no group (VecCtrl_SetFootholdOrRope 0x7F9379).
func (w *walker) hold(rope wz.LadderRope) {
	w.rope, w.fh, w.fallFrom, w.zmass = rope.ID, 0, 0, 0
	w.x, w.vx, w.vy, w.speed = float64(rope.X), 0, 0, 0
}

// flashUp jumps toward dir and takes the Flash Jump at the top of the jump, where nothing caught the character first.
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

// flashJump takes the Flash Jump at the top of a jump (UserLocal_TryFlashJump 0x7BEBC4): the skill goes out after the
// path so far, and the character flies on at the skill's speed the way it faces, in a move the path records as its
// own (UserLocal_RecordMove, attribute 6).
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

// teleport takes the character standing on a floor to where the skill's range toward the arrow key lands it
// (teleportLanding), once the last one lets the skill go again. The skill goes out after the path so far, then the move
// in one fragment of attribute 4 (UserLocal_RecordMove 0x7A5404).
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

// hopsTo reports whether a Flash Jump toward dir gets the character to x sooner than walking there: one that lands it
// back on the floor it runs on, short of x, where the walk on stops at x, for it lands fast.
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

// trial is a copy of the walker to play a move on ahead, in the time the walker has left: it strikes nothing on the way.
func (w *walker) trial() *walker {
	trial := *w
	trial.path, trial.keys, trial.packets = slices.Clone(w.path), slices.Clone(w.keys), nil
	trial.strike, trial.final, trial.fire = nil, nil, nil
	return &trial
}

// teleportLanding is the floor a teleport from where the character stands toward the arrow key lands it on, and where
// (UserLocal_TeleportInField 0x7AD9DD): across, the floor nearest the point the range away within teleportDrop above
// or below it; down, the lowest floor between here and the range below, else the first in the range under that; up,
// the first floor under the point the range above, where no floor lies between it and the character (sub_86CF80).
// False without the skill, off a floor, and where no floor takes the character.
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

// footing is what holds the bot.
func (w *walker) footing() Footing {
	switch {
	case w.rope != 0:
		return OnRope
	case w.fh != 0:
		return OnFloor
	}
	return InAir
}

// knock takes a push off the floor or rope the bot is on; a hit that pushes neither way leaves it there
// (UserLocal_SetDamaged 0x7AED12). A velocity short of the push in its direction gains the push, up to the push
// itself; one already past it keeps (VecCtrl_TakeImpact 0x7F6F26).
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

// walk moves along the foothold chain; the bot stops at a wall and leaves the chain where it ends. The map's fs
// scales the push and the friction, water slows the walk, and a conveyor pushes the bot, faster along it and slower
// against it by the whole part of its force.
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
			// The step off the end is a move through the air, which a wall standing at the edge stops.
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

// blocks reports a move through the air from (x0, y0) to (x, y) stopped by fh: a wall or ceiling of the group the bot
// last stood on or of the map's own group, met from its blocking side.
func (w *walker) blocks(fh wz.Foothold, x0, y0, x, y float64) bool {
	return fh.X1 >= fh.X2 && (fh.ZMass == w.zmass || fh.ZMass == w.g.zmass) && w.g.crosses(fh, x0, y0, x, y)
}

// fall moves through the air, or through water on a swim map. The walls and ceilings of the group the bot last
// stood on and of the map's own group stop it, and a foothold under the drop catches it, except the one it jumped down through.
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
	// The client holds the character in the air within the map's bounds across and from above, not from below
	// (VecCtrl_ClampToMBR 0x7F9011).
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
	// A wall or ceiling the move meets pulls its end back, mostly within where the move went: the floor it then comes
	// down through is one of the footholds about the move as it was, unless a sloped ceiling pushed the end out.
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

// swim is the velocity after a tick in water. Side keys swim up to the swim speed and water drags anything past it;
// the bot always sinks, slower with up held and faster with down, and rises only by the stroke of a jump.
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

// reach is how high a jump lifts the bot, with room for the trials to decide the last pixels.
func (g *routeMap) reach() float64 {
	rise := jumpSpeed * g.jump
	return rise*rise/(2*gravityAcc) + 13
}

// walkPower is the push of the arrow key on a floor of the map and the walking speed it reaches.
func (g *routeMap) walkPower() (float64, float64) {
	force, limit := walkForce*g.fs, WalkSpeed*g.speed
	if g.swim {
		return force * swimSpeedDec, limit * swimSpeedDec
	}
	return force, limit
}

// walkDrag is the friction of walking: the map's fs within the physics limits, halved when below 1.
func (g *routeMap) walkDrag() float64 {
	friction := min(max(g.fs, minFriction), maxFriction)
	if friction < 1 {
		friction /= 2
	}
	return friction * walkDrag
}

// stand puts the bot on fh at its x, turning its speed along the foothold into the velocity the client reports.
func (w *walker) stand(fh wz.Foothold) {
	length := math.Hypot(float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1))
	w.fh, w.fallFrom, w.zmass = fh.ID, 0, fh.ZMass
	w.y = float64(fh.SurfaceY(int16(w.x)))
	w.vx = w.speed * float64(fh.X2-fh.X1) / length
	w.vy = w.speed * float64(fh.Y2-fh.Y1) / length
}

// record adds the tick to the path as the client does: it stretches the last fragment while the attribute,
// foothold, stance, and velocity signs hold, and sends the path once half a second of it gathers. On a rope the
// fragment's foothold is the rope's id negated. A tick of an attack's action on a floor has the attack stance, and one
// in the air the jump's, as the user's recording has them: 109 s of attack stance and 1 s of standing in 7 minutes, an
// attack in the air recorded jumping until it lands and attacking after.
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

// flush sends the gathered path as one move packet starting where the last one ended.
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
