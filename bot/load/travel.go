package load

import (
	"fmt"
	"time"
)

// travelExec takes the bot to a map one step at a time, each step the brain's way there from where the bot stands
// (`rules.go`): a portal, a return scroll, a taxi or a ship. A step that fails is blocked a while, so the next way
// asked goes around it.
type travelExec struct {
	order *Action
	step  *Action
	exec  executor
}

func newTravelExec(act *Action) *travelExec {
	return &travelExec{order: act}
}

func (e *travelExec) tick(a *BotActor) status {
	if e.exec == nil {
		if a.b.Map == e.order.Map {
			return status{kind: done}
		}
		step, via := a.brain.rule(a, "go", e.order)
		if step == nil {
			return failWith("STUCK")
		}
		// The steps of the way strike with the order's attacks.
		step.Skills = e.order.Skills
		e.step, e.exec = step, step.executor(a)
		a.started(via, false, step, nil)
	}

	st := e.exec.tick(a)
	if st.kind != running {
		a.ended(e.step, st)
		e.step, e.exec = nil, nil
	}
	return status{kind: running}
}

func (e *travelExec) receive(a *BotActor, pkt any) {
	if e.exec != nil {
		e.exec.receive(a, pkt)
	}
}

func (e *travelExec) stop(a *BotActor) {
	if e.exec != nil {
		e.exec.stop(a)
	}
}

// warpExec takes the bot to a map at once by the GM map command: how a run with `ferry_warp` crosses the sea.
type warpExec struct {
	to     uint32
	sentAt time.Time
}

func newWarpExec(to uint32) *warpExec {
	return &warpExec{to: to}
}

func (e *warpExec) tick(a *BotActor) status {
	if a.b.Map == e.to {
		return status{kind: done}
	}
	if !e.sentAt.IsZero() {
		if a.now.Sub(e.sentAt) > answerTimeout {
			return failWith("NO_WARP")
		}
		return status{kind: running}
	}
	a.say(fmt.Sprintf("/맵이동 %d", e.to))
	e.sentAt = a.now
	return status{kind: running}
}

func (e *warpExec) receive(*BotActor, any) {}
func (e *warpExec) stop(*BotActor)         {}
