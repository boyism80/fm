package load

import (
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
	route   func() ([]bot.Outbound, types.Point[int16], bool)
	packets []bot.Outbound
	next    int
	at      time.Time
	routed  bool
	mapID   uint32
}

func newMoveExec(a *BotActor, target types.Point[int16]) *moveExec {
	return &moveExec{route: func() ([]bot.Outbound, types.Point[int16], bool) { return a.b.Route(a.wz, target) }, mapID: a.b.Map}
}

// newPortalWalk walks to where the client takes portal p.
func newPortalWalk(a *BotActor, p wz.Portal) *moveExec {
	return &moveExec{route: func() ([]bot.Outbound, types.Point[int16], bool) { return a.b.RouteToPortal(a.wz, p) }, mapID: a.b.Map}
}

func (e *moveExec) tick(a *BotActor) status {
	if a.b.Map != e.mapID {
		return failWith("TRANSFERRED")
	}
	if !e.routed {
		e.routed = true
		packets, _, ok := e.route()
		if !ok {
			return failWith("NO_ROUTE")
		}
		e.packets, e.at = packets, a.now
	}
	for e.next < len(e.packets) && !a.now.Before(e.at) {
		pkt := e.packets[e.next]
		e.next++
		if err := a.b.Send(pkt); err != nil {
			return failWith("SEND")
		}
		e.at = e.at.Add(sent(a, pkt))
	}
	if e.next < len(e.packets) || a.now.Before(e.at) {
		return status{kind: running}
	}
	return status{kind: done}
}

// sent returns how long the client takes to play the move packet it sent.
func sent(a *BotActor, pkt bot.Outbound) time.Duration {
	move, ok := pkt.(*request.MovePlayer)
	if !ok {
		return 0
	}
	a.metrics.add(&a.metrics.Moves, 1)
	var total time.Duration
	for _, frag := range move.Fragments {
		switch f := frag.(type) {
		case *dto.AbsoluteLifeMovement:
			total += time.Duration(f.Duration) * time.Millisecond
		case *dto.JumpDownMovement:
			total += time.Duration(f.Duration) * time.Millisecond
		}
	}
	return total
}

// moving reports whether a walk is still being played; the client neither regenerates nor attacks meanwhile.
func (e *moveExec) moving(a *BotActor) bool {
	return e.routed && (e.next < len(e.packets) || a.now.Before(e.at))
}

func (e *moveExec) receive(a *BotActor, pkt any) {}

// stop drops the packets not yet sent; the bot stays where the last one sent left it.
func (e *moveExec) stop(a *BotActor) {
	e.packets = e.packets[:e.next]
}

// portalExec walks to a portal and asks to go through it, then waits for the server to move the bot.
type portalExec struct {
	name   string
	walk   *moveExec
	sentAt time.Time
	from   uint32
}

func newPortalExec(a *BotActor, name string) *portalExec {
	return &portalExec{name: name, from: a.b.Map}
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
				e.walk = newPortalWalk(a, p)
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
	if err := a.b.Send(&request.Warp{Target: 0xFFFFFFFF, PortalName: e.name}); err != nil {
		return failWith("SEND")
	}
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
