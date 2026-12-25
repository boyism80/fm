package load

import (
	"slices"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

// The client's talk key finds the nearest NPC whose rect, grown by this much with the corners cut at a/1.414, holds
// the user (NpcPool_FindTalkable 0x5D512F); a click on the NPC under the cursor has no reach at all. The bot takes
// the talk key's reach around the NPC's spot.
const npcTalkReach = 200

type npcApproach struct {
	walk *moveExec
}

func (p *npcApproach) tick(a *BotActor, id uint32) (uint32, status, bool) {
	oid, seen := a.b.FindNPC(id)
	var at types.Point[int16]
	if seen {
		npc := a.b.NPCs[oid]
		at = types.Point[int16]{X: npc.Position.X, Y: npc.Cy}
	} else if spawn, ok := a.npcSpawn(id); ok {
		at = spawn
	} else {
		return 0, failWith("NO_NPC"), false
	}
	me, _ := a.b.Position(a.wz)
	if talkable(me, at) {
		if !seen {
			return 0, failWith("NO_NPC"), false
		}
		return oid, status{kind: running}, true
	}
	if p.walk == nil {
		spot, ok := a.standNear(at)
		if !ok {
			return 0, failWith("NO_ROUTE"), false
		}
		p.walk = newMoveExec(a, spot, nil)
	}
	st := p.walk.tick(a)
	if st.kind == done {
		p.walk = nil
		return 0, status{kind: running}, false
	}
	return 0, st, false
}

func (a *BotActor) npcSpawn(id uint32) (types.Point[int16], bool) {
	m := a.wz.Maps[a.b.Map]
	if m == nil {
		return types.Point[int16]{}, false
	}
	for _, sp := range m.NpcSpawns {
		if sp.ID == id {
			return types.Point[int16]{X: sp.Position.X, Y: sp.CollisionY}, true
		}
	}
	return types.Point[int16]{}, false
}

func (p *npcApproach) stop(a *BotActor) {
	if p.walk != nil {
		p.walk.stop(a)
	}
}

func talkable(me, npc types.Point[int16]) bool {
	dx, dy := float64(absDiff(me.X, npc.X)), float64(absDiff(me.Y, npc.Y))
	edge, corner := npcTalkReach*(1.414-1), npcTalkReach/1.414
	return dx <= npcTalkReach && dy <= edge || dx <= edge && dy <= npcTalkReach || dx <= corner && dy <= corner
}

func (a *BotActor) standNear(npc types.Point[int16]) (types.Point[int16], bool) {
	m := a.wz.Maps[a.b.Map]
	if m == nil || m.Footholds == nil {
		return types.Point[int16]{}, false
	}
	var footholds []wz.Foothold
	m.Footholds.QueryRange(types.Rect[int16]{Left: npc.X - npcTalkReach, Top: npc.Y - npcTalkReach, Right: npc.X + npcTalkReach, Bottom: npc.Y + npcTalkReach}, &footholds)
	var spots []types.Point[int16]
	for _, fh := range footholds {
		if fh.Wall || fh.X1 > fh.X2 {
			continue
		}
		x := min(max(npc.X, fh.X1), fh.X2)
		spot := types.Point[int16]{X: x, Y: fh.SurfaceY(x)}
		if talkable(spot, npc) {
			spots = append(spots, spot)
		}
	}
	slices.SortFunc(spots, func(p, q types.Point[int16]) int {
		return int(absDiff(p.X, npc.X)) + int(absDiff(p.Y, npc.Y)) - int(absDiff(q.X, npc.X)) - int(absDiff(q.Y, npc.Y))
	})
	for _, spot := range spots {
		if _, _, ok := a.b.Route(a.wz, spot, bot.Strike{}, nil, a.mobs.fire()); ok {
			return spot, true
		}
	}
	return types.Point[int16]{}, false
}
