package load

import (
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

const (
	kiteGap   = 70
	sameFloor = 40
)

func (e *huntExec) aim(a *BotActor) strikeChoice {
	return func(me types.Point[int16], facing bool, flight time.Duration, fall bot.Fall, hit map[uint32]bool, left purse) (uint32, bool) {
		o := e.pick(a, me, arrival{}, e.walkAttacks(a), []bool{facing}, flight > 0, hit, left)
		if len(o.targets) == 0 {
			return 0, false
		}
		cost := o.took - min(o.hold, flight.Seconds())
		p := a.prices(e.act)
		x := e.exposure(a, a.stats(), me, arrival{}, cost, fall, a.recovery(p, float64(a.mpWant(o.skill))/o.hold))
		if x.lost {
			return 0, false
		}
		cost += x.over(p)
		second := max(e.pace, a.huntRate())
		if o.besides(e.lap)+o.once+o.saves(e.lap)*second < second*cost {
			return 0, false
		}
		return o.skill, true
	}
}

func (e *huntExec) walkAttacks(a *BotActor) []uint32 {
	var list []uint32
	for _, skill := range a.attacks() {
		if t := traitOf(skill); t.hold == 0 && !t.ambush {
			list = append(list, skill)
		}
	}
	return list
}

func (e *huntExec) jumpOn(a *BotActor, me types.Point[int16], o attackOption, lock time.Duration) (*moveExec, bool) {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	s, herd, spare := a.stats(), a.mobs.herd(), a.spare()
	if a.b.Foothold <= 0 || floor == nil || !slices.Contains(e.walkAttacks(a), o.skill) || !a.swings(o.skill, spare, true) {
		return nil, false
	}
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return nil, false
	}
	dead := make(map[uint32]bool, len(o.targets))
	for _, oid := range o.targets {
		dead[oid] = true
	}
	others := make(map[uint32]bool, len(a.b.Mobs))
	for oid := range a.b.Mobs {
		others[oid] = !dead[oid]
	}
	then := func(from types.Point[int16], on *lane, way func(types.Point[int16]) (bot.Way, bool), exp, secs float64) float64 {
		if math.IsInf(secs, 1) {
			return 0
		}
		rate := exp / secs
		struck := func([]uint32) float64 { return exp }
		for _, dir := range []int16{-1, 1} {
			rate = max(rate, e.onward(a, s, from, on, way, herd, dir, bideSteps, spare, secs, struck, dead).rate)
		}
		return rate
	}
	exp, secs, ok := e.stay(a, s, me, arrival{herd: herd}, o, 0)
	if !ok {
		return nil, false
	}
	rate := then(me, floor, travel, exp, secs+e.stands(a, me, o, lock))
	var best *moveExec
	for _, dir := range []int{-1, 1} {
		leap := newLeap(a, dir, (dir < 0) != o.left, e.aim(a))
		if !leap.prepare(a) || !leap.struck() {
			continue
		}
		on := lanes.find(m, leap.end)
		if on == nil {
			continue
		}
		flight := leap.span()
		mobs := arrival{herd: herd, after: flight}
		rest := e.pick(a, leap.end, mobs, []uint32{o.skill}, []bool{false, true}, false, others, spare)
		if len(rest.targets) < len(o.targets) {
			continue
		}
		exp, secs, ok := e.stay(a, s, leap.end, mobs, rest, 0)
		if !ok {
			continue
		}
		way, ok := a.b.TravelFrom(a.wz, leap.end, a.mobs.fire())
		if !ok {
			continue
		}
		if r := then(leap.end, on, way, exp, e.toll(a, me, leap, o.left, o, lock)+secs-rest.took+o.took-min(o.hold, flight.Seconds())); r > rate {
			best, rate = leap, r
		}
	}
	return best, best != nil
}

