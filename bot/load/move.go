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

// moveExec sends the walk the client would send, each packet when the time of the one before has passed; the
// server and the bot both take the end of the last packet sent as where the bot is.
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

// newMoveExec walks to target, making on the way the attacks choose picks, if any.
func newMoveExec(a *BotActor, target types.Point[int16], choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.Route(a.wz, target, last, strike, a.mobs.fire())
	}
	return e
}

// newPortalWalk walks to where the client takes portal p.
func newPortalWalk(a *BotActor, p wz.Portal, choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.RouteToPortal(a.wz, p, last, strike, a.mobs.fire())
	}
	return e
}

// newLeap jumps toward dir and attacks in the air with what choose picks; turn faces back after the takeoff.
func newLeap(a *BotActor, dir int, turn bool, choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map, anchored: true}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.Leap(a.wz, dir, turn, last, strike)
	}
	return e
}

// newKnock plays the flight of a hit's push (vx, vy) and attacks in the air with what choose picks, if any.
func newKnock(a *BotActor, vx, vy float64, choose strikeChoice) *moveExec {
	e := &moveExec{mapID: a.b.Map, anchored: true}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, strike := e.plan(a, choose, start)
		return a.b.Knock(a.wz, vx, vy, last, strike)
	}
	return e
}

// newSlide plays the rest of the last attack's action where the character stands, with the slide it gives.
func newSlide(a *BotActor) *moveExec {
	e := &moveExec{mapID: a.b.Map, anchored: true}
	e.route = func(start time.Time) ([]bot.Outbound, types.Point[int16], bool) {
		last, _ := e.plan(a, nil, start)
		return a.b.Slide(a.wz, last)
	}
	return e
}

// plan starts the strikes of a new route that goes at start, and gives what is left then of the last attack; a walk with
// nothing to choose from makes the Final Attack still to come alone.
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

// span is how long the planned route plays.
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

// struck reports whether the planned route holds an attack the bot chose on it.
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
		// A walk goes on from where the character is: one knocked or put elsewhere since the route was planned walks
		// the route found from there.
		// The route climbs no rope and walks no floor where a mob would strike the character off it, and a mob that
		// came at one since the route was planned does too: the walk finds its way again around it before it goes
		// there, once, since the route found then is the one left. A character in the air flies on as it jumped,
		// so the walk finds its way again only where it stands or holds a rope. An attack planned on the MP the bot
		// had then that the MP left no longer pays, a hit having taken it since, makes it find its way again as well.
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

// prepare plans the route if it is not yet, sending none of it; false where the map leaves none. A route goes from
// where the character is: one whose first move starts elsewhere, as a dodge planned before a hit put the character
// elsewhere, is no way from here.
func (e *moveExec) prepare(a *BotActor) bool {
	if e.routed {
		return true
	}
	e.routed = true
	// The walk goes out after the moves sent before it, and the action of the last attack still holds its keys off and
	// its next attack back.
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

// moveLead is how long before the other clients play a move packet the bot sends it. Another client queues the
// paths it gets and plays them in turn, letting the queue grow up to its flush time plus 5 s before it jumps to the
// end (MovePath_Decode 0x5C8396); a queue that runs dry leaves the character on its last fragment, in the air or on
// a ladder, and every such wait delays the rest of the walk. A packet one flush ahead keeps the queue from running
// dry; an attack still goes out when the walk reaches it.
//
// A walk on a floor and a plain flight or climb go out once played (Bot.Play), as a player breaks a walk off to strike
// or to turn at any moment and a hit breaks a flight off where it finds the character, and what leaves the floor goes
// out from there on. The half second ahead had the bot walk on up to a second past each choice, find the mobs
// elsewhere by then and choose again, in steps of 30 px with a stop between (docs/bot-history.ko.md 2026-12-10). A
// Flash Jump, a jump down and a teleport still go a flush ahead.
func moveLead(on int16, move *request.MovePlayer) time.Duration {
	if on > 0 || bot.Playable(move.Fragments) {
		return 0
	}
	return offFloorLead
}

const offFloorLead = 500 * time.Millisecond

// play has the character where the move it plays leaves it now, and sends the move once it has played it:
// true then, or when it plays none.
func (a *BotActor) play() (bool, error) {
	if !a.b.Playing() {
		return true, nil
	}
	done, err := a.b.Played(a.now)
	if err != nil || !done {
		return done, err
	}
	a.metrics.add(&a.metrics.Moves, 1)
	if a.played.Before(a.now) {
		a.played = a.now
	}
	return true, nil
}

// playTime is how long the client takes to play move.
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

// sent returns how long the client takes to play the move packet it sent, and queues that after the moves sent
// before.
func sent(a *BotActor, pkt bot.Outbound) time.Duration {
	move, ok := pkt.(*request.MovePlayer)
	if !ok {
		return 0
	}
	a.metrics.add(&a.metrics.Moves, 1)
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

// footstep is where a move puts the character at a time.
type footstep struct {
	at  time.Time
	pos types.Point[int16]
}

// place is where the character is now on the moves the bot sent, which go out ahead of their play (moveLead): the
// server has it at the end of the last one.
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

// moving reports whether a walk is still being played; the client neither regenerates nor attacks meanwhile.
func (e *moveExec) moving(a *BotActor) bool {
	return e.routed && (e.next < len(e.packets) || a.now.Before(e.at))
}

func (e *moveExec) receive(a *BotActor, pkt any) {}

// cut drops the packets not yet sent and breaks off the walk on a floor the character plays where it is, leaving it in
// its stride for what comes next to go on from; one that comes to nothing rests (rest).
func (e *moveExec) cut(a *BotActor) {
	// A character in the air flies on as it jumped, striking on its way: there is nothing to break off.
	if a.b.Playing() && a.b.Foothold == 0 {
		return
	}
	e.packets = e.packets[:e.next]
	if !a.b.Playing() {
		return
	}
	if err := a.b.Cut(a.now); err == nil {
		a.metrics.add(&a.metrics.Moves, 1)
	}
	e.at = a.now
}

// rest lets a character left in its stride on a floor come to a stop, as one whose player lets go of the keys.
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

// holds reports whether the character is where the walk's packets left it, so the rest of the walk goes on from there.
// Another move sent since, as the flight of a hit, put it elsewhere: that move has the character now.
func (e *moveExec) holds(a *BotActor) bool {
	here, _ := a.b.Position(a.wz)
	for _, pkt := range e.packets[e.next:] {
		if move, ok := pkt.(*request.MovePlayer); ok {
			return move.Position == here
		}
	}
	return false
}

// stop drops the packets not yet sent. The other clients play the character's last fragment until the next one
// comes, so a walk cut on its way ends with the character coming to rest where the last packet sent left it. The
// client records that rest while the character goes on acting, so the bot does not wait for it to play. A character
// the walk has in the air flies on as it jumped, keeping its speed and catching the rope it holds up for, so the walk
// goes on until it stands or holds a rope; one a hit threw off is the flight's, which plays on by itself.
func (e *moveExec) stop(a *BotActor) {
	if a.b.Playing() && a.b.Foothold != 0 {
		e.cut(a)
		return
	}
	if a.b.Playing() {
		end, err := a.b.Finish()
		if err != nil {
			return
		}
		a.metrics.add(&a.metrics.Moves, 1)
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

// portalExec walks to a portal and asks to go through it, then waits for the server to move the bot.
type portalExec struct {
	name   string
	choose strikeChoice
	walk   *moveExec
	sentAt time.Time
	from   uint32
}

// newPortalExec goes through the portal, making on the way the attacks choose picks, if any.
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
	// The walk asks for the portal where the client takes it.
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
