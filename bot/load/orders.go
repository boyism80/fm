package load

type orderState uint8

const (
	orderWaiting orderState = iota
	orderRunning
	orderDone
	orderFailed
	orderSkipped
)

var orderStates = [...]string{"waiting", "running", "done", "failed", "skipped"}

// order is one action of the bot's plan: the branch that asked for it, the orders of the same plan it needs done
// first, and the executor that runs it once it starts.
type order struct {
	act    *Action
	via    string
	reflex bool
	needs  []*order
	state  orderState
	exec   executor
}

// orders is the plan the bot runs: the actions the brain put, one at a time in the order they were put, each once
// the orders it needs are done. An order whose need failed or was skipped is skipped. The brain is asked again only
// when the plan runs out or something happens, and a plan it puts again while it runs keeps running.
type orders struct {
	list    []*order
	running *order
}

// put makes plan the bot's plan, and reports whether it changed: the plan already running from its running order on
// goes on as it is.
func (o *orders) put(a *BotActor, plan []*order) bool {
	if o.holds(plan) {
		return false
	}
	o.clear(a)
	o.list = plan
	return true
}

func (o *orders) holds(plan []*order) bool {
	if o.running == nil {
		return false
	}
	var rest []*order
	for _, ord := range o.list {
		if ord == o.running || ord.state == orderWaiting {
			rest = append(rest, ord)
		}
	}
	if len(rest) != len(plan) {
		return false
	}
	for i, ord := range rest {
		if !ord.act.same(plan[i].act) {
			return false
		}
	}
	return true
}

// active reports whether the plan still has an order running or waiting.
func (o *orders) active() bool {
	for _, ord := range o.list {
		if ord.state == orderWaiting || ord.state == orderRunning {
			return true
		}
	}
	return false
}

// next starts the first waiting order whose needs are done, and returns it; nil when the plan has run out.
func (o *orders) next(a *BotActor) *order {
	// A walk holds only while the bot stands where it led: an order that needs one the bot has left since walks there
	// again.
	for _, ord := range o.list {
		if ord.state != orderWaiting {
			continue
		}
		for _, need := range ord.needs {
			if need.state == orderDone && need.act.Kind == "go" && need.act.Map != a.b.Map {
				need.state = orderWaiting
			}
		}
	}

	for _, ord := range o.list {
		if ord.state != orderWaiting {
			continue
		}
		ready := true
		for _, need := range ord.needs {
			if need.state == orderFailed || need.state == orderSkipped {
				ord.state = orderSkipped
			}
			if need.state != orderDone {
				ready = false
			}
		}
		if ready {
			ord.state, ord.exec = orderRunning, ord.act.executor(a)
			o.running = ord
			return ord
		}
	}
	return nil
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
