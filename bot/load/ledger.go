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

// ledgerSpan is how long one ledger line of the combat log covers.
const ledgerSpan = time.Minute

// pastimes are what a bot's time goes to, in the order the ledger writes them.
var pastimes = []string{"attack", "walk", "idle", "fall", "buff", "away"}

// ledger is where one bot's time went since its last line, and the exp and kills of that time. It also holds what the
// last forecast of each ground promised (forecast) and what hunting there yielded against that, and what the bot
// carried at the last tick (stock).
type ledger struct {
	last, since time.Time
	spent       map[string]time.Duration
	exp, kills  int64
	promise     map[uint32]promise
	yields      map[uint32]yield
	// lost is what the deaths on each ground cost (lose), and died the ground of the death whose way back is still under
	// way, 0 for none.
	lost              map[uint32]loss
	died              uint32
	takings, supplies int64
}

// promise is the exp a second a forecast of a ground holds out to the bot, and the meso of potions it says the hunt there
// drinks a second.
type promise struct{ exp, potions float64 }

// yield is the exp the bot earned hunting a ground against the exp the forecasts there promised for the same time,
// what its hunting there picked up and the supplies it used up there (kept), against the potions
// they promised (priced), and how many of the drops its kills left there it picked up (fell, took); its kills there, and
// the seconds of hunting its strikes there cost (paid).
type yield struct {
	earned, promised, seconds float64
	income, spend, priced     float64
	dropped, picked           float64
	kills, struck             float64
}

// loss is what deaths cost: the exp they took, in the seconds the forecast of their ground earns it in, and the seconds
// until the bot hunted again.
type loss struct{ exp, seconds float64 }

// pickedShare is the share of its drops a bot picks up: 77 bots of every class picked up 76% of their meso, their use
// items and their etc items alike in ten minutes, the rest left by the way the hunt went (docs/bot-history.ko.md
// 2026-12-10). A share found over fewer than pickedDrops drops is held to what is known without it.
const (
	pickedShare = 0.76
	pickedDrops = 100
)

// promises records what the forecast of ground id promises the bot hunting there, against which the time it then hunts
// there is held.
func (l *ledger) promises(id uint32, p promise) {
	if l.promise == nil {
		l.promise = make(map[uint32]promise)
	}
	l.promise[id] = p
}

// yielded is what hunting ground id earned against what its forecasts promised for the same time, how many seconds
// that held, and what its hunting picked up and the supplies it used up a second; all 0 where the bot has not hunted.
func (l *ledger) yielded(id uint32) (ratio, seconds, income, spend float64) {
	y := l.yields[id]
	if y.promised <= 0 || y.seconds <= 0 {
		return 0, 0, 0, 0
	}
	return y.earned / y.promised, y.seconds, y.income / y.seconds, y.spend / y.seconds
}

// huntRate is the exp a second, at the brain's price of exp, that the bot's hunting on its map earned over the time
// the ledger books there, or what the forecast of the ground promised before a minute of it.
func (a *BotActor) huntRate() float64 {
	rate := a.ledger.promise[a.b.Map].exp
	if y := a.ledger.yields[a.b.Map]; y.seconds >= ledgerSpan.Seconds() {
		rate = y.earned / y.seconds
	}
	return rate / a.brain.world.rates.Exp
}

// lose books what a death on ground id cost. A party shares it, for what kills one member is too hard for the ground
// they hunt together.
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

// deathExp is the exp a death out of town takes off the character, of as much as it has (the game's
// Character.deathPenalty).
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

// losses are what the deaths on each ground cost the bot, or its party a member.
func (a *BotActor) losses() map[uint32]loss {
	if c := a.crew; c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		return maps.Clone(c.lost)
	}
	return a.ledger.lost
}

// share is how much of what its kills drop on ground id the bot picks up: what it found there, held to what it found on
// all its grounds, and that to what bots do (pickedShare).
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

// fell books a drop a kill of the bot left on ground id, and took one it picked up there.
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

// drank is the supplies hunting ground id used up against the potions its forecasts promised for the same time.
func (l *ledger) drank(id uint32) tally {
	y := l.yields[id]
	return tally{found: y.spend, told: y.priced, seconds: y.seconds}
}

// hunted books time the bot spent on ground id other than away from the hunt, and the exp it earned there, while a
// forecast promises it some: what it earns where none does is held against nothing.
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

// kept books on ground id what the bot's stock changed by as it hunted there: the takings and the supplies it picked
// up, and the supplies it used up.
func (l *ledger) kept(id uint32, takings, supplies int64) {
	y, ok := l.yields[id]
	if !ok {
		return
	}
	y.income += float64(takings + max(supplies, 0))
	y.spend += float64(max(-supplies, 0))
	l.yields[id] = y
}

// killed books a kill of the bot on ground id, and paid what a strike it made there cost in seconds of hunting.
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

// spare is what a kill on ground id leaves the bot for its strikes, in the seconds of hunting a meso is worth to it:
// what it picked up there less what it drank for all but the strikes. False where it has killed none.
func (l *ledger) spare(id uint32, meso float64) (float64, bool) {
	y := l.yields[id]
	if y.kills == 0 {
		return 0, false
	}
	return max((y.income-y.spend)*meso+y.struck, 0) / y.kills, true
}

// bookDrop books a drop of the bot's own that it keeps as a kill leaves it and as the bot picks it up, before the drop
// is gone from what the bot sees (Bot.Update). A drop that lay there as the bot came in fell at no kill of this stay.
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

// pastime is what the bot spent the time from `at` on: in a hunt, the action of an attack or a keydown attack held
// between its shots, in the flight of a hit too (body.knocked); a fall to its floor or a hit's flight; in a hunt, a
// walk the character plays or the other clients still play, or neither; a buff; anything else is away from the hunt.
// A drink takes none of it (Action.anytime).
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

// account books the time since the last tick to what the bot spent it on, and writes the ledger's line to the combat
// log once it covers a span.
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

// stock is what the bot carries at what it is worth to it: its takings, its meso and what a shop pays for the loot it
// carries to sell (sells), and its supplies, the potions and scrolls it carries at what it paid for them (paid), or at
// the cheapest shop's price for those it did not buy. Buying and selling leave their sum the same, drinking takes a
// price off the supplies and picking up loot adds one to the takings, so their change over a hunt is what it earned
// and spent. Recharging or buying stars spends meso on what it does not count, and what it wears counts nothing.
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