func (e *huntExec) evade(a *BotActor, me types.Point[int16]) bool {
	if a.b.Foothold > 0 && a.airStrike(a.attacks()[0]) {
		for _, dir := range []int{-1, 1} {
			for _, turn := range []bool{false, true} {
				if e.jump(a, me, newLeap(a, dir, turn, e.aim(a)), true) {
					return true
				}
			}
		}
	}
	return e.blink(a, me, 0)
}

func (e *huntExec) dodge(a *BotActor, me types.Point[int16], o attackOption, lock time.Duration) bool {
	if a.b.Foothold <= 0 {
		return false
	}
	least := e.stands(a, me, o, lock)
	if least == 0 {
		return false
	}
	here := 0.0
	if len(o.targets) > 0 {
		here = e.rate(a, a.stats(), me, arrival{}, o, 0)
	}
	best, _ := e.away(a, me, o, lock, least, func(_ types.Point[int16], plays float64) float64 { return plays - o.wait }, func(move *moveExec) float64 {
		if here == 0 {
			return 0
		}
		mobs := arrival{herd: a.mobs.herd(), after: move.span()}
		there := 0.0
		if next := e.strikeFrom(a, move.end, mobs, nil, a.spare()); len(next.targets) > 0 {
			if exp, secs, ok := e.stay(a, a.stats(), move.end, mobs, next, 0); ok {
				there = exp / (secs - mobs.after.Seconds())
			}
		}
		return lock.Seconds() * (1 - min(there/here, 1))
	})
	if best == nil {
		return false
	}
	a.metrics.add(&a.metrics.Dodges, 1)
	e.takeOff(a, best)
	return true
}

func (e *huntExec) stands(a *BotActor, me types.Point[int16], o attackOption, lock time.Duration) float64 {
	held := lock + swerveAhead
	stays := []stay{{at: me, on: bot.OnFloor, to: int(held / time.Millisecond)}}
	return e.loss(a, me, o.leaves(a, a.body.coming(me, stays), nil, o.left, time.Duration(o.wait*float64(time.Second)), lock, held), stays)
}

func (e *huntExec) toll(a *BotActor, me types.Point[int16], move *moveExec, left bool, o attackOption, lock time.Duration) float64 {
	stays, plays := move.whole(a)
	at, hit := time.Duration(plays)*time.Millisecond, map[uint32]bool(nil)
	if struck, _, ok := move.strikeAt(); ok {
		at, hit = struck, move.strikes.hit
	} else {
		left = o.left
	}
	held := max(lock+swerveAhead, time.Duration(plays)*time.Millisecond+lock)
	stays = append(stays, stay{at: move.end, on: bot.OnFloor, from: plays, to: int(held / time.Millisecond)})
	return e.loss(a, move.end, o.leaves(a, a.body.coming(me, stays), hit, left, at, lock, held), stays)
}

const swerveAhead = time.Second

func (e *huntExec) swerve(a *BotActor) (status, bool) {
	if !e.walk.moving(a) || a.held != nil || a.b.Map != e.mapID || a.now.Before(a.acting) || a.now.Before(e.nextSwing) {
		return status{}, false
	}
	if _, err := a.play(); err != nil {
		return failWith("SEND"), true
	}
	course := e.walk.course(a, swerveAhead)
	if len(course) == 0 || a.b.Foothold <= 0 || a.b.Aloft() {
		return status{}, false
	}
	me, _ := a.b.Position(a.wz)
	last := course[len(course)-1]
	least := e.loss(a, last.at, a.body.coming(me, course), course)
	if least == 0 {
		return status{}, false
	}
	o := e.strikeFrom(a, me, arrival{}, nil, a.spare())
	skill, here := a.attacks()[0], 0.0
	if len(o.targets) > 0 {
		skill, here = o.skill, e.rate(a, a.stats(), me, arrival{}, o, 0)
	}
	lock := strikeTime(skill, a.meanDelay(skill, a.stats()))
	goal, _ := e.leads(a, here)
	stand := false
	if len(o.targets) > 0 && !o.jump && !a.ship.changing() {
		cost := lock.Seconds()*(1-min(here/max(goal, here), 1)) + e.stands(a, me, o, lock)
		if cost < least {
			stand, least = true, cost
		}
	}
	walked := float64(last.to) / 1000
	best, _ := e.away(a, me, o, lock, least, func(end types.Point[int16], plays float64) float64 {
		if way := float64(last.at.X) - float64(me.X); way != 0 {
			return plays - (float64(end.X)-float64(me.X))/way*walked
		}
		return plays
	}, func(*moveExec) float64 { return 0 })
	switch {
	case best != nil:
		a.metrics.add(&a.metrics.Dodges, 1)
		e.takeOff(a, best)
	case stand:
		if e.walk.cut(a); e.walk.moving(a) {
			return status{kind: running}, true
		}
		e.aimFor(here, o)
		return e.swing(a, me, o), true
	default:
		return status{}, false
	}
	return status{kind: running}, true
}

