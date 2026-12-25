package bot

import (
	"cmp"
	"container/heap"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/boyism80/fm/types"
)

const (
	swimCell   = 20.0
	swimReplan = 1000
	swimStall  = 5000
	swimRise   = 2.1
	swimRest   = 900
)

var swimDirs = [8][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}

func (w *walker) swimTo(goal int, tx, ty float64) bool {
	end := w.g.nodes[goal]
	aimX, aimY := tx, ty
	if end.chain >= 0 {
		floor, _ := w.g.surface(end.chain, tx)
		aimY = floor - swimCell
	} else {
		aimX = float64(end.rope.X)
		if w.riding() && w.turning == 0 {
			w.alight()
		}
	}

	best, bestAt, floor := math.Inf(1), w.spent, -1
	if w.fh != 0 {
		floor = w.g.chainOf[w.fh]
	}
	for w.spent <= w.limit {
		switch {
		case end.chain >= 0 && w.fh != 0 && w.g.chainOf[w.fh] == end.chain:
			if !w.walkTo(tx) {
				return false
			}
			if w.fh != 0 {
				return w.settle()
			}
			continue
		case end.chain < 0 && w.rope == end.rope.ID:
			return w.climbTo(ty) && w.settle()
		case w.rope != 0:
			dir := 1
			if aimX < w.x {
				dir = -1
			}
			if !w.step(dir, 0, true) {
				return false
			}
			continue
		}
		fromY := w.y
		if w.fh != 0 {
			fromY--
		}
		path, ok := w.g.swimPath(w.x, fromY, aimX, aimY)
		if !ok {
			return false
		}
		// Progress is the way left along the path, as a way round a floor can lead off from the goal for a while.
		left, at := 0.0, [2]float64{w.x, w.y}
		for _, p := range path {
			left += math.Hypot(p[0]-at[0], p[1]-at[1])
			at = p
		}
		if w.fh != 0 && w.g.chainOf[w.fh] != floor {
			best, floor = math.Inf(1), w.g.chainOf[w.fh]
		}
		if left < best-5 {
			best, bestAt = left, w.spent
		} else if w.spent-bestAt > swimStall {
			return false
		}
		for planned := w.spent; w.spent-planned < swimReplan; {
			// A point is passed once the bot is near it or past it toward the next, as a floating bot sinks and
			// drifts under a point it swims along; and only when the next is in the open from the bot, so it rounds
			// the end of a floor rather than stand on it over a point below.
			for len(path) > 1 {
				near := math.Hypot(path[0][0]-w.x, path[0][1]-w.y) < swimCell*1.5
				past := (w.x-path[0][0])*(path[1][0]-path[0][0])+(w.y-path[0][1])*(path[1][1]-path[0][1]) >= 0
				if !near && !past {
					break
				}
				y := w.y
				if w.fh != 0 {
					y--
				}
				if w.g.waterCut(0, true, w.x, y, path[1][0], path[1][1]) {
					break
				}
				path = path[1:]
			}
			if !w.stroke(path[0][0], path[0][1]) {
				return false
			}
			if w.rope != 0 || end.chain >= 0 && w.fh != 0 && w.g.chainOf[w.fh] == end.chain {
				break
			}
		}
	}
	return false
}

func (w *walker) stroke(x, y float64) bool {
	side := 0
	if math.Abs(x-w.x) > 4 {
		side = cmp.Compare(x, w.x)
	}
	vertical, jump := -1, false
	switch {
	case w.fh != 0 && y > w.y+swimCell/2:
		vertical = 0
		if side == 0 {
			span := w.g.chains[w.g.chainOf[w.fh]]
			side = 1
			if w.x-span.left < span.right-w.x {
				side = -1
			}
		}
	case w.fh != 0:
		vertical, jump = 0, y < w.y-swimCell/2
	case y < w.y-swimCell*2:
		jump = w.vy >= 0
	case y > w.y+swimCell/2:
		vertical = 1
	}
	return w.step(side, vertical, jump)
}

func (g *routeMap) swimPath(x0, y0, x1, y1 float64) ([][2]float64, bool) {
	if g.tree == nil {
		return nil, false
	}
	water := g.water(x0, y0, func(x, y float64) float64 { return math.Hypot(x1-x, y1-y) })
	defer waterGrids.Put(water.waterGrid)
	goal, ok := water.to(x1, y1)
	if !ok {
		return nil, false
	}
	path := [][2]float64{{x1, y1}}
	for at := goal; at != water.start; {
		if at = water.prev[at]; at == water.start {
			break
		}
		cx, cy := water.center(at)
		path = append(path, [2]float64{cx, cy})
	}
	slices.Reverse(path)
	return path, true
}

type waterSearch struct {
	g          *routeMap
	x, y       float64
	left, top  float64
	cols, rows int
	start      int
	estimate   func(x, y float64) float64
	*waterGrid
}

type waterGrid struct {
	cost, time []float64
	prev       []int
	done       []bool
	open       swimQueue
}

var waterGrids = sync.Pool{New: func() any { return new(waterGrid) }}

func (g *waterGrid) clear(cells int) {
	g.cost, g.time = slices.Grow(g.cost[:0], cells)[:cells], slices.Grow(g.time[:0], cells)[:cells]
	g.prev, g.done = slices.Grow(g.prev[:0], cells)[:cells], slices.Grow(g.done[:0], cells)[:cells]
	for i := range g.cost {
		g.cost[i] = math.Inf(1)
	}
	clear(g.time)
	clear(g.done)
	g.open = g.open[:0]
}

