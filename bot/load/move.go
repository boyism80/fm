package load

import (
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

type moveExec struct {
	route   func(start time.Time) ([]bot.Outbound, types.Point[int16], bool)
	packets []bot.Outbound
	next    int
	at      time.Time
	routed  bool
	mapID   uint32
	// strikes are the attacks planned into the walk.
	strikes *striker
	// end is where the planned route leaves the character.
	end types.Point[int16]
	// anchored is whether the route goes from where the character stood when it was planned, as a jump does: one that
	// a hit or another move took elsewhere is over, as the same jump from there is another.
	anchored bool
}

func newMoveExec(a *BotActor, target types.Point[int16], choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.Route(a.wz, target, last, strike, a.mobs.fire())
	}
	return e
}

func newPortalWalk(a *BotActor, p wz.Portal, choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.RouteToPortal(a.wz, p, last, strike, a.mobs.fire())
	}
	return e
}

func newLeap(a *BotActor, dir int, turn bool, choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map, anchored: true}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.Leap(a.wz, dir, turn, last, strike)
	}
	return e
}

func newKnock(a *BotActor, vx, vy float64, choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map, anchored: true}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.Knock(a.wz, vx, vy, last, strike)
	}
	return e
}

func newSlide(a *BotActor) *moveExec {
	e := &moveExec{mapID: a.b.Map, anchored: true}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, _ := e.plan(a, nil, start)
		return a.b.Slide(a.wz, last)
	}
	return e
}

func (e *moveExec) plan(a *BotActor, choose strikeChoice, start time.Time) (bot.Strike, bot.Striker) {
	e.strikes = a.newStriker(choose)
	last := bot.Strike{Action: max(a.acting.Sub(start), 0)}
	if gone := int(start.Sub(a.slid) / (bot.MoveTick * time.Millisecond)); gone < len(a.slide) {
		last.Slide = a.slide[max(gone, 0):]
	}
	if f := a.following(); f != nil {
		last.Final, last.FinalAfter = e.strikes.follow(f), max(f.at.Sub(start), 0)
	}
	if choose == nil {
		return last, nil
	}
	return last, e.strikes.strike
}

func (e *moveExec) span() time.Duration {
	var ms int
	for _, pkt := range e.packets {
		move, ok := pkt.(*request.MovePlayer)
		if !ok {
			continue
		}
		for _, frag := range move.Fragments {
			switch f := frag.(type) {
			case *dto.AbsoluteLifeMovement:
				ms += int(f.Duration)
			case *dto.JumpDownMovement:
				ms += int(f.Duration)
			}
		}
	}
	return time.Duration(ms) * time.Millisecond
}

func (e *moveExec) struck() bool {
	return e.strikes != nil && len(e.strikes.hit) > 0
}

// follows reports whether the walk under way makes Final Attack f.
func (e *moveExec) follows(a *BotActor, f *finalSwing) bool {
	return e != nil && e.moving(a) && e.strikes != nil && e.strikes.finals[f]
}

func (e *moveExec) tick(a *BotActor) status {
	if a.b.Map != e.mapID {
		return failWith("TRANSFERRED")
	}
	if !e.prepare(a) {
		return failWith("NO_ROUTE")
	}
	rerouted := false
	for {
		// A walk on a floor goes out once the character has played it, and what comes after it waits for it.
		done, err := a.play()
		if err != nil {
			return failWith("SEND")
		}
		if !done || e.next >= len(e.packets) {
			break
		}
		pkt := e.packets[e.next]
		move, moves := pkt.(*request.MovePlayer)
		if due := e.at; moves && a.now.Before(due.Add(-moveLead(a.b.Foothold, move))) || !moves && a.now.Before(due) {
			break
		}
		if moves && e.anchored && !e.holds(a) {
			e.packets, e.at = e.packets[:e.next], a.now
			break
		}
		exposed := moves && !rerouted && a.b.Foothold != 0 && a.b.Exposed(a.wz, move, a.mobs.fire())
		unpaid := !moves && !rerouted && e.strikes != nil && !e.strikes.pays(pkt)
		if moves && !e.holds(a) || exposed || unpaid {
			rerouted = true
			e.routed, e.packets, e.next = false, nil, 0
			if !e.prepare(a) {
				return failWith("NO_ROUTE")
			}
			continue
		}
		// A skill the walk takes, a Flash Jump or a Teleport, is a request the client sends one at a time
		// (Skill_SendGenericPacket 0x7BFD9D): the walk waits for its turn.
		if _, skill := pkt.(*request.ActiveSkill); skill && !a.lockExclusive(skillUseGap) {
			break
		}
		e.next++
		if moves && bot.Playable(move.Fragments) {
			if err := a.b.Play(move, e.at); err != nil {
				return failWith("SEND")
			}
			e.at = e.at.Add(playTime(move))
			continue
		}
		if e.strikes != nil {
			pkt = e.strikes.now(pkt)
		}
		if err := a.b.Send(pkt); err != nil {
			return failWith("SEND")
		}
		if e.strikes != nil {
			e.strikes.sent(pkt)
		}
		e.at = e.at.Add(sent(a, pkt))
	}
	if e.next < len(e.packets) || a.now.Before(e.at) {
		return status{kind: running}
	}
	return status{kind: done}
}

