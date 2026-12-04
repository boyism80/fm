package load

// travelExec takes the bot to a map one step at a time, each step the brain's way there from where the bot stands
// (`rules.go`): a portal, a return scroll, a taxi or a ship. A step that fails is blocked a while, so the next way
// asked goes around it.
type travelExec struct {
	to   uint32
	why  string
	step *Action
	exec executor
}

func newTravelExec(act *Action) *travelExec {
	return &travelExec{to: act.Map, why: act.Why}
}

func (e *travelExec) tick(a *BotActor) status {
	if e.exec == nil {
		if a.b.Map == e.to {
			return status{kind: done}
		}
		step, via := a.brain.rule(a, "go", e.to, e.why)
		if step == nil {
			return failWith("STUCK")
		}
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