var retreats = []int16{60, 120, 200}

func (e *huntExec) away(a *BotActor, me types.Point[int16], o attackOption, lock time.Duration, least float64, late func(end types.Point[int16], plays float64) float64, worse func(move *moveExec) float64) (*moveExec, float64) {
	var best *moveExec
	weigh := func(move *moveExec, left bool, cost float64) {
		if cost >= least {
			return
		}
		if cost += e.toll(a, me, move, left, o, lock); cost >= least {
			return
		}
		if cost += worse(move); cost < least {
			best, least = move, cost
		}
	}
	for _, dir := range []int{-1, 0, 1} {
		for _, turn := range []bool{false, true} {
			leap := newLeap(a, dir, turn, e.aim(a))
			if !leap.prepare(a) || !e.inZone(a, leap.end) || leap.end.Y > me.Y+sameFloor {
				continue
			}
			cost := max(late(leap.end, leap.span().Seconds()), 0)
			if at, hits, ok := leap.strikeAt(); ok {
				cost = max(cost, (at+lock).Seconds()) - lock.Seconds()*min(float64(hits)/float64(max(len(o.targets), 1)), 1)
			}
			left := dir < 0 || dir == 0 && a.b.Stance%2 != 0
			weigh(leap, left != turn, cost)
		}
	}
	floor := lanes.find(a.wz.Maps[a.b.Map], me)
	if floor == nil {
		return best, least
	}
	for _, far := range retreats {
		for _, step := range []int16{-far, far} {
			x := float64(me.X + step)
			if x < floor.left || x > floor.right {
				continue
			}
			_, y := floor.at(x)
			walk := newMoveExec(a, types.Point[int16]{X: int16(x), Y: int16(y)}, nil)
			if !walk.prepare(a) || !e.inZone(a, walk.end) {
				continue
			}
			weigh(walk, o.left, max(late(walk.end, walk.span().Seconds()), 0))
		}
	}
	return best, least
}

func (o attackOption) leaves(a *BotActor, threats []threat, hit map[uint32]bool, left bool, at, lock, held time.Duration) []threat {
	lines := 1
	if d := a.skill(o.skill); d != nil {
		lines = max(1, d.BulletCount, d.AttackCount)
	}
	list := slices.Clone(threats)
	for i := range list {
		th := &list[i]
		w, ok := o.wounds[th.oid]
		if !ok || w.cast <= 0 {
			continue
		}
		dealt := 0.0
		for lands := at; lands < held && th.dies == 0; lands += lock {
			if lands == at && hit != nil && !hit[th.oid] {
				continue
			}
			ms := int(lands / time.Millisecond)
			if dealt += w.cast; dealt >= w.hp {
				th.dies = max(ms, 1)
			} else if th.blow == nil && int(w.cast)/lines >= th.model.Pushed {
				th.mob = th.mob.flinched(th.model, ms, lines, left)
			}
		}
	}
	return list
}

