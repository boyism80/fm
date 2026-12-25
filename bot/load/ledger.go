package load

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/response"
)

const ledgerSpan = time.Minute

var pastimes = []string{"attack", "walk", "idle", "fall", "buff", "away"}

type ledger struct {
	last, since       time.Time
	spent             map[string]time.Duration
	exp, kills        int64
	promise           map[uint32]promise
	yields            map[uint32]yield
	lost              map[uint32]loss
	died              uint32
	takings, supplies int64
}

type promise struct{ exp, potions float64 }

type yield struct {
	earned, promised, seconds float64
	income, spend, priced     float64
	dropped, picked           float64
	kills, struck             float64
}

type loss struct{ exp, seconds float64 }

const (
	pickedShare = 0.76
	pickedDrops = 100
)

func (l *ledger) promises(id uint32, p promise) {
	if l.promise == nil {
		l.promise = make(map[uint32]promise)
	}
	l.promise[id] = p
}

func (l *ledger) yielded(id uint32) (ratio, seconds, income, spend float64) {
	y := l.yields[id]
	if y.promised <= 0 || y.seconds <= 0 {
		return 0, 0, 0, 0
	}
	return y.earned / y.promised, y.seconds, y.income / y.seconds, y.spend / y.seconds
}

func (a *BotActor) huntRate() float64 {
	rate := a.ledger.promise[a.b.Map].exp
	if y := a.ledger.yields[a.b.Map]; y.seconds >= ledgerSpan.Seconds() {
		rate = y.earned / y.seconds
	}
	return rate / a.brain.world.rates.Exp
}

func (a *BotActor) lose(id uint32, cost loss) {
	lost := &a.ledger.lost
	if c := a.crew; c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		lost, cost = &c.lost, loss{exp: cost.exp / float64(c.size), seconds: cost.seconds / float64(c.size)}
	}
	if *lost == nil {
		*lost = make(map[uint32]loss)
	}
	sum := (*lost)[id]
	(*lost)[id] = loss{exp: sum.exp + cost.exp, seconds: sum.seconds + cost.seconds}
}

func (a *BotActor) deathExp() float64 {
	class := constant.ClassType(a.b.Class)
	if int(a.b.Level) >= len(a.wz.ExpTable) || class.Advancement() == 0 {
		return 0
	}
	cut := 0.2
	if class.Of(constant.ClassBowman) {
		cut = 0.08
	}
	return float64(a.wz.ExpTable[a.b.Level]) * (cut/float64(max(a.b.Luk, 1)) + 0.05)
}

func (a *BotActor) losses() map[uint32]loss {
	if c := a.crew; c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		return maps.Clone(c.lost)
	}
	return a.ledger.lost
}

func (l *ledger) share(id uint32) float64 {
	var all yield
	for _, y := range l.yields {
		all.dropped += y.dropped
		all.picked += y.picked
	}
	y := l.yields[id]
	whole := (all.picked + pickedShare*pickedDrops) / (all.dropped + pickedDrops)
	return (y.picked + whole*pickedDrops) / (y.dropped + pickedDrops)
}

func (l *ledger) fell(id uint32) {
	if y, ok := l.yields[id]; ok {
		y.dropped++
		l.yields[id] = y
	}
}

func (l *ledger) took(id uint32) {
	if y, ok := l.yields[id]; ok {
		y.picked++
		l.yields[id] = y
	}
}

func (l *ledger) drank(id uint32) tally {
	y := l.yields[id]
	return tally{found: y.spend, told: y.priced, seconds: y.seconds}
}

func (l *ledger) hunted(id uint32, took time.Duration, exp int64) {
	p := l.promise[id]
	if p.exp <= 0 {
		return
	}
	if l.yields == nil {
		l.yields = make(map[uint32]yield)
	}
	y := l.yields[id]
	y.seconds += took.Seconds()
	y.promised += p.exp * took.Seconds()
	y.priced += p.potions * took.Seconds()
	y.earned += float64(exp)
	l.yields[id] = y
}

func (l *ledger) kept(id uint32, takings, supplies int64) {
	y, ok := l.yields[id]
	if !ok {
		return
	}
	y.income += float64(takings + max(supplies, 0))
	y.spend += float64(max(-supplies, 0))
	l.yields[id] = y
}

func (l *ledger) killed(id uint32) {
	l.kills++
	if y, ok := l.yields[id]; ok {
		y.kills++
		l.yields[id] = y
	}
}

func (l *ledger) paid(id uint32, seconds float64) {
	if y, ok := l.yields[id]; ok {
		y.struck += seconds
		l.yields[id] = y
	}
}

