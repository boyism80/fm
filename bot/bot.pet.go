package bot

import (
	"cmp"
	"math"
	"slices"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

// The pet walks after an owner 80 px away, and warps to the floor under one more than 300 px across or 200 px up or
// down away, where that floor is within 50 px of the owner (VecCtrlPet_DecideInput 0x80373C). In water it strokes up
// to an owner more than 50 px over it.
const (
	petFollow    = 80
	petWarpX     = 300
	petWarpY     = 200
	petWarpFloor = 50
	petWarpLift  = 10
	petStroke    = 50
)

// The pet jumps at a wall that rises within 40 px ahead (Foothold_FindAhead 0x86AD8E), and lets go of a rope 200 ms
// after its owner did (0x803992).
const (
	petWallAhead = 40.0
	petLetGo     = 200
)

// petGroupInset is how far inside the ends of a zmass group the client takes it to end, for a group wider than two of
// it (VecCtrlPet_MoveAlongFoothold 0x8040E9).
const petGroupInset = 20.0

type Pet struct {
	w          *walker
	groups     map[int16][2]float64
	dir, input int
	jumps      bool
	letGo      int
	shown      types.Point[int16]
	stance     uint8
}

func (b *Bot) PetAt(resources *wz.Resources, at types.Point[int16], stance uint8) *Pet {
	g := routeMaps.find(routeKey{mapID: b.Map, speed: 100, jump: 100}, resources.Maps[b.Map])
	p := &Pet{w: walkerAt(g, at), groups: make(map[int16][2]float64), shown: at, stance: stance}
	p.w.left = stance&1 != 0
	p.w.busy = -MoveTick
	for _, fh := range g.footholds {
		lo, hi := float64(min(fh.X1, fh.X2)), float64(max(fh.X1, fh.X2))
		if span, ok := p.groups[fh.ZMass]; ok {
			lo, hi = min(lo, span[0]), max(hi, span[1])
		}
		p.groups[fh.ZMass] = [2]float64{lo, hi}
	}
	return p
}

func (p *Pet) At() types.Point[int16] {
	return types.Point[int16]{X: int16(p.w.x), Y: int16(p.w.y)}
}

func (p *Pet) Grounded() bool {
	return p.w.fh != 0
}

func (p *Pet) Tick(b *Bot, me types.Point[int16], sweep int, coin func() bool) {
	w := p.w
	switch {
	case b.OnRope():
		w.hold(w.g.findRopeByID(-b.Foothold))
		w.x, w.y, w.left = float64(me.X), float64(me.Y), b.Stance&1 != 0
		p.dir, p.input, p.jumps, p.letGo = 0, 0, false, 0
		w.record(0, MoveTick)
	case w.rope != 0:
		p.release(b, me)
		w.record(0, MoveTick)
	default:
		if w.fh != 0 || w.g.swim || w.out() {
			p.decide(b, me, sweep)
		}
		p.step(b, me, coin)
	}
}

func (p *Pet) release(b *Bot, me types.Point[int16]) {
	w := p.w
	rope := w.g.findRopeByID(w.rope)
	p.letGo += MoveTick
	switch {
	case p.letGo >= petLetGo:
		p.input = 1
		if b.Stance&1 != 0 {
			p.input = -1
		}
		w.climb(p.input, 0, true)
	case me.Y < rope.Y1:
		w.y = float64(rope.Y1)
		w.climb(0, -1, false)
	case me.Y > rope.Y2:
		w.y = float64(rope.Y2)
		w.climb(0, 1, false)
	}
}

func (p *Pet) decide(b *Bot, me types.Point[int16], sweep int) {
	w := p.w
	dx, dy := float64(me.X)-w.x, float64(me.Y)-w.y
	if math.Abs(dx) > petWarpX || math.Abs(dy) > petWarpY {
		p.warp(me)
		return
	}
	if w.fh != 0 && p.input != 0 {
		if end := p.end(p.input); end.rises && end.gap >= 1 && end.gap < petWallAhead {
			p.jumps = true
			return
		}
	}
	if w.g.swim && dy < -petStroke {
		p.jumps = true
	}
	if span := p.groups[w.zmass]; w.fh != 0 && p.owner(b, me) != w.zmass && dy < 0 && w.x > span[0] && w.x < span[1] {
		if p.dir == 0 {
			p.input = 1
			if dx < 0 || dx == 0 && b.Stance&1 != 0 {
				p.input = -1
			}
		}
		p.jumps = true
		return
	}
	p.dir = 0
	if math.Abs(dx) >= petFollow {
		p.dir = cmp.Compare(dx, 0)
	}
	if sweep != 0 {
		p.dir = sweep
	}
	p.input = p.dir
}

func (p *Pet) owner(b *Bot, me types.Point[int16]) int16 {
	for _, id := range []int16{b.Foothold, b.Stood} {
		if fh, ok := p.w.g.footholds[id]; ok {
			return fh.ZMass
		}
	}
	fh, _, _ := p.w.g.below(float64(me.X), float64(me.Y)-portalLift, 0)
	return fh.ZMass
}

func (p *Pet) warp(me types.Point[int16]) {
	w := p.w
	x, y := float64(me.X), float64(me.Y)-petWarpLift
	if !w.g.swim {
		if _, top, ok := w.g.below(x, y, 0); !ok || math.Abs(top-float64(me.Y)) > petWarpFloor {
			return
		}
	}
	w.x, w.y, w.vx, w.vy, w.speed = x, y, 0, 0, 0
	w.fh, w.fallFrom, w.zmass = 0, 0, 0
}

func (p *Pet) step(b *Bot, me types.Point[int16], coin func() bool) {
	w, jump := p.w, p.jumps
	p.jumps = false
	if p.input != 0 {
		w.left = p.input < 0
	}
	spent := 0
	switch {
	case w.fh != 0 && jump:
		w.jump(p.input)
		spent = w.fall(p.input, 0)
	case w.fh != 0:
		p.walk(b, me, coin)
	default:
		if jump {
			w.vy = -swimSpeed * w.g.speed * swimStroke
		}
		spent = w.fall(p.input, 0)
	}
	w.record(p.input, MoveTick-spent)
}

func (p *Pet) walk(b *Bot, me types.Point[int16], coin func() bool) {
	w := p.w
	next := *w
	next.walk(p.input)
	dir := p.input
	if dir == 0 {
		dir = cmp.Compare(w.speed, 0)
	}
	if dir != 0 {
		end := p.end(dir)
		past := next.fh == 0 || end.rises && next.speed == 0 && math.Abs(next.x-w.x) >= end.gap
		if past && !(end.falls && p.goesOn(end.last, dir) && p.owner(b, me) == w.zmass) && (float64(me.Y) <= w.y || coin()) {
			p.jumps = true
			return
		}
	}
	*w = next
}

func (p *Pet) goesOn(fh wz.Foothold, dir int) bool {
	span := p.groups[fh.ZMass]
	if span[1]-span[0] > 2*petGroupInset {
		span[0], span[1] = span[0]+petGroupInset, span[1]-petGroupInset
	}
	if dir < 0 {
		return span[0] < float64(fh.X1)
	}
	return span[1] > float64(fh.X2)
}

type floorEnd struct {
	last         wz.Foothold
	gap          float64
	rises, falls bool
}

func (p *Pet) end(dir int) floorEnd {
	w := p.w
	fh := w.g.footholds[w.fh]
	for {
		x, y := fh.X2, fh.Y2
		if dir < 0 {
			x, y = fh.X1, fh.Y1
		}
		next, ok := w.g.joined(fh, dir)
		if ok && !next.Wall {
			fh = next
			continue
		}
		rises := ok && min(next.Y1, next.Y2) < y
		return floorEnd{last: fh, gap: math.Abs(float64(x) - w.x), rises: rises, falls: ok && !rises}
	}
}

func (p *Pet) Moves() []*request.MovePet {
	var moves []*request.MovePet
	for _, out := range p.w.packets {
		path := out.(*request.MovePlayer)
		changes := false
		for _, frag := range path.Fragments {
			move := frag.(*dto.AbsoluteLifeMovement)
			switch {
			case move.Foothold < 0:
				move.Stance = constant.StancePetHangRight | move.Stance&1
			case move.Foothold == 0 && p.w.g.swim:
				move.Stance = constant.StancePetSwimRight | move.Stance&1
			}
			at := types.Point[int16]{X: move.Position.X, Y: move.Position.Y}
			changes = changes || at != p.shown || move.Stance != p.stance
			p.shown, p.stance = at, move.Stance
		}
		if changes {
			moves = append(moves, &request.MovePet{Position: types.Vector2[int16]{X: path.Position.X, Y: path.Position.Y}, Fragments: slices.Clone(path.Fragments)})
		}
	}
	p.w.packets = nil
	return moves
}