func (e *moveExec) prepare(a *BotActor) bool {
	if e.routed {
		return true
	}
	e.routed = true
	start := a.now
	if a.played.After(start) {
		start = a.played
	}
	packets, end, ok := e.route(start)
	if !ok {
		return false
	}
	e.packets, e.at, e.end = packets, start, end
	for _, pkt := range packets {
		if move, ok := pkt.(*request.MovePlayer); ok {
			here, _ := a.b.Position(a.wz)
			return move.Position == here
		}
	}
	return true
}

func moveLead(on int16, move *request.MovePlayer) time.Duration {
	if on > 0 || bot.Playable(move.Fragments) {
		return 0
	}
	return offFloorLead
}

const offFloorLead = 500 * time.Millisecond

func (a *BotActor) play() (bool, error) {
	if !a.b.Playing() {
		return true, nil
	}
	done, err := a.b.Played(a.now)
	if err != nil || !done {
		return done, err
	}
	if a.played.Before(a.now) {
		a.played = a.now
	}
	return true, nil
}

func playTime(move *request.MovePlayer) time.Duration {
	var d time.Duration
	for _, frag := range move.Fragments {
		switch f := frag.(type) {
		case *dto.AbsoluteLifeMovement:
			d += time.Duration(f.Duration) * time.Millisecond
		case *dto.JumpDownMovement:
			d += time.Duration(f.Duration) * time.Millisecond
		}
	}
	return d
}

func sent(a *BotActor, pkt bot.Outbound) time.Duration {
	move, ok := pkt.(*request.MovePlayer)
	if !ok {
		return 0
	}
	if a.played.Before(a.now) {
		a.played = a.now
	}
	start := a.played
	for i, step := range a.trail {
		if step.at.After(a.now) {
			a.trail = a.trail[max(i-1, 0):]
			break
		}
	}
	a.trail = append(a.trail, footstep{at: start, pos: move.Position})
	for _, frag := range move.Fragments {
		switch f := frag.(type) {
		case *dto.AbsoluteLifeMovement:
			a.played = a.played.Add(time.Duration(f.Duration) * time.Millisecond)
			a.trail = append(a.trail, footstep{at: a.played, pos: f.Position})
		case *dto.JumpDownMovement:
			a.played = a.played.Add(time.Duration(f.Duration) * time.Millisecond)
			a.trail = append(a.trail, footstep{at: a.played, pos: f.Position})
		}
	}
	return a.played.Sub(start)
}

type footstep struct {
	at  time.Time
	pos types.Point[int16]
}

func (a *BotActor) place() (types.Point[int16], bool) {
	end, ok := a.b.Position(a.wz)
	n := len(a.trail)
	if !ok || n == 0 || a.trail[n-1].pos != end || !a.now.Before(a.trail[n-1].at) {
		return end, ok
	}
	i := slices.IndexFunc(a.trail, func(s footstep) bool { return s.at.After(a.now) })
	to := a.trail[i]
	if i == 0 {
		return to.pos, true
	}
	from := a.trail[i-1]
	part := float64(a.now.Sub(from.at)) / float64(to.at.Sub(from.at))
	return types.Point[int16]{
		X: from.pos.X + int16(part*float64(to.pos.X-from.pos.X)),
		Y: from.pos.Y + int16(part*float64(to.pos.Y-from.pos.Y)),
	}, true
}

