package wz

import (
	"math/bits"

	"github.com/boyism80/fm/types"
)

type MobAttackForm int

const (
	MobAttackBox MobAttackForm = iota
	MobAttackTargeted
	MobAttackBall
	MobAttackGround
	MobAttackLevel
)

const (
	mobAttackStep  = 20
	mobTargetSlack = 10
	mobGroundBand  = 100
	mobSpotsMost   = 32
)

func (at *MobAttack) Area() bool {
	return at.Form == MobAttackGround || at.Form == MobAttackLevel
}

func (at *MobAttack) Muzzle(pos types.Point[int16], left bool) types.Point[int32] {
	x := at.MuzzleOffset.X
	if !left {
		x = -x
	}
	return types.Point[int32]{X: int32(pos.X) + x, Y: int32(pos.Y) + at.MuzzleOffset.Y}
}

func (at *MobAttack) Reaches(pos types.Point[int16], left bool, body types.Rect[int32]) bool {
	switch {
	case at.Form == MobAttackBox:
		return faced(at.RangeBounds, pos, left).Overlaps(body)
	case at.Area():
		return faced(at.spots(), pos, left).Overlaps(body)
	}
	from := at.Muzzle(pos, left)
	near, far := from.X-body.Right, from.X-body.Left
	if !left {
		near, far = body.Left-from.X, body.Right-from.X
	}
	far = min(far, int32(at.RangeR))
	if far <= 0 || near >= far {
		return false
	}
	spread := (far - 1) / mobAttackStep * mobAttackStep / 4
	return body.Top < from.Y+spread+1 && body.Bottom > from.Y-spread
}

func (at *MobAttack) Reach(top, bottom int32) (float64, bool) {
	box := at.RangeBounds
	switch {
	case at.Form == MobAttackBox:
	case at.Area():
		box = at.spots()
	default:
		spread := (int32(at.RangeR) - 1) / mobAttackStep * mobAttackStep / 4
		box = types.Rect[int32]{Left: at.MuzzleOffset.X - int32(at.RangeR), Top: at.MuzzleOffset.Y - spread, Bottom: at.MuzzleOffset.Y + spread + 1}
	}
	if top >= box.Bottom || bottom <= box.Top {
		return 0, false
	}
	return float64(-box.Left), true
}

func (at *MobAttack) spots() types.Rect[int32] {
	width := at.RangeBounds.Right - at.RangeBounds.Left
	from := int32(at.AreaStart) * width
	return types.Rect[int32]{Left: from, Top: at.RangeBounds.Top, Right: from + int32(at.AreaCount)*width, Bottom: at.RangeBounds.Bottom}
}

func (at *MobAttack) Targeted(pos types.Point[int16], left bool, body types.Rect[int32]) bool {
	from := at.Muzzle(pos, left)
	x := (body.Left + body.Right) / 2
	if left {
		x = min(x, body.Right-10)
	} else {
		x = max(x, body.Left+10)
	}
	dx, dy := x-from.X, min(max(from.Y, body.Top), body.Bottom)-from.Y
	r := int32(at.RangeR + mobTargetSlack)
	return dx*dx+dy*dy <= r*r
}

func (at *MobAttack) Aim(pos types.Point[int16], left bool, body types.Rect[int32]) types.Point[int32] {
	from := at.Muzzle(pos, left)
	aim := types.Point[int32]{X: (body.Left + body.Right) / 2, Y: body.Top + 10}
	if left {
		aim.X = min(aim.X, body.Right-10)
	} else {
		aim.X = max(aim.X, body.Left+10)
	}
	if from.Y >= body.Top+10 {
		aim.Y = body.Bottom - 10
		if from.Y <= body.Bottom-10 {
			aim.Y = (body.Top + body.Bottom) / 2
		}
	}
	return aim
}

func (at *MobAttack) Boxes(m *Map, pos types.Point[int16], left bool, picks uint32) []types.Rect[int32] {
	if at.Form == MobAttackBox {
		return []types.Rect[int32]{faced(at.RangeBounds, pos, left)}
	}
	var boxes []types.Rect[int32]
	width := int(at.RangeBounds.Right - at.RangeBounds.Left)
	for i := 0; i < bits.Len32(picks) && i < at.AreaCount; i++ {
		if picks&(1<<i) == 0 {
			continue
		}
		off := width/2 + width*(i+at.AreaStart)
		if !left {
			off = -off
		}
		spot := types.Point[int16]{X: int16(int(pos.X) + off), Y: pos.Y}
		if at.Form == MobAttackGround {
			_, y, ok := m.FootholdBelow(types.Point[int16]{X: spot.X, Y: pos.Y - mobGroundBand})
			if !ok || y > pos.Y+mobGroundBand {
				continue
			}
			spot.Y = y
		}
		boxes = append(boxes, faced(at.RangeBounds, spot, left))
	}
	return boxes
}

func faced(r types.Rect[int32], pos types.Point[int16], left bool) types.Rect[int32] {
	if !left {
		r.Left, r.Right = -r.Right, -r.Left
	}
	return r.AtOrigin(types.Point[int32]{X: int32(pos.X), Y: int32(pos.Y)})
}