func (e *huntExec) loss(a *BotActor, end types.Point[int16], threats []threat, stays []stay) float64 {
	for f := range a.body.finding(threats, stays) {
		p := a.prices(e.act)
		h := f.th.hurt
		cost := h.hp*p.hp + h.mp*p.mp
		if h.hp >= h.lands*float64(a.b.HP) {
			cost += h.lands * p.death
		}
		if f.vx == 0 && f.vy == 0 {
			return cost
		}
		at := f.at
		if f.on == bot.InAir {
			at = end
		}
		back, flight, ok := a.b.Fall(a.wz, at, f.vx < 0)
		if !ok {
			return math.Inf(1)
		}
		pushed := 1.0
		if stance, ok := a.b.Buff(constant.BuffFlagStance); ok {
			pushed -= float64(min(stance, 100)) / 100
		}
		return cost + h.lands*pushed*(flight+back).Seconds()
	}
	return 0
}

func (e *huntExec) jump(a *BotActor, me types.Point[int16], leap *moveExec, strike bool) bool {
	if !e.lands(a, me, leap) || strike && !leap.struck() || !a.body.clears(leap) {
		return false
	}
	a.metrics.add(&a.metrics.Leaps, 1)
	e.takeOff(a, leap)
	return true
}

func (e *huntExec) lands(a *BotActor, me types.Point[int16], move *moveExec) bool {
	return move.prepare(a) && e.inZone(a, move.end) && move.end.Y <= me.Y+sameFloor && e.secure(a, move.end)
}

func (e *huntExec) takeOff(a *BotActor, move *moveExec) {
	if e.walk != nil {
		e.walk.stop(a)
	}
	e.walk, e.walkGoal = move, move.end
	e.walk.tick(a)
}

func (e *huntExec) secure(a *BotActor, at types.Point[int16]) bool {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, at)
	if floor == nil {
		return true
	}
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil {
			continue
		}
		strikes := slices.ContainsFunc(model.Attacks, func(attack wz.MobAttack) bool {
			return attack.Reaches(mob.Position, true, a.figure().at(at)) || attack.Reaches(mob.Position, false, a.figure().at(at))
		})
		if threatens := a.mobs.floor(oid, mob.Position) == floor && (model.BodyAttack != 0 || len(model.Attacks) > 0) || strikes; !threatens {
			continue
		}
		for _, left := range []bool{true, false} {
			if left && mob.Position.X < at.X || !left && mob.Position.X > at.X {
				continue
			}
			if back, _, ok := a.b.Fall(a.wz, at, left); !ok || back != 0 {
				return false
			}
		}
	}
	return true
}

type prices struct{ hp, mp, death, dispel, hpDrink, mpDrink float64 }

type exposure struct {
	blows, left  float64
	lands        float64
	dispels      float64
	hp, mp, hp2  float64
	top          float64
	deaths, sure float64
	back, flight time.Duration
	lost         bool
}

type recovery struct{ floor, room, full, slot, hpDrink, mpDrink, cast float64 }

func (a *BotActor) recovery(p prices, cast float64) recovery {
	full := float64(a.b.MaxHP)
	floor := full
	if a.lines.hp > 0 {
		floor = a.lines.hpFloor * full
	}
	return recovery{floor: floor, room: a.lines.hpRoom, full: full, slot: (useGap + tickInterval/2).Seconds(),
		hpDrink: p.hpDrink, mpDrink: p.mpDrink, cast: cast}
}

func (r recovery) deaths(hp, mp, hp2, top, gap float64) float64 {
	line := min(max(r.floor, top+r.room), r.full)
	reach := line - hp
	if reach <= 0 {
		return 1
	}
	guard, cast := mp, 0.0
	if r.mpDrink > 0 {
		trade := r.hpDrink / r.mpDrink
		guard, cast = mp*min(trade, 1), r.cast*gap*trade
	}
	taken, scale := hp+guard, 1.0
	if hp > 0 {
		scale = taken / hp
	}
	drift, spread := taken+cast-r.hpDrink/r.slot*gap, max(hp2-hp*hp, 0)*scale*scale
	var blows float64
	switch {
	case spread == 0 && drift <= 0:
		return 0
	case spread == 0:
		blows = reach / drift
	case math.Abs(drift) < 1e-9:
		blows = reach * reach / spread
	default:
		k := 2 * drift / spread
		blows = (math.Exp(-k*reach)-1)/(k*drift) + reach/drift
	}
	return min(1/max(blows, 1), 1)
}

