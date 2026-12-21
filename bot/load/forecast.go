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
	return exp / each, meso / each * a.ledger.share(id)
}

// knownSeconds is how many seconds of hunting a ground what the bot knew of it before weigh as much as: what it
// found in fewer is held to that.
const knownSeconds = 60

// yield is how much of its forecasts ground id yields the bot: what hunting there earned for the time it took, less
// what its deaths there cost (losses), so a ground that takes what it gives yields nothing; held to what its mobs
// yielded on the other grounds (mobsYielded) as if that had been found in knownSeconds there.
func (a *BotActor) yield(id uint32) float64 {
	earned, seconds := a.hunted(id, a.losses())
	return (earned + knownSeconds*a.mobsYielded(id)) / (seconds + knownSeconds)
}

// hunted is the time the bot hunted ground id, with the time its deaths there cost, and in how much of that the
// forecasts would have earned what it has left of it.
func (a *BotActor) hunted(id uint32, lost map[uint32]loss) (earned, seconds float64) {
	ratio, spent, _, _ := a.ledger.yielded(id)
	return ratio*spent - lost[id].exp, spent + lost[id].seconds
}

// mobsYielded is how much of its forecasts map id would yield by what its mobs yielded where the bot hunted them: each
// ground it hunted yielded what it did (hunted) for the mobs it keeps, by the share of its exp each keeps, and map id
// yields that for each of its mobs by the share of its exp the mob keeps. What a forecast misses is mostly the mobs':
// how hard they hit, how far a hit throws the bot, and how they crowd it as it climbs to them, which hold on every
// ground they keep. A mob the bot met little is held to what all its grounds yielded together, for the forecast also
// misses by the bot's own play, with what its deaths cost left to the mobs that killed it: counted there too, they
// lowered every ground alike, and a bot died on one ground again and again. That in turn is held to a forecast that
// comes true: taken at its forecast, every ground the bot had not hunted outscored the ones it had, and a Hero 150 went
// to eight grounds in ten minutes, one a minute, at a third of the exp of one that stayed (docs/bot-history.ko.md
// 2026-12-10).
func (a *BotActor) mobsYielded(id uint32) float64 {
	shares := func(m *wz.Map) map[uint32]float64 {
		exp := make(map[uint32]float64)
		total := 0.0
		for _, sp := range m.MobSpawns {
			if mob := a.wz.Monsters[sp.ID]; mob != nil && !mob.Boss && sp.MobTime == 0 {
				exp[sp.ID] += float64(mob.EXP)
				total += float64(mob.EXP)
			}
		}
		for mob := range exp {
			exp[mob] /= total
		}
		return exp
	}
	m := a.wz.Maps[id]
	if m == nil {
		return 1
	}
	type found struct{ earned, seconds float64 }
	held := func(f found, known float64) float64 {
		return (f.earned + knownSeconds*known) / (f.seconds + knownSeconds)
	}
	mobs := make(map[uint32]found)
	var all found
	lost := a.losses()
	for ground := range a.ledger.yields {
		hunted := a.wz.Maps[ground]
		if ground == id || hunted == nil {
			continue
		}
		plain, spent := a.hunted(ground, nil)
		all.earned += plain
		all.seconds += spent
		earned, seconds := a.hunted(ground, lost)
		for mob, share := range shares(hunted) {
			f := mobs[mob]
			f.earned += earned * share
			f.seconds += seconds * share
			mobs[mob] = f
		}
	}
	whole := held(all, 1)
	yield := 0.0
	for mob, share := range shares(m) {
		yield += share * held(mobs[mob], whole)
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
// not of those it goes for, struck as they come within reach. A place where a hit throws it below every floor is none it strikes from. It promises the ledger
// the exp a second the bot earns there with nothing priced (ledger.promises), against which its hunting there is held.
// At a level above the bot's, it is what the bot will earn there once it has that level (matured), alone on the map, and
// promises nothing.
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
	a.ledger.promises(id, l.pace*a.brain.world.rates.Exp)
	l.income *= a.ledger.share(id)
	return l
}

// lapped is what a lap of a map (BotActor.lap) earns: the exp a second with the MP and HP priced (rate) and with
// nothing priced (pace), the mobs a strike hits, the HP, MP, projectiles and meso a second, and the seconds the HP it
// spends is priced at an exp (hpPrice), which a healer beside it takes off. safe is the rate the same lap would earn if
// its drinks kept up with every blow but one that kills at all the bot's HP: no potion that fills faster earns more
// than that less what it costs more. picked is the exp a second with the MP priced as the hunt picks its attacks: the bot
// hunts the lap best at that, whatever its potions cost.
type lapped struct {
	picked, rate, pace, targets, hpUse, mpUse, ammo, income, seconds, hpPrice, safe float64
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
	// The hunt picks its attacks at its own price of MP (mpTime), and pays its potions at theirs.
	picks := cost
	picks.mp = mpTime
	picks.dispel = a.rebuff(picks.mp)
	roamers := a.roamers(m)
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
	type attack struct {
		skill   uint32
		hold    float64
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
			mp: float64(a.mpWant(skill)), hp: float64(a.hpCost(skill)), ammo: a.ammoCost(skill)}
		for i, left := range []bool{false, true} {
			atk.zones[i], atk.reaches[i] = a.meanArea(skill, s, types.Point[int16]{}, left)
		}
		attacks = append(attacks, atk)
	}
	add(0)
	for skill := range a.b.Skills {
		// A skill with a cooldown is no attack a hunt keeps making, and one that costs more than the bot spends is none it
		// makes at all.
		if d := a.skill(skill); a.strikes(skill) && d != nil && d.Cooldown == 0 && most.pays(purse{hp: a.hpCost(skill), mp: a.mpWant(skill)}) {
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
	// there, the seconds it is picked by, with its MP priced as the hunt picks (weighed), the HP the blows and the MP its
	// spells and the blows spend, the exp and the seconds of those deaths that its drinks falling behind the blows bring
	// (risk), and the mobs it kills at each point.
	type engagement struct {
		exp, lost, meso, took, stand float64
		weighed                      float64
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

	// engage is the crowd the bot kills from the floor under c, of which c is part: the bot came for c.
	engage := func(c *crowd) engagement {
		var best engagement
		for _, at := range c.stands {
			for _, atk := range attacks {
				for side := range atk.zones {
					if !atk.reaches[side] {
						continue
					}
					area := atk.zones[side].moved(at)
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
					n = min(n, float64(atk.limit))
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
							exp += share * float64(o.mob.EXP)
							meso += share * o.meso
							killed[o] += share
							lived[o] = math.Max(lived[o], takes-1)
						}
					}
					if killed[c] == 0 {
						continue
					}
					stand := casts * atk.hold
					spent := casts * atk.hp
					var x exposure
					for _, o := range crowds {
						// The strike that kills a mob takes it as it starts, so the mob lands its blows before that: one the
						// first strike kills lands none, and one that outlives it has a whole strike's time at least.
						if killed[o] > 0 {
							x.meet(harms, o.floor == c.floor, true, o.mob, o.pos, at, killed[o]*min(lived[o], 1), max(lived[o], 1)*atk.hold)
						}
						if left := o.alive - killed[o]; left > 1e-9 {
							for _, spot := range o.spots {
								x.meet(harms, o.floor == c.floor, false, o.mob, spot, at, left/float64(len(o.spots)), stand)
							}
						}
					}
					for _, r := range roamers {
						x.meet(harms, r.floor == c.floor, false, r.mob, r.pos, at, r.share, stand)
					}
					x.mp *= mpShare
					x.end(stand, func(left bool) (time.Duration, time.Duration, bool) { return fall(at, left) }, a.recovery(cost, atk.mp*mpShare/atk.hold))
					if x.lost {
						continue
					}
					spells := casts * atk.mp * mpShare
					took := stand + spells*cost.mp + spent*cost.hp + x.over(cost)
					weighed := stand + spells*picks.mp + spent*picks.hp + x.over(picks)
					lost := x.deaths * deathExp
					if best.took == 0 || (exp-lost)/weighed > (best.exp-best.lost)/best.weighed {
						best = engagement{exp: exp, lost: lost, meso: meso, took: took, stand: stand, weighed: weighed, hpUse: spent + x.blows*x.hp,
							mpUse: spells + x.blows*x.mp, ammo: casts * atk.ammo, riskLost: (x.deaths - x.sure) * deathExp,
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
				for _, spot := range o.spots {
					x.meet(harms, o.floor == c.floor, false, o.mob, spot, at, o.alive*seconds/float64(2*len(o.spots)), 1)
				}
			}
			for _, r := range roamers {
				x.meet(harms, r.floor == c.floor, false, r.mob, r.pos, at, r.share*seconds/2, 1)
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
	// nothing priced, from the exp, the exp lost to deaths, meso, the seconds of its strikes priced, priced as the hunt
	// picks and plain, the HP, MP and projectiles they spend, its walks, the round of its drops, made once while they lie,
	// and the exp and seconds of the deaths its drinks could spare it. A lap that ends sooner waits.
	closed := func(every, exp, lost, meso, took, weighed, stood, hpUsed, mpUsed, ammo, walked, round, targets, riskLost, riskTook float64) lapped {
		lie := constant.ItemExpireTime.Seconds()
		seconds := math.Max((stood+walked)*(lie+round)/lie, every)
		l := lapped{picked: (exp - lost) / (seconds + weighed - stood), rate: (exp - lost) / (seconds + took - stood), pace: exp / seconds, targets: targets, hpUse: hpUsed / seconds,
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
		var exp, lost, meso, took, weighed, stood, walked, round, hpUsed, mpUsed, ammo, kills, riskLost, riskTook float64
		struck := 0
		// The bot comes to next from from, walking came seconds.
		from, next, came := first, first, 0.0
		var start, at, picked types.Point[int16]
		for next != nil && stood+walked < longest {
			e := engage(next)
			at = next.pos
			if len(e.killed) == 0 {
				// Nothing the bot has kills the mobs here; they stay out of the lap.
				next.alive = 0
			}
			if kills == 0 {
				start, picked = at, at
			}
			exp, lost, meso, took, stood = exp+e.exp, lost+e.lost, meso+e.meso, took+e.took, stood+e.stand
			weighed += e.weighed
			hpUsed, mpUsed, ammo = hpUsed+e.hpUse, mpUsed+e.mpUse, ammo+e.ammo
			riskLost, riskTook = riskLost+e.riskLost, riskTook+e.riskTook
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
				took, weighed = took+x.over(cost), weighed+x.over(picks)
				hpUsed, mpUsed = hpUsed+x.blows*x.hp, mpUsed+x.blows*x.mp
				riskLost += (x.deaths - x.sure) * deathExp
				riskTook += (x.deaths - x.sure) * cost.death
			}
			if len(e.killed) > 0 {
				struck++
			}
			// The round of its drops goes on past the points of the crowds it killed.
			var loot []*crowd
			for _, o := range crowds {
				if e.killed[o] > 0 {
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
				if l := closed(every, exp, lost, meso, took, weighed, stood, hpUsed, mpUsed, ammo, walked+home, round, kills/float64(struck), riskLost, riskTook); l.picked > best.picked {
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
		if l := lap(back.after(n)*back.hunters, longest); l.picked > best.picked {
			best = l
		}
	}
	return best
}
