package load

type orderState uint8

const (
	orderWaiting orderState = iota
	orderRunning
	orderDone
	orderFailed
)

// order is one action of the bot's plan, with the executor that runs it once it starts.
type order struct {
	act   *Action
	state orderState
	exec  executor
}

// orders is the plan the bot runs: the actions the brain put, one at a time in the order they were put. The brain is
// asked again only when the plan runs out or something happens, and a plan it puts again while it runs keeps running.
type orders struct {
	list    []*order
	running *order
}

// put makes acts the bot's plan and starts its first order, and reports whether the plan changed: the plan already
// running from its first order on goes on as it is.
func (o *orders) put(a *BotActor, acts []*Action) bool {
	if o.holds(acts) {
		return false
	}
	o.clear(a)
	for _, act := range acts {
		o.list = append(o.list, &order{act: act})
	}
	o.next(a)
	return true
}

func (o *orders) holds(acts []*Action) bool {
	if o.running == nil {
		return false
	}
	var rest []*order
	for _, ord := range o.list {
		if ord == o.running || ord.state == orderWaiting {
			rest = append(rest, ord)
		}
	}
	if len(rest) != len(acts) {
		return false
	}
	for i, ord := range rest {
		if !ord.act.same(acts[i]) {
			return false
		}
	}
	return true
}

// next starts the first order still waiting, and reports whether there was one.
func (o *orders) next(a *BotActor) bool {
	for _, ord := range o.list {
		if ord.state == orderWaiting {
			ord.state, ord.exec = orderRunning, ord.act.executor(a)
			o.running = ord
			return true
		}
	}
	return false
}

// finish ends the running order as done or failed and returns its action.
func (o *orders) finish(ok bool) *Action {
	ord := o.running
	ord.state, ord.exec = orderFailed, nil
	if ok {
		ord.state = orderDone
	}
	o.running = nil
	return ord.act
}

// clear stops the running order and drops the plan.
func (o *orders) clear(a *BotActor) {
	if o.running != nil {
		o.running.exec.stop(a)
	}
	o.list, o.running = nil, nil
}
