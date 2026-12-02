package load

import (
	"math"
	"sync"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// The client sends a controlled mob's path once it holds this much movement (sub_5C7864).
const mobFlush = 500 * time.Millisecond

const mobWalkSpeed = 125.0

// controlled is a mob the server gave this bot to move: the bot walks it on its foothold chain like the client's
// mob AI and reports the path.
type controlled struct {
	oid     uint32
	wz      *wz.Mob
	lane    *lane
	x       float64
	fh      int16
	left    bool
	walking bool
	until   time.Time
	aggro   bool
	moveID  uint16
	start   types.Point[int16]
	frags   []dto.MoveFragment
	held    time.Duration
}

type mobControl struct {
	a    *BotActor
	mobs map[uint32]*controlled
}

func newMobControl(a *BotActor) *mobControl {
	return &mobControl{a: a, mobs: make(map[uint32]*controlled)}
}

func (mc *mobControl) clear() {
	clear(mc.mobs)
}

func (mc *mobControl) receive(pkt any) {
	switch p := pkt.(type) {
	case *response.StartControlMob:
		if p.Mob == nil {
			return
		}
		model := mc.a.wz.Monsters[p.Mob.MobId]
		if model == nil {
			return
		}
		m := mc.a.wz.Maps[mc.a.b.Map]
		pos := p.Mob.Position
		c := &controlled{oid: p.Mob.OID, wz: model, x: float64(pos.X), fh: p.Mob.Foothold, aggro: p.Aggro, start: pos}
		c.lane = lanes.find(m, pos)
		mc.mobs[p.Mob.OID] = c
	case *response.StopControlMob:
		delete(mc.mobs, p.OID)
	case *response.DieMob:
		delete(mc.mobs, p.OID)
	case *response.DamageMob:
		if c, ok := mc.mobs[p.OID]; ok {
			c.aggro = true
		}
	}
}

func (mc *mobControl) tick() {
	a := mc.a
	me, _ := a.b.Position(a.wz)
	for _, c := range mc.mobs {
		if !c.wz.Mobile || c.lane == nil || c.wz.Speed <= -100 {
			continue
		}
		mc.step(c, me)
	}
}

// step moves one mob by one tick: walk or rest for a random while, toward the bot it chases when aggressive,
// turning at the ends of its chain.
func (mc *mobControl) step(c *controlled, me types.Point[int16]) {
	a := mc.a
	if !a.now.Before(c.until) {
		c.walking = !c.walking || c.aggro
		c.until = a.now.Add(time.Duration(1000+a.rng.IntN(2000)) * time.Millisecond)
		if c.walking {
			c.left = a.rng.IntN(2) == 0
		}
	}
	if c.aggro {
		c.walking = true
		if dx := float64(me.X) - c.x; math.Abs(dx) > 20 {
			c.left = dx < 0
		} else {
			c.walking = false
		}
	}

	dt := tickInterval
	speed := mobWalkSpeed * float64(min(max(100+int(c.wz.Speed), 10), 140)) / 100
	stance := uint8(constant.StanceStandingRight)
	var vx float64
	if c.walking {
		vx = speed
		if c.left {
			vx = -speed
		}
		x := c.x + vx*dt.Seconds()
		if x < c.lane.left || x > c.lane.right {
			x = math.Min(math.Max(x, c.lane.left), c.lane.right)
			c.left = !c.left
		}
		c.x = x
		stance = constant.StanceWalkRight
	}
	if c.left {
		stance++
	}
	fh, y := c.lane.at(c.x)
	c.fh = fh
	pos := types.Vector2[int16]{X: int16(c.x), Y: int16(y)}

	if last, ok := lastAbsolute(c.frags); ok && last.Stance == stance && last.Foothold == fh && (last.Velocity.X == 0) == (vx == 0) {
		last.Position = pos
		last.Duration += int16(dt.Milliseconds())
	} else {
		c.frags = append(c.frags, &dto.AbsoluteLifeMovement{
			BasicMovement: &dto.BasicMovement{Stance: stance},
			Position:      pos,
			Velocity:      types.Vector2[int16]{X: int16(vx)},
			Foothold:      fh,
			Duration:      int16(dt.Milliseconds()),
		})
	}
	c.held += dt
	if c.held < mobFlush {
		return
	}
	if !anyWalk(c.frags) {
		c.frags, c.held = c.frags[:0], 0
		return
	}
	c.moveID++
	_ = a.b.Send(&request.MoveMob{OID: c.oid, MovementId: c.moveID, Action: -1, Movements: c.frags})
	a.metrics.add(&a.metrics.MobMoves, 1)
	if mob, ok := a.b.Mobs[c.oid]; ok {
		mob.Position, mob.Foothold, mob.Stance = pos, fh, stance
		a.b.Mobs[c.oid] = mob
	}
	c.start = pos
	c.frags, c.held = nil, 0
}

func lastAbsolute(frags []dto.MoveFragment) (*dto.AbsoluteLifeMovement, bool) {
	if len(frags) == 0 {
		return nil, false
	}
	f, ok := frags[len(frags)-1].(*dto.AbsoluteLifeMovement)
	return f, ok
}

func anyWalk(frags []dto.MoveFragment) bool {
	for _, frag := range frags {
		if f, ok := frag.(*dto.AbsoluteLifeMovement); ok && f.Velocity.X != 0 {
			return true
		}
	}
	return false
}

// lane is the walkable run of footholds a mob stands on, joined end to end without walls.
type lane struct {
	footholds []wz.Foothold
	left      float64
	right     float64
}

func (l *lane) at(x float64) (int16, float64) {
	for _, fh := range l.footholds {
		if float64(fh.X1) <= x && x <= float64(fh.X2) {
			return fh.ID, float64(fh.SurfaceY(int16(x)))
		}
	}
	last := l.footholds[len(l.footholds)-1]
	return last.ID, float64(last.Y2)
}

type laneKey struct {
	mapID uint32
	fh    int16
}

type laneCache struct {
	mu    sync.Mutex
	byMap map[uint32]map[int16]wz.Foothold
	lanes map[laneKey]*lane
}

var lanes = &laneCache{byMap: make(map[uint32]map[int16]wz.Foothold), lanes: make(map[laneKey]*lane)}

// find returns the lane under pos, shared by every bot since maps do not change.
func (lc *laneCache) find(m *wz.Map, pos types.Point[int16]) *lane {
	if m == nil {
		return nil
	}
	fh, _, ok := m.FootholdBelow(types.Point[int16]{X: pos.X, Y: pos.Y - 10})
	if !ok {
		return nil
	}
	lc.mu.Lock()
	defer lc.mu.Unlock()
	key := laneKey{mapID: m.ID, fh: fh.ID}
	if l, ok := lc.lanes[key]; ok {
		return l
	}
	all := lc.byMap[m.ID]
	if all == nil {
		var list []wz.Foothold
		m.Footholds.QueryRange(m.Footholds.Bounds, &list)
		all = make(map[int16]wz.Foothold, len(list))
		for _, f := range list {
			all[f.ID] = f
		}
		lc.byMap[m.ID] = all
	}
	l := &lane{footholds: []wz.Foothold{*fh}}
	for cur := *fh; ; {
		prev, ok := all[cur.Prev]
		if !ok || prev.Wall || prev.X2 != cur.X1 {
			break
		}
		l.footholds = append([]wz.Foothold{prev}, l.footholds...)
		cur = prev
	}
	for cur := *fh; ; {
		next, ok := all[cur.Next]
		if !ok || next.Wall || next.X1 != cur.X2 {
			break
		}
		l.footholds = append(l.footholds, next)
		cur = next
	}
	l.left, l.right = float64(l.footholds[0].X1)+10, float64(l.footholds[len(l.footholds)-1].X2)-10
	for _, f := range l.footholds {
		lc.lanes[laneKey{mapID: m.ID, fh: f.ID}] = l
	}
	return l
}