func (l *ledger) spare(id uint32, meso float64) (float64, bool) {
	y := l.yields[id]
	if y.kills == 0 {
		return 0, false
	}
	return max((y.income-y.spend)*meso+y.struck, 0) / y.kills, true
}

func (a *BotActor) bookDrop(pkt any) {
	mine := func(d bot.Drop) bool { return d.Owner == a.b.CharID && a.keeps(d) }
	switch p := pkt.(type) {
	case *response.SpawnMeso:
		if p.Animation == constant.DropItemAnimationTypeLooting && mine(bot.Drop{Meso: p.Count, Owner: p.OwnerID}) {
			a.ledger.fell(a.b.Map)
		}
	case *response.SpawnItem:
		if p.Animation == constant.DropItemAnimationTypeLooting && mine(bot.Drop{ItemID: p.ItemModel.GetID(), Owner: p.OwnerID}) {
			a.ledger.fell(a.b.Map)
		}
	case *response.RemoveItem:
		if d, ok := a.b.Drops[p.OID]; ok && p.CharacterId == a.b.CharID && mine(d) {
			a.ledger.took(a.b.Map)
		}
	}
}

func (a *BotActor) pastime(at time.Time) string {
	r := a.orders.running
	hunting := r != nil && r.act.Kind == "hunt"
	switch {
	case hunting && (at.Before(a.acting) || a.held != nil):
		return "attack"
	case a.body.falling():
		return "fall"
	case r == nil:
		return "idle"
	case r.act.Kind == "cast":
		return "buff"
	case !hunting:
		return "away"
	case at.Before(a.played) || a.b.Playing():
		return "walk"
	}
	return "idle"
}

func (a *BotActor) account() {
	l := &a.ledger
	takings, supplies := a.stock()
	if l.last.IsZero() {
		l.last, l.since, l.spent = a.now, a.now, make(map[string]time.Duration)
		l.takings, l.supplies = takings, supplies
		return
	}
	kind, took := a.pastime(l.last), a.now.Sub(l.last)
	l.spent[kind] += took
	if id := l.died; id != 0 {
		if kind == "away" || a.b.HP == 0 {
			a.lose(id, loss{seconds: took.Seconds()})
		} else {
			l.died = 0
		}
	}
	if kind != "away" {
		l.hunted(a.b.Map, took, 0)
		l.kept(a.b.Map, takings-l.takings, supplies-l.supplies)
	}
	l.takings, l.supplies = takings, supplies
	a.metrics.passed(kind, took)
	l.last = a.now
	span := a.now.Sub(l.since)
	if span < ledgerSpan {
		return
	}
	parts := make([]string, 0, len(pastimes))
	for _, k := range pastimes {
		parts = append(parts, fmt.Sprintf("%s=%.1f", k, l.spent[k].Seconds()))
	}
	if a.pointPaid != nil {
		if spare, ok := l.spare(a.b.Map, a.pointPaid.meso); ok {
			a.pointPaid.spare = spare
		}
	}
	a.tellLore()
	_, _, income, spend := l.yielded(a.b.Map)
	a.combatLog.write(fmt.Sprintf("%s %s ledger %.0fs %s exp=%d kills=%d rate=%.0f worth=%d map=%d income=%.0f spend=%.0f",
		a.now.Format("15:04:05.000"), a.b.Name, span.Seconds(), strings.Join(parts, " "), l.exp, l.kills,
		float64(l.exp)/span.Seconds(), takings+supplies, a.b.Map, income, spend))
	clear(l.spent)
	l.since, l.exp, l.kills = a.now, 0, 0
}

func (a *BotActor) stock() (takings, supplies int64) {
	takings = int64(a.b.Meso)
	wt := a.stats().weaponType
	for _, tab := range []constant.InventoryType{constant.InventoryTypeEquipment, constant.InventoryTypeConsume, constant.InventoryTypeInstallation, constant.InventoryTypeETC} {
		for slot, item := range a.b.Items[tab] {
			switch {
			case slot < 0:
			case a.sells(tab, item.ItemID):
				takings += int64(a.wz.Items[item.ItemID].SellPrice(item.Count))
			case tab == constant.InventoryTypeConsume && !projectileFor(wt, item.ItemID):
				price, ok := a.paid[item.ItemID]
				if !ok {
					price = a.brain.world.prices[item.ItemID]
				}
				supplies += int64(item.Count) * int64(price)
			}
		}
	}
	return takings, supplies
}
