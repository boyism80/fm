package bot

import (
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

// The client looks for the floor of a summon it places within 80 px up or down of the character, 15 px nearer to it
// each time it finds none (Skill_SendRushPacket 0x7BDF8D).
const (
	summonFloor = 80
	summonStep  = 15
)

func (b *Bot) SummonSpot(resources *wz.Resources, reach int) (types.Point[int16], bool) {
	me, ok := b.Position(resources)
	if !ok {
		return types.Point[int16]{}, false
	}
	g := b.graph(resources)
	dir := 1
	if b.Stance%2 != 0 {
		dir = -1
	}
	from, y := int(me.X), float64(me.Y)
	x := min(max(from+reach*dir, g.mbr.Left+1), g.mbr.Right-1)
	for x != from {
		_, under, below := g.below(float64(x), y, 0)
		below = below && under < y+summonFloor
		_, over, above := g.above(float64(x), y, y-summonFloor)
		switch {
		case below && (!above || under-y <= y-over):
			return types.Point[int16]{X: int16(x), Y: int16(under) - 1}, true
		case above:
			return types.Point[int16]{X: int16(x), Y: int16(over) - 1}, true
		}
		x -= summonStep * dir
		if x*dir <= from*dir {
			return types.Point[int16]{}, false
		}
	}
	return me, true
}
