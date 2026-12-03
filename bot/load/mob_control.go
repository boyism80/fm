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

// A flying mob steers on an axis while its point is this far, has arrived within flyArrive, hovers up to flyHover
// over a foothold, and aims anew when the character it chases is flyFollow from its point (MobVecFly_PickTarget).
const (
	flyNear   = 10
	flyArrive = 11
	flyHover  = 50
	flyFollow = 150
)

// A mob's attack action is its attack number (from 0) plus this, and a granted skill's is its motion plus 21
// (Mob_CanUseSkill 0x5AEA31, Mob_UseGrantedSkill 0x5B1992).
const mobAttackAction = 12

// A mob chases the character it targets for 180 s plus up to 60 s at random, then forgets it (sub_7FCA5A).
const (
	chaseBase   = 180 * time.Second
	chaseRandom = 60 * time.Second
)

// controlled is a mob the server gave this bot to move: the bot walks it on its foothold chain like the client's
// mob AI and reports the path.
type controlled struct {
	oid     uint32
	wz      *wz.Mob
	lane    *lane
	x       float64
	y       float64
	sky     *sky
	group   *skyGroup
	tx      float64
	ty      float64
	flying  bool
	flights int
	fh      int16
	left    bool
	walking bool
	until   time.Time
	aggro   bool
	chase   time.Time
	busy    time.Time
	mp      uint16
	skill   uint8
	skillLv uint8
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
		c := &controlled{oid: p.Mob.OID, wz: model, x: float64(pos.X), y: float64(pos.Y), fh: p.Mob.Foothold, start: pos, mp: uint16(model.MaxMP)}
		if p.Aggro {
			mc.provoke(c)
		}
		if model.Fly {
			c.sky = skies.find(m)
		} else {
			c.lane = lanes.find(m, pos)
		}
		mc.mobs[p.Mob.OID] = c
	case *response.ControlMoveMob:
		if c, ok := mc.mobs[p.OID]; ok {
			c.mp = p.MP
			if c.skill == 0 || p.SkillId != 0 {
				c.skill, c.skillLv = p.SkillId, p.SkillLevel
			}
		}
	case *response.StopControlMob:
		delete(mc.mobs, p.OID)
	case *response.DieMob:
		delete(mc.mobs, p.OID)
	case *response.DamageMob:
		if c, ok := mc.mobs[p.OID]; ok {
			mc.provoke(c)
		}
	case *response.Attack:
		mc.hit(p.Damages)
	case *response.EnergyAttack:
		mc.hit(p.Damages)
	case *response.RangedAttack:
		mc.hit(p.Damages)
	case *response.MagicAttack:
		mc.hit(p.Damages)
	}
}

// hit makes every controlled mob an attack struck chase the bot, whoever attacked: the server sends no aggro when
// the controller stays the same, and the client starts the chase itself on each hit it shows (Mob_OnHit 0x5AC922).
func (mc *mobControl) hit(pairs []dto.AttackPair) {
	for _, p := range pairs {
		if c, ok := mc.mobs[p.OID]; ok {
			mc.provoke(c)
		}
	}
}

func (mc *mobControl) tick() {
	a := mc.a
	me, _ := a.b.Position(a.wz)
	for _, c := range mc.mobs {
		if c.aggro && !a.now.Before(c.chase) {
			c.aggro = false
		}
		if mc.act(c, me) {
			continue
		}
		switch {
		case !c.wz.Mobile:
		case c.wz.Fly:
			mc.fly(c, me)
		case c.lane != nil && c.wz.Speed > -100:
			mc.step(c, me)
		}
	}
}

// act starts what a chasing mob does instead of moving while it is free: the skill the server granted, or else an
// attack whose range covers the bot, picked at random among those it has the MP for (Mob_Update 0x5AB641).
func (mc *mobControl) act(c *controlled, me types.Point[int16]) bool {
	a := mc.a
	if !c.aggro || a.now.Before(c.busy) {
		return false
	}
	if c.skill != 0 {
		skill, level := c.skill, c.skillLv
		c.skill, c.skillLv = 0, 0
		for _, slot := range c.wz.Skills {
			if slot.SkillID != uint32(skill) || slot.Level != level || slot.Action < 0 {
				continue
			}
			mc.perform(c, constant.MobSkillCastActionMin+slot.Action, skill, level, slot.Duration)
			return true
		}
		return false
	}
	var picks []*wz.MobAttack
	for i := range c.wz.Attacks {
		at := &c.wz.Attacks[i]
		if at.MpCon <= int(c.mp) && covers(at, c.position(), me, c.left) {
			picks = append(picks, at)
		}
	}
	if len(picks) == 0 {
		return false
	}
	at := picks[a.rng.IntN(len(picks))]
	mc.perform(c, mobAttackAction+at.Index-1, 0, 0, at.Duration)
	a.body.struckBy(c.oid, at, a.now.Add(time.Duration(at.AttackAfter)*time.Millisecond))
	return true
}

