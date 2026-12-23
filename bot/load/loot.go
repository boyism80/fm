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

// A drop still lying after this many tries is left alone.
const lootTries = 2

// lootBox is where around the character the client picks drops up from (DropPool_TryPickUp 0x4D2297).
var lootBox = types.Rect[int16]{Left: -25, Top: -50, Right: 25, Bottom: 10}

// looter picks up the bot's drops as a player holding the pick-up key does: the client lets the key through while
// the character attacks or walks, and stops it only for a held keydown attack, Dark Sight and death
// (UserLocal_OnFuncKey 0x7A6703). Orders walk the bot to its drops; the looter picks up what comes in its box, at
// the pace of the key (lootInterval) rather than the bot's tick, and lets a request an order waits to send go first.
type looter struct {
	a     *BotActor
	mapID uint32
	tries map[uint32]lootTry
}

// lootTry is how often the looter tried a drop and when last.
type lootTry struct {
	n    int
	last time.Time
}

func newLooter(a *BotActor) *looter {
	return &looter{a: a, tries: make(map[uint32]lootTry)}
}

// reaches reports whether the character standing at me picks up the drop at at.
func (l *looter) reaches(me, at types.Point[int16]) bool {
	return lootBox.AtOrigin(me).ContainsPoint(at)
}

// passing tells which drops the character picks up on its walk from from to to: those along the floor both lie on, or
// else those where the walk ends.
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

// gathering tells which drops the bot gets on its walk from from to to: what the character picks up on the way, and
// what its pet sweeps up where the walk ends.
func (a *BotActor) gathering(from, to types.Point[int16]) func(at types.Point[int16]) bool {
	picks, sweeps := a.loot.passing(from, to), a.pet.sweeps(a.wz.Maps[a.b.Map], to)
	return func(at types.Point[int16]) bool { return picks(at) || sweeps(at) }
}

// pickUp is a beat of the pick-up key: the character picks up what its box touches, and the pet walks and picks up
// what its box touches.
func (a *BotActor) pickUp() {
	a.now = a.b.Now()
	a.loot.tick()
	a.pet.tick()
}

// tick tries the first of the bot's drops in its box that is due, and gives up on one that lies on after its tries.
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
