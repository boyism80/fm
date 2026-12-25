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

type order struct {
	act    *Action
	via    string
	reflex bool
	needs  []*order
	state  orderState
	exec   executor
}

type orders struct {
	list    []*order
	running *order
	aside   *order
	leaf    string
}

func (o *orders) put(a *BotActor, plan []*order, leaf string) {
	reflex := len(plan) > 0 && plan[0].reflex
	if reflex && o.leaf != leaf {
		o.clear(a)
	}
	o.leaf = leaf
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

func (o *orders) lay(a *BotActor, ord *order) {
	if o.aside != nil {
		if ord != nil && o.aside.act.same(ord.act) {
			return
		}
		if o.aside.exec != nil {
			o.aside.exec.stop(a)
		}
	}
	o.aside = ord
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

func (o *orders) active() bool {
	for _, ord := range o.list {
		if ord.state == orderWaiting || ord.state == orderRunning {
			return true
		}
	}
	return false
}

func (o *orders) next(a *BotActor) *order {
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

func (o *orders) beside(a *BotActor) (*order, bool) {
	ord := o.aside
	if ord == nil || ord.exec != nil {
		return nil, false
	}
	ord.state, ord.exec = orderRunning, ord.act.executor(a)
	return ord, true
}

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

func (o *orders) clear(a *BotActor) {
	if o.running != nil {
		o.running.exec.stop(a)
	}
	o.list, o.running = nil, nil
}
