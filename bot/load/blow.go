package load

import (
	"math"
	"time"

	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

type figure types.Rect[int32]

var upright = figure{Left: -22, Top: -65, Right: 22, Bottom: 0}

func (f figure) at(p types.Point[int16]) types.Rect[int32] {
	return types.Rect[int32](f).AtOrigin(types.Point[int32]{X: int32(p.X), Y: int32(p.Y)})
}

// A ball climbs or falls ballSlope of the way it flies at most, and flies its range in ballTime over its speed ms
// (Mob_StartAttack 0x5B0B7A).
const (
	ballSlope = 0.6
	ballTime  = 600.0
)

type blow struct {
	oid    uint32
	attack *wz.MobAttack
	pos    types.Point[int16]
	left   bool
	lands  time.Time
	damage int

	boxes    []types.Rect[int32]
	from, to types.Point[int32]
	flies    time.Duration
}

func (bl *blow) throw(aim types.Point[int32]) {
	at := bl.attack
	bl.from = at.Muzzle(bl.pos, bl.left)
	ahead := int32(1)
	if bl.left {
		ahead = -1
	}
	across, down := (aim.X-bl.from.X)*ahead, aim.Y-bl.from.Y
	if across <= 0 {
		across, down = 1, 0
	}
	// The client compares the slope as a whole number.
	if down/across != 0 {
		down = int32(math.Copysign(ballSlope*float64(across), float64(down)))
	}
	scale := float64(at.RangeR) / math.Hypot(float64(across), float64(down))
	bl.to = types.Point[int32]{X: bl.from.X + ahead*int32(float64(across)*scale), Y: bl.from.Y + int32(float64(down)*scale)}
	bl.flies = time.Duration(ballTime * float64(at.RangeR) / float64(at.BallSpeed) * float64(time.Millisecond))
}

func (bl *blow) ends() time.Time {
	return bl.lands.Add(bl.flies)
}

func (bl *blow) hits(body types.Rect[int32], grounded bool, at time.Time) bool {
	switch bl.attack.Form {
	case wz.MobAttackTargeted:
		return true
	case wz.MobAttackBall:
		gone := min(float64(at.Sub(bl.lands))/float64(bl.flies), 1)
		x := bl.from.X + int32(gone*float64(bl.to.X-bl.from.X))
		y := bl.from.Y + int32(gone*float64(bl.to.Y-bl.from.Y))
		return x >= body.Left && x < body.Right && y >= body.Top && y < body.Bottom
	case wz.MobAttackBox:
		if bl.attack.GroundOnly && !grounded {
			return false
		}
	}
	for _, box := range bl.boxes {
		if box.Overlaps(body) {
			return true
		}
	}
	return false
}