// perform sends the mob's action with the path it walked so far, and keeps it from acting again until the motion
// ends.
func (mc *mobControl) perform(c *controlled, action int, skill, level uint8, duration int) {
	a := mc.a
	split := int8(action * 2)
	if c.left {
		split |= 1
	}
	c.moveID++
	_ = a.b.Send(&request.MoveMob{OID: c.oid, MovementId: c.moveID, ActiveSkill: mc.asks(c), CenterSplit: split, SkillId: skill, SkillLevel: level, Movements: c.frags})
	a.metrics.add(&a.metrics.MobActions, 1)
	c.frags, c.held = nil, 0
	c.busy = a.now.Add(time.Duration(max(duration, 100)) * time.Millisecond)
}

// asks is the flag that asks the server for a skill to use next: a chasing mob sets it when it faces left or on
// 70 of 100 rolls (Mob_SendMovement 0x5AF17E).
func (mc *mobControl) asks(c *controlled) bool {
	return c.aggro && (c.left || mc.a.rng.IntN(100) < 70)
}

func (c *controlled) position() types.Point[int16] {
	return types.Point[int16]{X: int16(c.x), Y: int16(c.y)}
}

// covers reports whether an attack of a mob at pos facing one way reaches a character standing at me: its range
// box mirrored to the side the mob faces, or its radius.
func covers(at *wz.MobAttack, pos, me types.Point[int16], left bool) bool {
	if !at.HasRange {
		return false
	}
	dx, dy := int32(me.X)-int32(pos.X), int32(me.Y)-int32(pos.Y)
	if at.RangeR > 0 {
		return dx*dx+dy*dy <= int32(at.RangeR*at.RangeR)
	}
	r := at.RangeBounds
	if !left {
		r.Left, r.Right = -r.Right, -r.Left
	}
	return dx >= r.Left-20 && dx <= r.Right+20 && dy >= r.Top && dy <= r.Bottom+60
}

func (mc *mobControl) provoke(c *controlled) {
	c.aggro = true
	c.chase = mc.a.now.Add(chaseBase + time.Duration(mc.a.rng.Int64N(int64(chaseRandom))))
}

// fly moves a flying mob by one tick toward the point it flies to, and picks the next point on arrival like the
// client (MobVecFly_PickTarget 0x7FE15D). It stands on no foothold, and its path goes out every flush however it
// moved, as the client sends a flying mob's path without waiting for a landing (MovePath_ShouldFlush 0x5C7864).
func (mc *mobControl) fly(c *controlled, me types.Point[int16]) {
	if c.flying && c.aggro && (math.Abs(float64(me.X)-c.tx) > flyFollow || math.Abs(float64(me.Y)-c.ty) > flyFollow) {
		c.flying = false
	}
	if !c.flying {
		mc.pickFlight(c, me)
	}
	speed := mobWalkSpeed * float64(min(max(100+int(c.wz.FlySpeed), 10), 140)) / 100
	var vx, vy float64
	if dx := c.tx - c.x; math.Abs(dx) >= flyNear {
		vx = math.Copysign(speed, dx)
		c.left = dx < 0
	}
	if dy := c.ty - c.y; math.Abs(dy) >= flyNear {
		vy = math.Copysign(speed, dy)
	}
	dt := tickInterval.Seconds()
	c.x, c.y = c.x+vx*dt, c.y+vy*dt
	if math.Abs(c.tx-c.x) <= flyArrive && math.Abs(c.ty-c.y) <= flyArrive {
		c.flying = false
	}
	stance := uint8(constant.StanceStandingRight)
	if vx != 0 || vy != 0 {
		stance = constant.StanceWalkRight
	}
	if c.left {
		stance++
	}
	pos := types.Vector2[int16]{X: int16(c.x), Y: int16(c.y)}
	vel := types.Vector2[int16]{X: int16(vx), Y: int16(vy)}
	if last, ok := lastAbsolute(c.frags); ok && last.Stance == stance && last.Velocity == vel {
		last.Position = pos
		last.Duration += int16(tickInterval.Milliseconds())
	} else {
		c.frags = append(c.frags, &dto.AbsoluteLifeMovement{
			BasicMovement: &dto.BasicMovement{Stance: stance},
			Position:      pos,
			Velocity:      vel,
			Duration:      int16(tickInterval.Milliseconds()),
		})
	}
	c.held += tickInterval
	if c.held < mobFlush {
		return
	}
	mc.send(c, pos, 0, stance)
}