func (e *huntExec) exposure(a *BotActor, s charStats, at types.Point[int16], mobs arrival, stand float64, fall bot.Fall, r recovery) exposure {
	var x exposure
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, at)
	if floor == nil || stand <= 0 {
		return x
	}
	harms := s.harms(a)
	for oid, mob := range a.b.Mobs {
		if model := a.wz.Monsters[mob.MobId]; model != nil {
			p := harms(model).approach(model, a.figure(), mobs.finds(oid, mob, at), at, a.mobs.floor(oid, mob.Position) == floor, a.mobs.chases(oid))
			x.meet(&p, 1, stand)
		}
	}
	x.end(stand, fall, r)
	return x
}

const mobSkillDispel = 127

func (h harm) approach(model *wz.Mob, me figure, pos, at types.Point[int16], onFloor, chasing bool) approach {
	p := approach{harm: h}
	if d := h.dispel; d != nil && chasing && d.CooltimeMs > 0 {
		if area, ok := d.Area(int32(pos.X), int32(pos.Y), at.X < pos.X); !ok || area.ContainsPoint(types.Point[int32]{X: int32(at.X), Y: int32(at.Y)}) {
			p.dispels = 1 / (float64(d.CooltimeMs) / 1000)
		}
	}
	switch {
	case pos.X > at.X:
		p.left = 1
	case pos.X == at.X:
		p.left = 0.5
	}
	window := invincibleAfterHit.Seconds()
	body := me.at(at)
	near := me.at(types.Point[int16]{Y: at.Y - pos.Y})
	wide := float64(near.Right)
	across := math.Abs(float64(at.X) - float64(pos.X))
	arrive := func(reach, height float64) float64 {
		gap := math.Max(across-reach, 0)
		switch {
		case gap == 0 && height == 0:
			return 0
		case !model.Mobile:
			return math.Inf(1)
		case model.Fly:
			return (gap + height) / flyPace(model)
		case height == 0 && onFloor:
			return gap / walkPace(model)
		}
		return math.Inf(1)
	}
	for i := range model.Attacks {
		attack := &model.Attacks[i]
		every := math.Max(float64(attack.Duration)/1000, window)
		if attack.Reaches(pos, true, body) || attack.Reaches(pos, false, body) {
			p.ways = append(p.ways, strikeWay{every: every, by: h.attacks[i]})
			continue
		}
		level, height := near, 0.0
		if model.Fly {
			level, height = me.at(types.Point[int16]{}), math.Abs(float64(at.Y)-float64(pos.Y))
		}
		if reach, ok := attack.Reach(level.Top, level.Bottom); ok {
			if from := arrive(reach+wide, height); !math.IsInf(from, 1) {
				p.ways = append(p.ways, strikeWay{every: every, from: from, by: h.attacks[i]})
			}
		}
	}
	if model.BodyAttack != 0 {
		touch := model.TouchAt(types.Point[int16]{}, true)
		height := float64(max(touch.Top-near.Bottom, near.Top-touch.Bottom, 0))
		if from := arrive(wide-float64(touch.Left), height); !math.IsInf(from, 1) {
			p.ways = append(p.ways, strikeWay{every: window, from: from, by: h.touch})
		}
	}
	return p
}

type approach struct {
	harm
	ways          []strikeWay
	dispels, left float64
}

type strikeWay struct {
	every, from float64
	by          hurt
}