func (g *routeMap) water(x, y float64, estimate func(x, y float64) float64) *waterSearch {
	bounds := g.tree.Bounds
	s := &waterSearch{g: g, estimate: estimate, waterGrid: waterGrids.Get().(*waterGrid)}
	s.x, s.y = min(max(x, float64(g.mbr.Left)), float64(g.mbr.Right)), max(y, float64(g.mbr.Top))
	s.left, s.top = float64(bounds.Left)-swimCell, float64(bounds.Top)-swimCell*10
	s.cols = int((float64(bounds.Right)+swimCell-s.left)/swimCell) + 1
	s.rows = int((float64(bounds.Bottom)-s.top)/swimCell + 0.5)
	s.clear(s.cols * s.rows)
	s.start = s.cell(s.x, s.y)
	s.cost[s.start] = 0
	s.open = append(s.open, swimEntry{cell: s.start})
	return s
}

func (s *waterSearch) cell(x, y float64) int {
	return min(max(int((y-s.top)/swimCell), 0), s.rows-1)*s.cols + min(max(int((x-s.left)/swimCell), 0), s.cols-1)
}

func (s *waterSearch) center(n int) (float64, float64) {
	return s.left + (float64(n%s.cols)+0.5)*swimCell, s.top + (float64(n/s.cols)+0.5)*swimCell
}

func (s *waterSearch) to(x, y float64) (int, bool) {
	goal := s.cell(x, y)
	for !s.done[goal] && s.open.Len() > 0 {
		cur := heap.Pop(&s.open).(swimEntry)
		if s.done[cur.cell] {
			continue
		}
		s.done[cur.cell] = true
		if cur.cell == goal && s.estimate != nil {
			break
		}
		cx, cy := s.center(cur.cell)
		if cur.cell == s.start {
			cx, cy = s.x, s.y
		}
		col, row := cur.cell%s.cols, cur.cell/s.cols
		for d, dir := range swimDirs {
			c, r := col+dir[0], row+dir[1]
			if c < 0 || c >= s.cols || r < 0 || r >= s.rows {
				continue
			}
			next := r*s.cols + c
			nx, ny := s.center(next)
			if next != goal && (nx < float64(s.g.mbr.Left) || nx > float64(s.g.mbr.Right) || ny < float64(s.g.mbr.Top)) {
				continue
			}
			step := cur.cost + math.Hypot(nx-cx, ny-cy)
			if s.cost[next] <= step || s.g.waterCut(cur.cell*8+d, cur.cell == s.start, cx, cy, nx, ny) {
				continue
			}
			s.cost[next], s.prev[next], s.time[next] = step, cur.cell, s.time[cur.cell]+s.g.swimTime(nx-cx, ny-cy)
			entry := swimEntry{cell: next, cost: step, f: step}
			if s.estimate != nil {
				entry.f += s.estimate(nx, ny)
			}
			heap.Push(&s.open, entry)
		}
	}
	return goal, s.done[goal]
}

func (g *routeMap) swimTime(dx, dy float64) float64 {
	limit := swimSpeed * g.speed
	down := limit * swimDive
	if dy < 0 {
		down = limit * swimRise
	}
	return max(math.Abs(dx)/limit, math.Abs(dy)/down) * 1000
}

func (w *walker) swims() func(pos types.Point[int16]) (Way, bool) {
	g, home := w.g, w.node()
	y := w.y
	if home >= 0 {
		y--
	}
	var labels routeLabels
	var walked bool
	var water *waterSearch
	return func(pos types.Point[int16]) (Way, bool) {
		n, floor, ok := g.goal(float64(pos.X), float64(pos.Y), portalReachY)
		if !ok {
			return Way{}, false
		}
		end := g.nodes[n]
		if home >= 0 && end.chain >= 0 && end.chain == g.nodes[home].chain {
			if !walked {
				labels, walked = w.reach(), true
			}
			return g.way(labels, pos)
		}
		if water == nil {
			water = g.water(w.x, y, nil)
		}
		x := float64(pos.X)
		if end.chain >= 0 {
			floor -= swimCell
		} else {
			x = float64(end.rope.X)
		}
		goal, ok := water.to(x, floor)
		if !ok {
			return Way{}, false
		}
		return Way{Time: time.Duration((water.time[goal] + swimRest) * float64(time.Millisecond)), g: g, water: water, cell: goal, swimmer: w, end: pos}, true
	}
}

func (g *routeMap) waterCut(key int, fromBot bool, x0, y0, x1, y1 float64) bool {
	if !fromBot {
		if cut, ok := g.waterCuts.find(key, key); ok {
			return cut
		}
	}
	cut := false
	for _, fh := range g.query(min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)) {
		if g.crosses(fh, x0, y0, x1, y1) {
			cut = true
			break
		}
	}
	if !fromBot {
		g.waterCuts.keep(key, key, cut)
	}
	return cut
}

type swimEntry struct {
	cell    int
	cost, f float64
}

type swimQueue []swimEntry

func (q swimQueue) Len() int           { return len(q) }
func (q swimQueue) Less(i, j int) bool { return q[i].f < q[j].f }
func (q swimQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *swimQueue) Push(x any)        { *q = append(*q, x.(swimEntry)) }
func (q *swimQueue) Pop() any {
	old := *q
	e := old[len(old)-1]
	*q = old[:len(old)-1]
	return e
}