// pickFlight picks the next point a flying mob flies to. A chase aims around the character and ends after a number
// of points; a wander picks a zmass group, then a point just above one of its footholds, and keeps to the group for
// a number of points that grows with its width. Chase and wander count down the same number.
func (mc *mobControl) pickFlight(c *controlled, me types.Point[int16]) {
	a := mc.a
	c.flying = true
	if c.aggro {
		if c.flights <= 0 {
			c.flights = 60 + a.rng.IntN(60)
		}
		c.tx = float64(int(me.X) + a.rng.IntN(240) - 120)
		c.ty = float64(int(me.Y) + a.rng.IntN(80) - 40)
		if c.flights--; c.flights <= 0 {
			c.aggro = false
		}
		return
	}
	if c.sky == nil || len(c.sky.groups) == 0 {
		c.tx, c.ty = c.x, c.y
		return
	}
	if c.flights <= 0 || c.group == nil {
		c.group = c.sky.groups[a.rng.IntN(len(c.sky.groups))]
		c.flights = (c.group.width + a.rng.IntN(200) + 40) >> 3
	}
	fh := c.group.footholds[a.rng.IntN(len(c.group.footholds))]
	dx, dy := float64(fh.X2-fh.X1), float64(fh.Y2-fh.Y1)
	length := math.Hypot(dx, dy)
	r := 0.0
	if length >= 1 {
		r = float64(a.rng.IntN(int(length))) / length
	}
	c.tx = float64(fh.X1) + dx*r
	c.ty = float64(fh.Y1) + dy*r + float64(a.rng.IntN(60)) - flyHover
	c.flights--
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
	c.fh, c.y = fh, y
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
	mc.send(c, pos, fh, stance)
}

func (mc *mobControl) send(c *controlled, pos types.Vector2[int16], fh int16, stance uint8) {
	a := mc.a
	c.moveID++
	_ = a.b.Send(&request.MoveMob{OID: c.oid, MovementId: c.moveID, ActiveSkill: mc.asks(c), CenterSplit: -1, Movements: c.frags})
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

// sky is the zmass groups of a map's footholds a flying mob wanders over.
type sky struct {
	groups []*skyGroup
}

type skyGroup struct {
	footholds []wz.Foothold
	width     int
}

type skyCache struct {
	mu   sync.Mutex
	maps map[uint32]*sky
}

var skies = &skyCache{maps: make(map[uint32]*sky)}

// find returns the sky of a map, shared by every bot since maps do not change.
func (sc *skyCache) find(m *wz.Map) *sky {
	if m == nil || m.Footholds == nil {
		return nil
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if s, ok := sc.maps[m.ID]; ok {
		return s
	}
	var all []wz.Foothold
	m.Footholds.QueryRange(m.Footholds.Bounds, &all)
	byMass := make(map[int16]*skyGroup)
	lo, hi := make(map[int16]int16), make(map[int16]int16)
	s := &sky{}
	for _, f := range all {
		if f.Wall {
			continue
		}
		g, ok := byMass[f.ZMass]
		if !ok {
			g = &skyGroup{}
			byMass[f.ZMass] = g
			s.groups = append(s.groups, g)
			lo[f.ZMass], hi[f.ZMass] = f.X1, f.X2
		}
		g.footholds = append(g.footholds, f)
		lo[f.ZMass], hi[f.ZMass] = min(lo[f.ZMass], f.X1, f.X2), max(hi[f.ZMass], f.X1, f.X2)
	}
	for mass, g := range byMass {
		g.width = int(hi[mass]) - int(lo[mass])
	}
	sc.maps[m.ID] = s
	return s
}
