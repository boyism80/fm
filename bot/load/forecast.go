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

var forecastOffsets = []int16{-200, -100, 0, 100, 200}

type crowd struct {
	pos    types.Point[int16]
	floor  *lane
	mob    *wz.Mob
	body   types.Rect[int32]
	stands []types.Point[int16]
	spots  []types.Point[int16]
	full   float64
	alive  float64
	meso   float64
	comes  []*arrivals
}

type arrivals struct {
	chase []*approach
	stay  [][]approach
	roam  []approach
}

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

func (a *BotActor) mobDrops(id uint32) float64 {
	meso := 0.0
	for _, d := range a.wz.MobDrops[id] {
		meso += a.dropWorth(d)
	}
	return meso
}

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

const roamStep = 200

type roamer struct {
	pos   types.Point[int16]
	floor *lane
	mob   *wz.Mob
	share float64
}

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

type refill struct {
	interval, wait, share, hunters float64
}

func refillOf(m *wz.Map, hunters int) refill {
	return refill{interval: math.Max(m.MobSpawnInterval.Seconds(), 1), wait: math.Max(2, 4-0.4*float64(hunters)) * 1.5 * m.MobRespawnDelayRate,
		share: 1 / float64(m.MobSpawnQuotaDivisor), hunters: float64(hunters)}
}

func (r refill) after(n float64) float64 { return r.wait + n*r.interval }

func (r refill) rounds() float64 { return math.Ceil(2 / r.share) }

func (r refill) held(full, lap float64) float64 {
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

func (a *BotActor) hunters(id uint32) int {
	return 1 + a.roster.crowd(id, a.b.Channel(), a.mates())
}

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

const knownSeconds = 60

func (a *BotActor) yield(id uint32) float64 {
	return a.borneOut(id, func(h foundHunt) tally { return h.exp })
}

func (a *BotActor) potionYield(id uint32) float64 {
	return a.borneOut(id, func(h foundHunt) tally { return h.potions })
}

func (a *BotActor) borneOut(id uint32, side func(foundHunt) tally) float64 {
	known := a.brain.world.lore.grounds(constant.ClassType(a.b.Class))[id]
	return side(a.hunted(id, a.losses())).add(side(known)).share(a.mobsYielded(id, side))
}

func (a *BotActor) tellLore() {
	lost := a.losses()
	grounds := make(map[uint32]foundHunt, len(a.ledger.yields))
	for id := range a.ledger.yields {
		grounds[id] = a.hunted(id, lost)
	}
	a.brain.world.lore.record(a.b.Name, constant.ClassType(a.b.Class), int(a.b.Level), grounds, a.pointPaid)
}

func (a *BotActor) hunted(id uint32, lost map[uint32]loss) foundHunt {
	ratio, spent, _, _ := a.ledger.yielded(id)
	seconds := spent + lost[id].seconds
	return foundHunt{exp: tally{found: ratio*spent - lost[id].exp, told: seconds, seconds: seconds}, potions: a.ledger.drank(id)}
}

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

type lapped struct {
	rate, pace, targets, hpUse, mpUse, ammo, income, seconds, hpPrice, safe float64
}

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

	s := a.stats()
	s.partner, _ = a.given(giftPartner)
	if s.weapon.casts {
		s.mad += boost - a.drunk()
	} else {
		s.pad += boost - a.drunk()
	}
	mpShare := a.mpShare()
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
		if a.strikes(skill) && a.skill(skill) != nil && most.pays(purse{hp: a.hpCost(skill), mp: a.mpWant(skill)}) {
			add(skill)
		}
	}
	slices.SortFunc(attacks, func(p, q attack) int { return int(p.skill) - int(q.skill) })
	var points, stands []types.Point[int16]
	for _, c := range crowds {
		if !slices.Contains(points, c.pos) {
			points = append(points, c.pos)
		}
		stands = append(stands, c.stands...)
	}
	walk := a.b.Walks(a.wz, id, points)
	fall := a.b.Falls(a.wz, id, stands)
	nearest := func(at types.Point[int16], list []*crowd) (int, float64) {
		i, best := -1, math.Inf(1)
		for j, o := range list {
			if t, reach := walk(at, o.pos); reach && t.Seconds() < best {
				i, best = j, t.Seconds()
			}
		}
		return i, best
	}

	type engagement struct {
		skill                        uint32
		again                        float64
		at                           types.Point[int16]
		exp, lost, meso, took, stand float64
		hpUse, mpUse, ammo           float64
		riskLost, riskTook           float64
		killed                       map[*crowd]float64
	}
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
	lap := func(every, longest float64) lapped {
		for _, c := range crowds {
			c.alive = back.held(c.full, every)
		}
		var best lapped
		var exp, lost, meso, took, stood, walked, round, hpUsed, mpUsed, ammo, kills, riskLost, riskTook float64
		struck := 0
		ready := make(map[uint32]float64)
		from, next, came := first, first, 0.0
		var start, at, picked types.Point[int16]
		for next != nil && stood+walked < longest {
			e := engage(next, func(skill uint32) float64 { return math.Max(ready[skill]-stood-walked, 0) })
			at = next.pos
			if len(e.killed) == 0 {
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
				if o.alive -= n; o.alive < 1e-9 {
					o.alive = 0
				}
				kills += n
			}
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