func (x *exposure) meet(p *approach, n, stand float64) {
	x.dispels += n * stand * p.dispels
	blows, sum := 0.0, 0.0
	var mix hurt
	for _, w := range p.ways {
		k := (stand - w.from) / w.every
		if k <= 0 {
			continue
		}
		blows, sum = max(blows, k), sum+k
		mix.lands, mix.hp, mix.mp = mix.lands+k*w.by.lands, mix.hp+k*w.by.hp, mix.mp+k*w.by.mp
		mix.hp2, mix.kills = mix.hp2+k*w.by.hp2, mix.kills+k*w.by.kills
	}
	if blows <= 0 {
		return
	}
	blows *= n
	x.blows += blows
	x.left += blows * p.left
	kills := mix.kills / sum
	x.lands += blows * mix.lands / sum
	x.hp, x.mp = x.hp+blows*(1-kills)*mix.hp/sum, x.mp+blows*(1-kills)*mix.mp/sum
	x.hp2 += blows * (1 - kills) * mix.hp2 / sum
	x.top = max(x.top, p.top)
	x.deaths += blows * kills
}

func (x *exposure) end(stand float64, fall bot.Fall, r recovery) {
	if x.blows == 0 {
		return
	}
	met := x.blows
	share := x.left / met
	x.blows = min(met, stand/invincibleAfterHit.Seconds())
	x.lands, x.hp, x.mp, x.hp2 = x.lands/met, x.hp/met, x.mp/met, x.hp2/met
	lethal := x.deaths / met
	x.sure = 1 - math.Exp(-lethal*x.blows)
	under := 0.0
	if x.lands > 0 {
		under = x.lands * r.deaths(x.hp/x.lands, x.mp/x.lands, x.hp2/x.lands, x.top, stand/(x.blows*x.lands))
	}
	x.deaths = 1 - math.Exp(-(lethal+(1-lethal)*under)*x.blows)
	for _, side := range []struct {
		left  bool
		share float64
	}{{true, share}, {false, 1 - share}} {
		if side.share == 0 {
			continue
		}
		back, flight, ok := fall(side.left)
		x.back += time.Duration(side.share * float64(back))
		x.flight += time.Duration(side.share * float64(flight))
		x.lost = x.lost || !ok
	}
}

func (x exposure) over(p prices) float64 {
	return x.points(p) + x.blows*x.lands*(x.flight.Seconds()+x.back.Seconds()) + x.deaths*p.death + x.dispels*p.dispel
}

func (x exposure) points(p prices) float64 { return x.blows * (x.hp*p.hp + x.mp*p.mp) }

func (a *BotActor) rebuff(mpPrice float64) float64 {
	cost := 0.0
	for id, b := range a.buffs {
		if b.ends.IsZero() || slices.Contains(b.flags, constant.BuffFlagMorph) {
			continue
		}
		cost += a.castTime(id, false).Seconds() + float64(a.mpCost(id))*mpPrice
	}
	return cost
}

func (e *huntExec) near(a *BotActor, me types.Point[int16]) (types.Point[int16], bool) {
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	var best types.Point[int16]
	found := false
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || floor == nil || a.mobs.floor(oid, mob.Position) != floor || absDiff(mob.Position.X, me.X) > kiteGap {
			continue
		}
		if !found || absDiff(mob.Position.X, me.X) < absDiff(best.X, me.X) {
			best, found = mob.Position, true
		}
	}
	return best, found
}

func (e *huntExec) blink(a *BotActor, me types.Point[int16], mp int) bool {
	skill := e.teleport(a)
	if skill == 0 || a.b.Foothold <= 0 {
		return false
	}
	if a.spare().mp-mp < a.mpCost(skill) {
		return false
	}
	near, ok := e.near(a, me)
	if !ok {
		return false
	}
	away := 1
	if near.X > me.X {
		away = -1
	}
	for _, dir := range []int{away, -away} {
		jump := &moveExec{mapID: a.b.Map}
		jump.route = func(time.Time) ([]bot.Outbound, types.Point[int16], bool) {
			return a.b.Teleport(a.wz, dir)
		}
		if e.lands(a, me, jump) {
			a.metrics.add(&a.metrics.Teleports, 1)
			e.takeOff(a, jump)
			return true
		}
	}
	return false
}