func (e *moveExec) moving(a *BotActor) bool {
	return e.routed && (e.next < len(e.packets) || a.now.Before(e.at))
}

func (e *moveExec) receive(a *BotActor, pkt any) {}

// cut drops the packets not yet sent and breaks off the walk on a floor the character plays where it is, leaving it in
// its stride for what comes next to go on from; one that comes to nothing rests (rest).
func (e *moveExec) cut(a *BotActor) {
	if a.b.Aloft() {
		return
	}
	e.packets = e.packets[:e.next]
	if !a.b.Playing() {
		return
	}
	_ = a.b.Cut(a.now)
	e.at = a.now
}

func (a *BotActor) rest() {
	if a.b.Foothold <= 0 || a.b.Pace == 0 || a.now.Before(a.played) || a.b.Playing() || a.body.fall != nil {
		return
	}
	packets, _, ok := a.b.Halt(a.wz)
	if !ok {
		return
	}
	for _, pkt := range packets {
		if err := a.b.Send(pkt); err != nil {
			return
		}
		sent(a, pkt)
	}
}

func (e *moveExec) holds(a *BotActor) bool {
	here, _ := a.b.Position(a.wz)
	for _, pkt := range e.packets[e.next:] {
		if move, ok := pkt.(*request.MovePlayer); ok {
			return move.Position == here
		}
	}
	return false
}

func (e *moveExec) stop(a *BotActor) {
	if a.b.Playing() && !a.b.Aloft() {
		e.cut(a)
		return
	}
	if a.b.Playing() {
		end, err := a.b.Finish()
		if err != nil {
			return
		}
		if a.played.Before(end) {
			a.played = end
		}
	}
	cut := e.next < len(e.packets)
	if !cut || a.b.Map != e.mapID || !e.holds(a) {
		e.packets = e.packets[:e.next]
		return
	}
	for ; e.next < len(e.packets) && a.b.Foothold == 0; e.next++ {
		pkt := e.packets[e.next]
		if _, ok := pkt.(*request.MovePlayer); !ok {
			continue
		}
		if err := a.b.Send(pkt); err != nil {
			break
		}
		sent(a, pkt)
	}
	e.packets = e.packets[:e.next]
	packets, _, ok := a.b.Halt(a.wz)
	if !ok {
		return
	}
	for _, pkt := range packets {
		if err := a.b.Send(pkt); err != nil {
			return
		}
		sent(a, pkt)
	}
}

type portalExec struct {
	name   string
	choose strikeChoice
	walk   *moveExec
	sentAt time.Time
	from   uint32
}

func newPortalExec(a *BotActor, name string, choose strikeChoice) *portalExec {
	return &portalExec{name: name, choose: choose, from: a.b.Map}
}

func (e *portalExec) tick(a *BotActor) status {
	if a.b.Map != e.from {
		return status{kind: done}
	}
	if e.walk == nil {
		m := a.wz.Maps[a.b.Map]
		if m == nil {
			return failWith("NO_MAP")
		}
		for _, p := range m.Portals {
			if p.Name == e.name {
				e.walk = newPortalWalk(a, p, e.choose)
				break
			}
		}
		if e.walk == nil {
			return failWith("NO_PORTAL")
		}
	}
	if !e.sentAt.IsZero() {
		if a.now.Sub(e.sentAt) > 5*time.Second {
			return failWith("REFUSED")
		}
		return status{kind: running}
	}
	switch st := e.walk.tick(a); st.kind {
	case running:
		return st
	case failed:
		return st
	}
	e.sentAt = a.now
	return status{kind: running}
}

func (e *portalExec) receive(a *BotActor, pkt any) {
	if _, ok := pkt.(*response.Warp); ok {
		e.from = 0
	}
}

func (e *portalExec) stop(a *BotActor) {
	if e.walk != nil {
		e.walk.stop(a)
	}
}
