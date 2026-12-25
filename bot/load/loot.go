package load

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

// The client lets one pick-up through every 30 ms once the server answered the last (UserLocal_CanSendExclusiveRequest
// 0x4C76DD).
const lootGap = 30 * time.Millisecond

// A player who holds the pick-up key picks a drop up every 60 ms: the recorded hunts ask at 60 ms, or at a multiple of
// it where a try found nothing.
const lootInterval = 60 * time.Millisecond

// The client tries a drop again only 3 s after it last tried it (DropPool_TryPickUp 0x4D2388).
const lootRetry = 3 * time.Second

const lootTries = 2

var lootBox = types.Rect[int16]{Left: -25, Top: -50, Right: 25, Bottom: 10}

type looter struct {
	a     *BotActor
	mapID uint32
	tries map[uint32]lootTry
}

type lootTry struct {
	n    int
	last time.Time
}

func newLooter(a *BotActor) *looter {
	return &looter{a: a, tries: make(map[uint32]lootTry)}
}

func (l *looter) reaches(me, at types.Point[int16]) bool {
	return lootBox.AtOrigin(me).ContainsPoint(at)
}

func (l *looter) passing(from, to types.Point[int16]) func(at types.Point[int16]) bool {
	m := l.a.wz.Maps[l.a.b.Map]
	floor := lanes.find(m, to)
	if floor == nil || floor != lanes.find(m, from) {
		return func(at types.Point[int16]) bool { return l.reaches(to, at) }
	}
	lo, hi := min(from.X, to.X), max(from.X, to.X)
	return func(at types.Point[int16]) bool {
		x := min(max(at.X, lo), hi)
		_, y := floor.at(float64(x))
		return l.reaches(types.Point[int16]{X: x, Y: int16(y)}, at)
	}
}

func (a *BotActor) gathering(from, to types.Point[int16]) func(at types.Point[int16]) bool {
	picks, sweeps := a.loot.passing(from, to), a.pet.sweeps(a.wz.Maps[a.b.Map], to)
	return func(at types.Point[int16]) bool { return picks(at) || sweeps(at) }
}

func (a *BotActor) pickUp() {
	a.now = a.b.Now()
	a.loot.tick()
	a.pet.tick()
}

func (l *looter) tick() {
	a := l.a
	if !a.ready {
		return
	}
	if a.b.Map != l.mapID {
		l.mapID = a.b.Map
		clear(l.tries)
	}
	for oid := range l.tries {
		if _, ok := a.b.Drops[oid]; !ok {
			delete(l.tries, oid)
		}
	}
	if hidden, _ := a.b.Buff(constant.BuffFlagDarksight); a.held != nil || hidden != 0 || a.claimed || !a.exclusiveFree(lootGap) {
		return
	}
	// A drink often takes another, and a pick-up between the two would put the second off by its whole gap again.
	if a.now.Sub(a.drank) < useGap {
		return
	}
	me, ok := a.place()
	if !ok {
		return
	}
	for oid, d := range a.b.Drops {
		try := l.tries[oid]
		if !a.mayLoot(d) || !l.reaches(me, d.Position) || a.blocked(dropKey(oid)) || try.n > 0 && a.now.Sub(try.last) < lootRetry {
			continue
		}
		if try.n >= lootTries {
			a.fail(dropKey(oid), "NOT_LOOTED")
			continue
		}
		if !a.lockExclusive(lootGap) {
			return
		}
		if err := a.b.Send(&request.ItemLoot{Tick: a.tick32(), Position: me, OID: oid}); err != nil {
			return
		}
		l.tries[oid] = lootTry{n: try.n + 1, last: a.now}
		a.metrics.add(&a.metrics.Loots, 1)
		return
	}
}