func (e *huntExec) teleport(a *BotActor) uint32 {
	for skill, level := range a.b.Skills {
		if level > 0 && traitOf(skill).teleport {
			return skill
		}
	}
	return 0
}

func (e *huntExec) rush(a *BotActor, me, prey types.Point[int16], beat float64, walking bool, plans [2]plan) (status, bool) {
	g, rate := e.gather(a, me, plans)
	if rate <= beat {
		return status{}, false
	}
	if c, ok := e.spot(a, me, prey, rate); ok {
		e.head(a, me, rate, c)
		return status{kind: running}, true
	}
	if walking {
		if e.walk.cut(a); e.walk.moving(a) {
			return status{kind: running}, true
		}
	}
	e.pace = rate
	return e.swing(a, me, g), true
}

func (e *huntExec) await(a *BotActor, me, prey types.Point[int16], beat float64, walking bool, plans [2]plan) (status, bool) {
	p := plans[0]
	if plans[1].rate > p.rate {
		p = plans[1]
	}
	near := absDiff(p.to.X, me.X) < 6
	if p.rate <= beat || near && p.after == 0 {
		return status{}, false
	}
	if c, ok := e.spot(a, me, prey, p.rate); ok {
		e.head(a, me, p.rate, c)
		return status{kind: running}, true
	}
	e.aimFor(p.rate, p.lap)
	switch {
	case !near && e.bound(a, me, p.to, p.rate):
	case !near:
		e.walkTo(a, p.to)
	case walking:
		e.walk.cut(a)
	default:
		o := p.lap
		o.wait = max(o.wait, p.after.Seconds())
		e.dodge(a, me, o, p.after+strikeTime(o.skill, a.meanDelay(o.skill, a.stats())))
	}
	return status{kind: running}, true
}

type plan struct {
	to    types.Point[int16]
	after time.Duration
	rate  float64
	lap   attackOption
}

func (e *huntExec) bide(a *BotActor, me types.Point[int16]) [2]plan {
	var plans [2]plan
	floor := lanes.find(a.wz.Maps[a.b.Map], me)
	if a.b.Foothold <= 0 || floor == nil {
		return plans
	}
	travel, ok := a.b.Travel(a.wz, a.mobs.fire())
	if !ok {
		return plans
	}
	s := a.stats()
	herd := a.mobs.herd()
	for i, dir := range []int16{-1, 1} {
		plans[i] = e.onward(a, s, me, floor, travel, herd, dir, bideSteps, a.spare(), 0, nil, nil)
	}
	return plans
}

var (
	gathers     = []time.Duration{0, 450 * time.Millisecond, 900 * time.Millisecond}
	gatherSteps = []int16{0, 40, 80, 120}
	bideSteps   = []int16{0, 40, 80, 120, 160, 200, 240}
)

