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
// the orders it needs are done. An order whose need failed or was skipped is skipped. A reflex cuts in before the
// plan and the order it stopped runs again from its start afterwards, but for an item it uses, which goes beside the
// plan while that runs on. The brain is asked again only when the plan runs out or something happens, and a plan it
// puts again while it runs keeps running.
type orders struct {
	list    []*order
	running *order
	// aside is the item a reflex uses beside the plan.
	aside *order
	// leaf is the path of the leaf the plan belongs to.
	leaf string
}

// put gives the bot a plan from the leaf at path leaf. A leaf's plan replaces the bot's plan; a reflex's goes before
// it, in place of what an earlier reflex put, since a reflex answers the facts of its own decision, and an item a
// reflex uses goes beside it in place of the last (Action.anytime). The plan of a leaf the bot has left is over, even
// when a reflex cuts in before the new leaf is asked. A plan already running goes on as it is: a leaf's from the
// running order to the last, a reflex's as the first orders.
func (o *orders) put(a *BotActor, plan []*order, leaf string) {
	reflex := len(plan) > 0 && plan[0].reflex
	if reflex && o.leaf != leaf {
		o.clear(a)
	}
	o.leaf = leaf
	if reflex && len(plan) == 1 && plan[0].act.anytime() {
		if o.aside != nil && o.aside.act.same(plan[0].act) {
			return
		}
		if o.aside != nil && o.aside.exec != nil {
			o.aside.exec.stop(a)
		}
		o.aside = plan[0]
		return
	}
	if o.holds(plan, reflex) {
		return
	}
	if !reflex {
		o.clear(a)
		o.list = plan
		return
	}

	if r := o.running; r != nil {
		r.exec.stop(a)
		r.state, r.exec = orderWaiting, nil
		o.running = nil
	}
	list := plan
	for _, ord := range o.list {
		if !ord.reflex {
			list = append(list, ord)
		}
	}
	o.list = list
}

func (o *orders) holds(plan []*order, prefix bool) bool {
	if o.running == nil {
		return false
	}
	var rest []*order
	for _, ord := range o.list {
		if ord == o.running || ord.state == orderWaiting {
			rest = append(rest, ord)
		}
	}
	if len(rest) < len(plan) || !prefix && len(rest) != len(plan) {
		return false
	}
	for i, ord := range plan {
		if !rest[i].act.same(ord.act) {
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

// next starts the first waiting order whose needs are done, and returns it; nil when the plan has run out or the
// order waits for the bot to land.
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
		if !ready {
			continue
		}
		if a.body.falling() && !ord.act.anytime() {
			return nil
		}
		ord.state, ord.exec = orderRunning, ord.act.executor(a)
		o.running = ord
		return ord
	}
	return nil
}

// beside starts the item a reflex put beside the plan, and returns it when it starts now.
func (o *orders) beside(a *BotActor) (*order, bool) {
	ord := o.aside
	if ord == nil || ord.exec != nil {
		return nil, false
	}
	ord.state, ord.exec = orderRunning, ord.act.executor(a)
	return ord, true
}

// finish ends the order, the running one or the item beside it, as done or failed and returns its action. A walk the
// order leaves under way comes to rest where its last packet left the character, as when the order is cut.
func (o *orders) finish(a *BotActor, ord *order, ok bool) *Action {
	ord.exec.stop(a)
	ord.state, ord.exec = orderFailed, nil
	if ok {
		ord.state = orderDone
	}
	switch ord {
	case o.running:
		o.running = nil
	case o.aside:
		o.aside = nil
	}
	return ord.act
}

// clear stops the running order and the item beside it, and drops the plan.
func (o *orders) clear(a *BotActor) {
	if o.running != nil {
		o.running.exec.stop(a)
	}
	if o.aside != nil && o.aside.exec != nil {
		o.aside.exec.stop(a)
	}
	o.list, o.running, o.aside = nil, nil, nil
}
