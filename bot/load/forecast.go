package load

import (
	"maps"
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

// forecastOffsets are where, along the floor under a spawn point, the bot may stand to strike the crowd there: on the
// point and up to a short walk to either side, before it or in among the mobs.
var forecastOffsets = []int16{-200, -100, 0, 100, 200}

// crowd is the mobs alive at a spawn point of a map the bot forecasts, of the full count the point keeps on average,
// and the meso one of them brings on average (mobDrops). The counts are expected ones: a map that keeps fewer
// mobs than its points hold fills points it takes at random, so each holds its share of the map's limit.
type crowd struct {
	pos   types.Point[int16]
	floor *lane
	mob   *wz.Mob
	body  types.Rect[int32]
	// stands are where on its floor the bot may stand to strike it (forecastOffsets).
	stands []types.Point[int16]
	// spots are where its mobs may be while the bot goes for others (mobSpots), each alike.
	spots []types.Point[int16]
	full  float64
	alive float64
	meso  float64
	// comes is how the mobs of the map come at the bot at each of its stands, worked out the first time a lap needs it:
	// it is the same for every attack and every lap that stands the bot there.
	comes []*arrivals
}

// arrivals is how the mobs of a map come at the bot where it stands (harm.approach): each crowd's chasing it from where
// they stand, or from each spot they may be at, and the roamers.
type arrivals struct {
	chase []*approach
	stay  [][]approach
	roam  []approach
}

// dropWorth is the meso a drop row brings the bot a kill on average: its chance by the server's drop rate, at most a
// sure drop, of its meso by the meso rate, or of what the item is worth to it (itemWorth). A row only a quest shows the
// bot drops it nothing.
func (a *BotActor) dropWorth(d wz.Drop) float64 {
	rates := a.brain.world.rates
	chance := min(float64(d.Prob)*rates.Drop, 1)
	if d.Item == 0 {
		return chance * d.MeanMeso() * rates.Meso
	}
	if a.wz.DropQuest(d) != 0 {
		return 0
	}
	count := 1.0
	if d.Min != 0 && d.Max != 0 {
		count = float64(d.Min+d.Max) / 2
	}
	return chance * count * float64(a.itemWorth(d.Item))
}

// mobDrops is the meso the drops of a kill of mob id bring the bot on average (dropWorth).
func (a *BotActor) mobDrops(id uint32) float64 {
	meso := 0.0
	for _, d := range a.wz.MobDrops[id] {
		meso += a.dropWorth(d)
	}
	return meso
}

// crowds are the mobs the spawn points of map m keep, as many at each as it refills to, and where on its floor the
// bot may stand to strike each: a map that keeps fewer than its points hold (MobLimit) keeps each by that share.
func (a *BotActor) crowds(m *wz.Map, z zone) []*crowd {
	var crowds []*crowd
	capacity := 0.0
	worths := make(map[uint32]float64)
	for _, key := range slices.Sorted(maps.Keys(m.MobSpawns)) {
		sp := m.MobSpawns[key]
		mob := a.wz.Monsters[sp.ID]
		if mob == nil || mob.Boss || sp.MobTime > 0 {
			continue
		}
		floor := lanes.find(m, sp.Position)
		if floor == nil {
			continue
		}
		// A point refills a mob that walks or flies while it holds fewer than two (MobSpawn.ready).
		full := 1.0
		if sp.MobTime == 0 && mob.Mobile {
			full = 2
		}
		meso, ok := worths[sp.ID]
		if !ok {
			meso = a.mobDrops(sp.ID)
			worths[sp.ID] = meso
		}
		capacity += full
		// A party member's zone keeps the spawn points in it, the map's mob limit still shared by all.
		if !z.holds(m, sp.Position) {
			continue
		}
		c := &crowd{pos: sp.Position, floor: floor, mob: mob, body: mob.BodyAt(sp.Position, false), full: full, meso: meso, spots: mobSpots(mob, sp.Position, floor)}
		for _, off := range forecastOffsets {
			x := min(max(float64(c.pos.X)+float64(off), floor.left), floor.right)
			_, y := floor.at(x)
			c.stands = append(c.stands, types.Point[int16]{X: int16(x), Y: int16(y)})
		}
		crowds = append(crowds, c)
	}
	if limit := float64(m.MobLimit); limit > 0 && capacity > limit {
		for _, c := range crowds {
			c.full *= limit / capacity
		}
	}
	return crowds
}

// roamStep is how far apart along its floor the forecast looks for a mob that roams it.
const roamStep = 200

// roamer is a place a boss of a map may be at, and the chance that it is there.
type roamer struct {
	pos   types.Point[int16]
	floor *lane
	mob   *wz.Mob
	share float64
}

// mobSpots are where a mob left alone may be by the time the bot comes by: anywhere along the floor under its spawn
// point alike where it walks, else at its point.
func mobSpots(mob *wz.Mob, at types.Point[int16], floor *lane) []types.Point[int16] {
	if !mob.Mobile || mob.Fly {
		return []types.Point[int16]{at}
	}
	n := int((floor.right-floor.left)/roamStep) + 1
	spots := make([]types.Point[int16], n)
	for i := range n {
		x := floor.left + (float64(i)+0.5)*(floor.right-floor.left)/float64(n)
		_, y := floor.at(x)
		spots[i] = types.Point[int16]{X: int16(x), Y: int16(y)}
	}
	return spots
}

// roamers are the bosses of map m, which the bot does not go after but which strike it as it hunts the rest. One is
// there all the while, as the hunters leave it alive, on the floor under one of its points: anywhere along it alike
// where it walks, for nothing but the bot draws it to a place.
func (a *BotActor) roamers(m *wz.Map) []roamer {
	var list []roamer
	for _, key := range slices.Sorted(maps.Keys(m.MobSpawns)) {
		sp := m.MobSpawns[key]
		mob := a.wz.Monsters[sp.ID]
		if mob == nil || !mob.Boss || sp.MobTime < 0 {
			continue
		}
		points := sp.Positions
		if len(points) == 0 {
			points = []types.Vector2[int16]{sp.Position}
		}
		for _, pos := range points {
			at := types.Point[int16](pos)
			floor := lanes.find(m, at)
			if floor == nil {
				continue
			}
			spots := mobSpots(mob, at, floor)
			for _, spot := range spots {
				list = append(list, roamer{pos: spot, floor: floor, mob: mob, share: 1 / float64(len(points)*len(spots))})
			}
		}
	}
	return list
}

// refill is how a map brings back the mobs of its spawn points (the game's Map.TickMobSpawns): once an interval, the
// field ticking each second, it puts out a share of the mobs it lacks, one at most from a point, and none from a point
// whose mob died less than wait ago. So many hunters strike the map down meanwhile, each on its own lap of it.
type refill struct {
	interval, wait, share, hunters float64
}

// refillOf is the refill of map m with so many hunters on it: a dead mob holds its point for 4 seconds, less 0.4 for
// each of them and 2 at least, or twice that (MobSpawn.removed).
func refillOf(m *wz.Map, hunters int) refill {
	return refill{interval: math.Max(m.MobSpawnInterval.Seconds(), 1), wait: math.Max(2, 4-0.4*float64(hunters)) * 1.5 * m.MobRespawnDelayRate,
		share: 1 / float64(m.MobSpawnQuotaDivisor), hunters: float64(hunters)}
}

// after is when n refills have come on average since a point's last mob died.
func (r refill) after(n float64) float64 { return r.wait + n*r.interval }

// rounds is how many refills fill a point that holds two again, or, where each brings a share of what lacks, all but.
func (r refill) rounds() float64 { return math.Ceil(2 / r.share) }

// held is how many of the full mobs of a point the bot finds back on average as it comes round to it once a lap of
// the seconds given. Each other hunter struck the point down once in that time too, at any moment of it, so a mob is
// back only where none of them came since: the chance that none did falls from one to nothing over the lap.
func (r refill) held(full, lap float64) float64 {
	// since is the seconds from a to b after the point was last struck down, each counted by the chance that it still
	// was not struck again.
	since := func(a, b float64) float64 {
		return lap / r.hunters * (math.Pow(1-a/lap, r.hunters) - math.Pow(1-b/lap, r.hunters))
	}
	found, lacks := 0.0, full
	for from := r.wait; from < lap; from += r.interval {
		comes := min(1, lacks*r.share)
		found += comes * since(from, min(from+r.interval, lap)) / r.interval
		lacks -= comes
	}
	return found
}

// hunters is how many hunt map id with the bot there, each on its own lap: the bot, and those of the run outside its
// party that chose the ground on its channel (roster.crowd). Its mates take other pieces of the ground, or share its
// piece by what they earn there together (BotActor.zone), and come in no other's way.
func (a *BotActor) hunters(id uint32) int {
	return 1 + a.roster.crowd(id, a.b.Channel(), a.mates())
}

// ceiling is the most exp and meso a second forecast can find on map id, within zone z of it (all of it for nil), for
// one of so many hunters there: its part of every mob the map puts out, killed as it comes.
func (a *BotActor) ceiling(id uint32, z zone, hunters int) (exp, meso float64) {
	m := a.wz.Maps[id]
	if m == nil {
		return 0, 0
	}
	back := refillOf(m, hunters)
	for _, c := range a.crowds(m, z) {
		comes := min(1, c.full*back.share)
		exp += comes * float64(c.mob.EXP)
		meso += comes * c.meso
	}
	each := back.interval * float64(hunters)
	return exp * a.expUp() / each, meso / each * a.ledger.share(id)
}

// knownSeconds is how many seconds of hunting a ground what the bot knew of it before weigh as much as: what it
// found in fewer is held to that.
const knownSeconds = 60

// yield is how much of its forecasts ground id yields the bot: what hunting there earned for the time it took, less
// what its deaths there cost (losses), so a ground that takes what it gives yields nothing, with what bots of its class
// found there before (lore); held to what its mobs yielded on the other grounds (mobsYielded) as if that had been found
// in knownSeconds there.
func (a *BotActor) yield(id uint32) float64 {
	return a.borneOut(id, func(h foundHunt) tally { return h.exp })
}

// potionYield is how much of the potions its forecasts say ground id takes the bot drinks there, as yield is of their
// exp: they do not see all a hunt meets. Kept by the bot alone, what a hunt drank was unknown to the next one, and bots went
// to a ground that cost them 150 meso a second as one that paid, run after run (docs/bot-history.ko.md 2026-12-22).
func (a *BotActor) potionYield(id uint32) float64 {
	return a.borneOut(id, func(h foundHunt) tally { return h.potions })
}

// borneOut is how much of one side of its forecasts of ground id comes true for the bot, by what it and the bots of its
// class found there, held to what its mobs say of it (mobsYielded) for knownSeconds.
func (a *BotActor) borneOut(id uint32, side func(foundHunt) tally) float64 {
	known := a.brain.world.lore.grounds(constant.ClassType(a.b.Class))[id]
	return side(a.hunted(id, a.losses())).add(side(known)).share(a.mobsYielded(id, side))
}

// tellLore tells the lore what the bot found on its grounds so far.
func (a *BotActor) tellLore() {
	lost := a.losses()
	grounds := make(map[uint32]foundHunt, len(a.ledger.yields))
	for id := range a.ledger.yields {
		grounds[id] = a.hunted(id, lost)
	}
	a.brain.world.lore.record(a.b.Name, constant.ClassType(a.b.Class), int(a.b.Level), grounds, a.pointPaid)
}

// hunted is what the bot found hunting ground id: the time it hunted there, with the time its deaths there cost, in how
// much of that the forecasts would have earned what it has left of it, and what it drank there (ledger.drank).
func (a *BotActor) hunted(id uint32, lost map[uint32]loss) foundHunt {
	ratio, spent, _, _ := a.ledger.yielded(id)
	seconds := spent + lost[id].seconds
	return foundHunt{exp: tally{found: ratio*spent - lost[id].exp, told: seconds, seconds: seconds}, potions: a.ledger.drank(id)}
}

// mobsYielded is how much of one side of its forecasts map id would yield by what its mobs yielded where the bot or bots
// of its class before it (lore) hunted them: each ground hunted yielded what it did (hunted) for the mobs it keeps, by the
// share of its exp each keeps, and map id yields that for each of its mobs by the share of its exp the mob keeps. What
// a forecast misses is mostly the mobs': how hard they hit, how far a hit throws the bot, and how they crowd it as it
// climbs to them, which hold on every ground they keep. A mob its class met little is held to what the class earns of
// its forecasts everywhere times what the mob yields every class (hunts.fit). Held to the class's own grounds alone, a
// Fighter 95 that met one ground, which yields a third of its forecast, held every other ground to a third as well and
// hunted there ten minutes at a tenth of the exp of another; held to what every class earned on the mob, it took the
// Bishop's own play along, which earns two or three times its forecast on low grounds, and drew a Marauder 95 and a
// Dark Knight 125 down to them at a third of their exp; held to how the mob did for each class against that class's
// grounds together, a class that hunted one ground took its yield for its own play and was back where the Fighter was
// (docs/bot-history.ko.md 2026-12-21). What the bot's deaths cost is left to the mobs that killed it: counted in what
// the class earns, it lowered every ground alike, and a bot died on one ground again and again. That in turn is held
// to a forecast that comes true: taken at its forecast, every ground the bot had not hunted outscored the ones it had,
// and a Hero 150 went to eight grounds in ten minutes, one a minute, at a third of the exp of one that stayed
// (docs/bot-history.ko.md 2026-12-10).
func (a *BotActor) mobsYielded(id uint32, side func(foundHunt) tally) float64 {
	m := a.wz.Maps[id]
	if m == nil {
		return 1
	}
	shared := make(map[uint32]map[uint32]float64)
	shares := func(ground uint32) map[uint32]float64 {
		if exp, ok := shared[ground]; ok {
			return exp
		}
		exp := make(map[uint32]float64)
		total := 0.0
		if m := a.wz.Maps[ground]; m != nil {
			for _, sp := range m.MobSpawns {
				if mob := a.wz.Monsters[sp.ID]; mob != nil && !mob.Boss && sp.MobTime == 0 {
					exp[sp.ID] += float64(mob.EXP)
					total += float64(mob.EXP)
				}
			}
		}
		for mob := range exp {
			exp[mob] /= total
		}
		shared[ground] = exp
		return exp
	}

	class := constant.ClassType(a.b.Class)
	known := hunts{}
	for c, grounds := range a.brain.world.lore.known {
		known[c] = make(map[uint32]tally)
		for ground, h := range grounds {
			if ground != id && a.wz.Maps[ground] != nil {
				known[c][ground] = side(h)
			}
		}
	}
	if known[class] == nil {
		known[class] = make(map[uint32]tally)
	}
	mobs := make(map[uint32]tally)
	lost := a.losses()
	for ground := range a.ledger.yields {
		if ground == id || a.wz.Maps[ground] == nil {
			continue
		}
		known[class][ground] = known[class][ground].add(side(a.hunted(ground, nil)))
	}
	for ground, t := range known[class] {
		own, plain := side(a.hunted(ground, lost)), side(a.hunted(ground, nil))
		for mob, share := range shares(ground) {
			mobs[mob] = mobs[mob].add(tally{
				found:   (t.found - plain.found + own.found) * share,
				told:    (t.told - plain.told + own.told) * share,
				seconds: (t.seconds - plain.seconds + own.seconds) * share,
			})
		}
	}

	bias, effects := known.fit(shares)
	yield := 0.0
	for mob, share := range shares(id) {
		prior := bias[class]
		if effect, ok := effects[mob]; ok {
			prior *= effect
		}
		yield += share * mobs[mob].share(prior)
	}
	return yield
}

// forecast is the exp a second the bot would earn hunting map id beside those who hunt it now (hunters), how many mobs
// a crowd it strikes holds on average, the HP and MP it spends a second there, the meso its stars, bullets or arrows
// cost a second (ammoCost), and the meso its kills bring a second (dropWorth), at what its losses cost it in seconds
// of hunting (prices; a death's are the way back, and the exp it takes comes off what the lap earns). It plays one lap
// of the map as a hunter does: from the floor that keeps the most exp, under a spawn point with mobs left it strikes,
// with its best attack from its best place on that floor, the crowd it reaches there until that crowd is dead, then
// walks the route graph (ropes, jumps and floors) to the nearest point with mobs left, and turns back to where it
// began after the crowd that leaves the lap earning most a second. Its drops pile up where they fell, and it goes round
// them once in the time they lie (huntExec.drop), or while it waits for mobs. The walks go from
// spawn point to spawn point, as the place it strikes from lies on the floor beside its point: they are the same at
// any price, so the next choice of ground finds them again (Bot.Walks). A lap finds the mobs the map brought back
// since the last one (refill), so a short one finds few. The others on the map play such laps too, so the bot finds at
// a crowd what came back since the last of them struck it down (refill.held): the more of them, the longer a lap has
// to be to find as much. A spread map loses its time to the walks; a crowded one to nothing but the strikes. Blows
// land as they do on the hunt (huntExec.exposure): from each mob left near the place the bot strikes from, its crowd's
// and the others', and the bosses of the map (roamers), for as long as it stands there, and a hit throws it into a
// flight and, where it comes down off its floor, costs the way back (Bot.Falls), so a crowd it kills in fewer strikes
// lands fewer blows. A walk between crowds lands those of the mobs it passes, which roam their floors (mobSpots), but
// not of those it goes for, struck as they come within reach. A place where a hit throws it below every floor is none
// it strikes from. At a level above the bot's, it is what the bot will earn there once it has that level (matured),
// alone on the map.
func (a *BotActor) forecast(id uint32, cost prices, boost, level int) lapped {
	if level > int(a.b.Level) {
		if a.later == nil || int(a.later.b.Level) != level {
			a.later = a.matured(level)
		}
		l := a.later.lap(id, cost, boost, nil, 1)
		l.income *= a.ledger.share(id)
		return l
	}
	l := a.lap(id, cost, boost, nil, a.hunters(id))
	l.income *= a.ledger.share(id)
	return l
}

// lapped is what a lap of a map (BotActor.lap) earns: the exp a second with the MP and HP priced (rate) and with
// nothing priced (pace), the mobs a strike hits, the HP, MP, projectiles and meso a second, and the seconds the HP it
// spends is priced at an exp (hpPrice), which a healer beside it takes off. safe is the rate the same lap would earn if
// its drinks kept up with every blow but one that kills at all the bot's HP: no potion that fills faster earns more
// than that less what it costs more. The bot hunts the lap of the best rate.
type lapped struct {
	rate, pace, targets, hpUse, mpUse, ammo, income, seconds, hpPrice, safe float64
}

// lap is the forecast of the bot's best lap of map id, within zone z of it (all of it for nil), as one of so many
// hunters there, with the attack of potion it keeps up (boost) in place of what one it drank adds now.
func (a *BotActor) lap(id uint32, cost prices, boost int, z zone, hunters int) lapped {
	m := a.wz.Maps[id]
	if m == nil {
		return lapped{}
	}
	crowds := a.crowds(m, z)
	if len(crowds) == 0 {
		return lapped{}
	}
	cost.dispel = a.rebuff(cost.mp)
	roamers := a.roamers(m)
	expUp := a.expUp()
	deathExp := 0.0
	if !m.KeepsExpOnDeath {
		deathExp = a.deathExp() / a.brain.world.rates.Exp
	}

	// A hunting bot keeps its Shadow Partner out (skills.BUFFS; its kit carries the rocks it takes), so a ground is
	// weighed with the one it learned whether or not one is out as it chooses.
	s := a.stats()
	s.partner, _ = a.given(giftPartner)
	if s.weapon.casts {
		s.mad += boost - a.drunk()
	} else {
		s.pad += boost - a.drunk()
	}
	// Infinity is up for a part of the hunt, whether or not it is on as the bot chooses.
	mpShare := a.mpShare()
	// An attack finds its mobs in the same zone wherever it is made from, moved there (strikeZone.moved).
	// It holds the bot so many seconds, and goes again so many after a cast, which the bot spends on another.
	type attack struct {
		skill   uint32
		hold    float64
		again   float64
		mp      float64
		hp      float64
		ammo    float64
		limit   int
		zones   [2]strikeZone
		reaches [2]bool
	}
	// The bot keeps what the hardest blow of the ground takes of its HP and MP out of what it spends (spare), and a bot
	// with Berserk fights under its line.
	most := purse{hp: int(a.b.MaxHP), mp: int(a.b.MaxMP)}
	if d := a.berserk(); d != nil {
		most.hp = most.hp * min(d.X, 100) / 100
	}
	full := most
	harms := s.harms(a)
	spares := func(mob *wz.Mob) {
		hp, mp := s.hardestHit(a, mob, mean)
		most = purse{hp: max(min(most.hp, full.hp-int(hp)-1), 0), mp: max(min(most.mp, full.mp-int(mp)), 0)}
	}
	for _, c := range crowds {
		spares(c.mob)
	}
	for _, r := range roamers {
		spares(r.mob)
	}
	var attacks []attack
	add := func(skill uint32) {
		atk := attack{skill: skill, limit: a.mobCount(skill), hold: a.attackTime(skill, a.meanDelay(skill, s), a.mobCount(skill)).Seconds(),
			again: a.again(skill).Seconds(),
			mp:    float64(a.mpWant(skill)), hp: float64(a.hpCost(skill)), ammo: a.ammoCost(skill)}
		for i, left := range []bool{false, true} {
			atk.zones[i], atk.reaches[i] = a.meanArea(skill, s, types.Point[int16]{}, left)
		}
		attacks = append(attacks, atk)
	}
	add(0)
	for skill := range a.b.Skills {
		// One that costs more than the bot spends is none a hunt makes at all.
		if a.strikes(skill) && a.skill(skill) != nil && most.pays(purse{hp: a.hpCost(skill), mp: a.mpWant(skill)}) {
			add(skill)
		}
	}
	slices.SortFunc(attacks, func(p, q attack) int { return int(p.skill) - int(q.skill) })
	// The lap walks between the crowds' points and stands at their stands: what the route graph tells of them all is
	// asked at once, and found without it at the next choice of ground.
	var points, stands []types.Point[int16]
	for _, c := range crowds {
		if !slices.Contains(points, c.pos) {
			points = append(points, c.pos)
		}
		stands = append(stands, c.stands...)
	}
	walk := a.b.Walks(a.wz, id, points)
	fall := a.b.Falls(a.wz, id, stands)
	// nearest is the crowd of list the bot walks to soonest from at, and the seconds it walks. A point the route
	// graph does not reach is out of the lap: the bot never gets to its floor.
	nearest := func(at types.Point[int16], list []*crowd) (int, float64) {
		i, best := -1, math.Inf(1)
		for j, o := range list {
			if t, reach := walk(at, o.pos); reach && t.Seconds() < best {
				i, best = j, t.Seconds()
			}
		}
		return i, best
	}

	// engagement is the crowd the bot kills from one place: the exp it earns, the exp it loses to the deaths there and
	// the meso its kills drop, the seconds it takes with its MP and the blows it takes priced, the seconds it stands
	// there, the attack it opens with and the seconds until that goes again, the HP the blows and the MP its
	// spells and the blows spend, the exp and the seconds of those deaths that its drinks falling behind the blows bring
	// (risk), and the mobs it kills at each point.
	type engagement struct {
		skill                        uint32
		again                        float64
		at                           types.Point[int16]
		exp, lost, meso, took, stand float64
		hpUse, mpUse, ammo           float64
		riskLost, riskTook           float64
		killed                       map[*crowd]float64
	}
	// The strikes an attack kills a mob in, the i-th of the n it hits, are the same each time the lap weighs it.
	type blowKey struct {
		mob   *wz.Mob
		skill uint32
		i, n  int
	}
	blows := make(map[blowKey]float64)
	strikes := func(mob *wz.Mob, skill uint32, i, n int) float64 {
		key := blowKey{mob: mob, skill: skill, i: i, n: n}
		takes, ok := blows[key]
		if !ok {
			takes = s.strikes(a, foe{Mob: mob}, skill, i, n)
			blows[key] = takes
		}
		return takes
	}

	// engage is the crowd the bot kills from the floor under c, of which c is part: the bot came for c. cooling is the
	// seconds until a skill goes again as it comes.
	engage := func(c *crowd, cooling func(skill uint32) float64) engagement {
		var best engagement
		if c.comes == nil {
			c.comes = make([]*arrivals, len(c.stands))
		}
		for si, at := range c.stands {
			v := c.comes[si]
			if v == nil {
				v = &arrivals{chase: make([]*approach, len(crowds)), stay: make([][]approach, len(crowds))}
				c.comes[si] = v
			}
			chasing := func(k int) *approach {
				if v.chase[k] == nil {
					o := crowds[k]
					p := harms(o.mob).approach(o.mob, o.pos, at, o.floor == c.floor, true)
					v.chase[k] = &p
				}
				return v.chase[k]
			}
			staying := func(k int) []approach {
				if v.stay[k] == nil {
					o := crowds[k]
					h := harms(o.mob)
					v.stay[k] = make([]approach, len(o.spots))
					for j, spot := range o.spots {
						v.stay[k][j] = h.approach(o.mob, spot, at, o.floor == c.floor, false)
					}
				}
				return v.stay[k]
			}
			roaming := func() []approach {
				if v.roam == nil {
					v.roam = make([]approach, len(roamers))
					for k, r := range roamers {
						v.roam[k] = harms(r.mob).approach(r.mob, r.pos, at, r.floor == c.floor, false)
					}
				}
				return v.roam
			}
			// reached is the mobs an attack made here hits, and the crowds they are of, the nearest first.
			reached := func(atk attack, area strikeZone) ([]*crowd, float64) {
				var hit []*crowd
				n := 0.0
				for _, o := range crowds {
					if o.alive > 0 && (atk.skill != healSkill || o.mob.Undead) && area.meets(o.pos, o.body) {
						hit = append(hit, o)
						n += o.alive
					}
				}
				slices.SortFunc(hit, func(p, q *crowd) int {
					return int(absDiff(p.pos.X, at.X)) - int(absDiff(q.pos.X, at.X))
				})
				return hit, min(n, float64(atk.limit))
			}
			// lapse is what the bot does here from whole mobs to dead ones with an attack that goes again only after a while,
			// casts of which kill the n it hits, once the wait for its first is over: the attack that kills the same mobs
			// soonest goes on between its casts, and finishes what a sparing one leaves. ready is when it goes again.
			lapse := func(atk attack, hit []*crowd, n, casts, wait float64) (stand, mp, hp, ammo, ready float64) {
				for _, o := range attacks {
					if o.again > o.hold || o.skill == healSkill {
						continue
					}
					for side := range o.zones {
						if !o.reaches[side] {
							continue
						}
						_, m := reached(o, o.zones[side].moved(at))
						if m <= 0 {
							continue
						}
						takes := 0.0
						for _, c := range hit {
							t := strikes(c.mob, o.skill, 0, int(math.Ceil(m)))
							if t <= 0 {
								t = math.Inf(1)
							}
							takes = math.Max(takes, t)
						}
						if math.IsInf(takes, 1) {
							continue
						}
						rounds := math.Max(n/m, 1)
						for k := 1.0; k < casts+1; k++ {
							left := rounds * takes * math.Max(1-k/casts, 0)
							if traitOf(atk.skill).sparing {
								left = math.Max(left, rounds)
							}
							done := math.Max(k*atk.hold+left*o.hold, wait+(k-1)*atk.again+atk.hold)
							if stand == 0 || done < stand {
								stand, mp, hp, ammo, ready = done, k*atk.mp+left*o.mp, k*atk.hp+left*o.hp, k*atk.ammo+left*o.ammo, wait+k*atk.again
							}
						}
					}
				}
				if alone := wait + math.Ceil(casts-1)*atk.again + atk.hold; !traitOf(atk.skill).sparing && (stand == 0 || alone < stand) {
					stand, mp, hp, ammo, ready = alone, casts*atk.mp, casts*atk.hp, casts*atk.ammo, alone-atk.hold+atk.again
				}
				return stand, mp, hp, ammo, ready
			}
			for _, atk := range attacks {
				for side := range atk.zones {
					if !atk.reaches[side] {
						continue
					}
					area := atk.zones[side].moved(at)
					hit, n := reached(atk, area)
					exp, meso, casts, i := 0.0, 0.0, 1.0, 0.0
					killed, lived := make(map[*crowd]float64), make(map[*crowd]float64)
					for _, o := range hit {
						// A crowd's part of a mob is the chance it stands there: it counts by that share, and
						// takes as long to kill as a whole one.
						for left := o.alive; left > 0 && i < n; left-- {
							share := min(left, 1, n-i)
							takes := strikes(o.mob, atk.skill, int(i), int(math.Ceil(n)))
							i += share
							if takes <= 0 {
								continue
							}
							casts = math.Max(casts, takes)
							exp += share * float64(o.mob.EXP) * expUp
							meso += share * o.meso
							killed[o] += share
							lived[o] = math.Max(lived[o], takes-1)
						}
					}
					if killed[c] == 0 {
						continue
					}
					stand, mp, spent, ammo := casts*atk.hold, casts*atk.mp, casts*atk.hp, casts*atk.ammo
					again := 0.0
					if atk.again > atk.hold {
						if stand, mp, spent, ammo, again = lapse(atk, hit, n, casts, cooling(atk.skill)); stand == 0 {
							continue
						}
					}
					var x exposure
					for k, o := range crowds {
						// The strike that kills a mob takes it as it starts, so the mob lands its blows before that: one the
						// first strike kills lands none, and one that outlives it has a whole strike's time at least.
						if killed[o] > 0 {
							x.meet(chasing(k), killed[o]*min(lived[o], 1), max(lived[o], 1)*stand/casts)
						}
						if left := o.alive - killed[o]; left > 1e-9 {
							spots := staying(k)
							for j := range spots {
								x.meet(&spots[j], left/float64(len(o.spots)), stand)
							}
						}
					}
					roam := roaming()
					for k, r := range roamers {
						x.meet(&roam[k], r.share, stand)
					}
					x.mp *= mpShare
					x.end(stand, func(left bool) (time.Duration, time.Duration, bool) { return fall(at, left) }, a.recovery(cost, mp*mpShare/stand))
					if x.lost {
						continue
					}
					spells := mp * mpShare
					took := stand + spells*cost.mp + spent*cost.hp + x.over(cost)
					lost := x.deaths * deathExp
					if best.took == 0 || (exp-lost)/took > (best.exp-best.lost)/best.took {
						best = engagement{skill: atk.skill, again: again, at: at, exp: exp, lost: lost, meso: meso, took: took, stand: stand, hpUse: spent + x.blows*x.hp,
							mpUse: spells + x.blows*x.mp, ammo: ammo, riskLost: (x.deaths - x.sure) * deathExp,
							riskTook: (x.deaths - x.sure) * cost.death, killed: killed}
					}
				}
			}
		}
		return best
	}

	// passing is what a walk of so many seconds between the points of two crowds costs the bot in blows: half of it goes
	// by what is left about the one it leaves and half by what is about the one it goes to, each second as a stand of a
	// second there, for the bot walks on from the mobs it passes.
	passing := func(from, to *crowd, seconds float64) exposure {
		var x exposure
		for _, c := range []*crowd{from, to} {
			at := c.stands[len(c.stands)/2]
			for _, o := range crowds {
				if o.alive <= 0 {
					continue
				}
				h := harms(o.mob)
				for _, spot := range o.spots {
					p := h.approach(o.mob, spot, at, o.floor == c.floor, false)
					x.meet(&p, o.alive*seconds/float64(2*len(o.spots)), 1)
				}
			}
			for _, r := range roamers {
				p := harms(r.mob).approach(r.mob, r.pos, at, r.floor == c.floor, false)
				x.meet(&p, r.share*seconds/2, 1)
			}
		}
		x.mp *= mpShare
		at := to.stands[len(to.stands)/2]
		x.end(seconds, func(left bool) (time.Duration, time.Duration, bool) { return fall(at, left) }, a.recovery(cost, 0))
		return x
	}

	back := refillOf(m, hunters)
	// The lap begins on the floor whose points keep the most exp, at its middle point: a hunter settles where the mobs
	// are thickest and goes farther only while that pays.
	floors := make(map[*lane]float64)
	for _, c := range crowds {
		floors[c.floor] += c.full * float64(c.mob.EXP)
	}
	var rich []*crowd
	for _, c := range crowds {
		if len(rich) == 0 || floors[c.floor] > floors[rich[0].floor] {
			rich = []*crowd{c}
		} else if c.floor == rich[0].floor {
			rich = append(rich, c)
		}
	}
	slices.SortFunc(rich, func(p, q *crowd) int { return int(p.pos.X) - int(q.pos.X) })
	first := rich[len(rich)/2]
	// closed is a lap that comes round every so many seconds: what forecast gives, and the exp a second it earns with
	// nothing priced, from the exp, the exp lost to deaths, meso, the seconds of its strikes priced and plain, the HP,
	// MP and projectiles they spend, its walks, the round of its drops, made once while they lie, and the exp and
	// seconds of the deaths its drinks could spare it. A lap that ends sooner waits.
	closed := func(every, exp, lost, meso, took, stood, hpUsed, mpUsed, ammo, walked, round, targets, riskLost, riskTook float64) lapped {
		lie := constant.ItemExpireTime.Seconds()
		seconds := math.Max((stood+walked)*(lie+round)/lie, every)
		l := lapped{rate: (exp - lost) / (seconds + took - stood), pace: exp / seconds, targets: targets, hpUse: hpUsed / seconds,
			mpUse: mpUsed / seconds, ammo: ammo / seconds, income: meso / seconds, seconds: seconds,
			safe: (exp - lost + riskLost) / (seconds + took - riskTook - stood)}
		if exp > 0 {
			l.hpPrice = hpUsed * cost.hp / exp
		}
		return l
	}
	// lap plays the lap of the map that comes round every so many seconds, over what its crowds hold by then: from crowd
	// to nearest crowd, and back to where it began after the crowd that earns it most a second. One that has gone on past
	// longest is better played as a lap that long, over fuller crowds.
	lap := func(every, longest float64) lapped {
		for _, c := range crowds {
			c.alive = back.held(c.full, every)
		}
		var best lapped
		var exp, lost, meso, took, stood, walked, round, hpUsed, mpUsed, ammo, kills, riskLost, riskTook float64
		struck := 0
		ready := make(map[uint32]float64)
		// The bot comes to next from from, walking came seconds.
		from, next, came := first, first, 0.0
		var start, at, picked types.Point[int16]
		for next != nil && stood+walked < longest {
			e := engage(next, func(skill uint32) float64 { return math.Max(ready[skill]-stood-walked, 0) })
			at = next.pos
			if len(e.killed) == 0 {
				// Nothing the bot has kills the mobs here; they stay out of the lap.
				next.alive = 0
			}
			if kills == 0 {
				start, picked = at, at
			}
			exp, lost, meso, took, stood = exp+e.exp, lost+e.lost, meso+e.meso, took+e.took, stood+e.stand
			hpUsed, mpUsed, ammo = hpUsed+e.hpUse, mpUsed+e.mpUse, ammo+e.ammo
			riskLost, riskTook = riskLost+e.riskLost, riskTook+e.riskTook
			if e.again > 0 {
				ready[e.skill] = stood + walked - e.stand + e.again
			}
			for _, o := range crowds {
				n, ok := e.killed[o]
				if !ok {
					continue
				}
				// The shares add up to what the crowd held but for rounding, which would leave a sliver to walk back to.
				if o.alive -= n; o.alive < 1e-9 {
					o.alive = 0
				}
				kills += n
			}
			// The mobs it goes for it strikes as they come within reach: the walk to them passes the others.
			if x := passing(from, next, came); x.blows > 0 {
				lost += x.deaths * deathExp
				took += x.over(cost)
				hpUsed, mpUsed = hpUsed+x.blows*x.hp, mpUsed+x.blows*x.mp
				riskLost += (x.deaths - x.sure) * deathExp
				riskTook += (x.deaths - x.sure) * cost.death
			}
			if len(e.killed) > 0 {
				struck++
			}
			// The round of its drops goes on past the points of the crowds it killed, but for those the pet sweeps up
			// from where the bot struck them: walking round those too, a lap took a fifth longer than the bot hunts it
			// (docs/bot-history.ko.md 2026-12-21).
			var loot []*crowd
			swept := a.pet.sweeps(m, e.at)
			for _, o := range crowds {
				if e.killed[o] > 0 && !swept(o.pos) {
					loot = append(loot, o)
				}
			}
			for len(loot) > 0 {
				i, t := nearest(picked, loot)
				if i < 0 {
					break
				}
				round += t
				picked = loot[i].pos
				loot = slices.Delete(loot, i, i+1)
			}
			if kills > 0 {
				home := 0.0
				if t, ok := walk(at, start); ok {
					home = t.Seconds()
				}
				if l := closed(every, exp, lost, meso, took, stood, hpUsed, mpUsed, ammo, walked+home, round, kills/float64(struck), riskLost, riskTook); l.rate > best.rate {
					best = l
				}
			}
			var alive []*crowd
			for _, o := range crowds {
				if o.alive > 0 {
					alive = append(alive, o)
				}
			}
			from, next, came = next, nil, 0
			if i, t := nearest(at, alive); i >= 0 {
				next = alive[i]
				walked += t
				came = t
			}
		}
		return best
	}
	// The longer the lap, the fuller it finds its crowds: it is tried at each half of the intervals that fill them, as
	// many times longer as there are hunters to come round in it.
	var best lapped
	for n := 0.5; n <= back.rounds(); n += 0.5 {
		longest := back.after(n+0.5) * back.hunters
		if n == back.rounds() {
			longest = math.Inf(1)
		}
		if l := lap(back.after(n)*back.hunters, longest); l.rate > best.rate {
			best = l
		}
	}
	return best
}