func (e *huntExec) gather(a *BotActor, me types.Point[int16], plans [2]plan) (attackOption, float64) {
	var best attackOption
	rate := 0.0
	m := a.wz.Maps[a.b.Map]
	floor := lanes.find(m, me)
	if a.b.Foothold <= 0 || floor == nil {
		return best, 0
	}
	s := a.stats()
	spare := a.spare()
	for _, skill := range a.attacks() {
		kind, d := traitOf(skill).shove, a.skill(skill)
		if kind == 0 || d == nil || !a.swings(skill, spare, false) {
			continue
		}
		for _, left := range []bool{false, true} {
			o := e.pick(a, me, arrival{}, []uint32{skill}, []bool{left}, false, nil, spare)
			if len(o.targets) == 0 {
				continue
			}
			sh := shove{kind: kind, x: float64(me.X), front: d.LT.X, back: d.RB.X}
			herd := a.mobs.herd()
			for _, oid := range o.targets {
				c, ok := a.mobs.mobs[oid]
				if !ok {
					continue
				}
				p := a.mobs.pursuer(oid, a.b.Mobs[oid])
				on := p.lane
				if on == nil {
					on = lanes.find(m, p.pos)
				}
				if on == nil {
					continue
				}
				x := min(max(sh.to(float64(c.wz.OriginX), 9, !left), on.left), on.right)
				_, y := on.at(x)
				p.pos = types.Point[int16]{X: int16(x), Y: int16(y)}
				herd[oid] = p
			}
			at := me
			if kind == shoveRush {
				x := float64(me.X)
				for _, slip := range rushSlide(d.LT.X, left) {
					x += float64(slip.X)
				}
				x = min(max(x, floor.left), floor.right)
				_, y := floor.at(x)
				at = types.Point[int16]{X: int16(x), Y: int16(y)}
			}
			dir := int16(1)
			if left {
				dir = -1
			}
			spent := purse{hp: spare.hp - a.hpCost(skill), mp: spare.mp - a.mpCost(skill)}
			struck := func(next []uint32) float64 {
				exp := 0.0
				for i, oid := range o.targets {
					if slices.Contains(next, oid) {
						continue
					}
					model := a.wz.Monsters[a.b.Mobs[oid].MobId]
					exp += s.worth(a, a.foe(oid), skill, i, len(o.targets), a.hpLeft(oid, model)) * float64(model.EXP) / math.Max(float64(model.MaxHP), 1)
				}
				return exp
			}
			way, ok := a.b.TravelFrom(a.wz, at, a.mobs.fire())
			if !ok {
				continue
			}
			r := e.onward(a, s, at, floor, way, herd, dir, gatherSteps, spent, o.took, struck, nil).rate
			if r <= rate || r <= plans[(dir+1)/2].rate {
				continue
			}
			best, rate = o, r
		}
	}
	return best, rate
}

func (e *huntExec) onward(a *BotActor, s charStats, from types.Point[int16], floor *lane, way func(types.Point[int16]) (bot.Way, bool), herd herd, dir int16, steps []int16, left purse, lead float64, struck func(next []uint32) float64, dead map[uint32]bool) plan {
	best := plan{to: from}
	last := from
	attacks, faces := a.attacks(), []bool{false, true}
	p, bodies := a.prices(e.act), a.mobs.bodies()
	waits := gathers[:1]
	for _, mob := range herd {
		if mob.lane != nil {
			waits = gathers
			break
		}
	}
	for _, step := range steps {
		to := from
		var walk time.Duration
		var toll bot.Toll
		if step > 0 {
			x := min(max(float64(from.X+dir*step), floor.left), floor.right)
			_, y := floor.at(x)
			to = types.Point[int16]{X: int16(x), Y: int16(y)}
			if to == last {
				break
			}
			w, ok := way(to)
			if !ok || w.Exposed {
				continue
			}
			walk = w.Time
			toll = w.Toll(bodies)
		}
		last = to
		for _, wait := range waits {
			mobs := arrival{herd: herd, after: walk + wait, toll: toll}
			next := e.pick(a, to, mobs, attacks, faces, false, dead, left)
			if len(next.targets) == 0 {
				continue
			}
			exp, secs, ok := e.stay(a, s, to, mobs, next, 0)
			if !ok {
				continue
			}
			idle := e.exposure(a, s, to, arrival{herd: herd, after: walk}, wait.Seconds(), func(left bool) (time.Duration, time.Duration, bool) { return a.b.Fall(a.wz, to, left) }, a.recovery(p, 0))
			if idle.lost {
				continue
			}
			secs += idle.over(p)
			if struck != nil {
				exp += struck(next.targets)
			}
			if r := exp / (lead + secs); r > best.rate {
				best = plan{to: to, after: walk + wait, rate: r, lap: next}
			}
		}
	}
	return best
}
