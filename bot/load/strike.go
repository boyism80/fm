package load

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

type strike struct {
	skill       uint32
	action      uint8
	from        types.Point[int16]
	targets     []uint32
	pairs       []dto.AttackPair
	dealt, most float64
	left        bool
	odds        pushOdds
	shove       shove
	slide       []bot.Slip
	delay, hit  time.Duration
	cost        purse
	final       *finalSwing
	walk, air   bool
	unhides     bool
}

func (a *BotActor) airStrike(skill uint32) bool {
	switch {
	case a.magicSkill(skill):
		return traitOf(skill).airborne
	case a.needsProjectile(skill):
		return !a.stats().weapon.floored
	}
	return !traitOf(skill).grounded
}

func (a *BotActor) attack(skill uint32, action uint8, me types.Point[int16], left bool, targets []uint32, charge uint32) (bot.Outbound, *strike) {
	magic := a.magicSkill(skill)
	s := a.stats()
	data := a.skill(skill)
	hits := 1
	if data != nil {
		hits = data.Hits()
	}
	st := &strike{skill: skill, action: action, from: me, left: left, delay: a.actionDelay(skill, action, s), unhides: a.wz.Skills[skill] != nil && a.wz.Skills[skill].Unhides()}
	if t := a.wz.Actions[actionNames[action]]; t.Delay > 0 {
		st.hit = st.delay * time.Duration(t.Hit) / time.Duration(t.Delay)
	}
	// A held stream's shots play no action of their own: the character stays in its keydown pose (UserLocal_TryShootAttack
	// 0x7AA873), and the stream times them.
	if traitOf(skill).stream {
		st.delay, st.hit = 0, 0
	}
	charged := chargeFactor(skill, charge)
	st.cost = a.cost(skill)
	shadow := s.shadow(skill, magic)
	for i, oid := range targets {
		mob := a.foe(oid)
		lo, hi := s.physicalAim(mob.Mob)
		if magic {
			lo, hi = s.magicAim(mob.Mob)
		}
		damages := make([]dto.DamagePair, hits)
		for j := range damages {
			switch {
			case skill == healSkill:
				damages[j].Damage = uint32(s.heal(a, mob, len(targets), a.dice()))
			case a.roll(lo, hi) < avoid(mob.Mob):
			case a.immune(oid, magic):
				damages[j].Damage = 1
			case magic:
				damages[j].Damage = uint32(s.magic(a, mob, skill, a.dice()) * charged)
			default:
				damages[j].Damage = uint32(s.physical(a, mob, skill, a.dice()) * charged)
			}
		}
		stop := a.scale(skill, i, damages)
		if shadow > 0 {
			for _, d := range damages[:hits] {
				damages = append(damages, dto.DamagePair{Damage: uint32(float64(d.Damage) * shadow / 100)})
			}
		}
		for _, d := range damages {
			st.dealt += float64(d.Damage)
		}
		st.pairs = append(st.pairs, dto.AttackPair{OID: oid, DamagePairs: damages})
		st.targets = append(st.targets, oid)
		if stop {
			break
		}
	}
	if len(targets) > 0 {
		mob, limit := a.foe(targets[0]), a.mobCount(skill)
		for i := range limit {
			st.most += s.worth(a, mob, skill, i, limit, math.Inf(1))
		}
	}
	// The client sends the action with the facing in its top bit, then the attack kind of the weapon it holds (its WZ
	// info attack, as the user's tapes show), then the attack speed (UserLocal_TryNormalAttack 0x7A9040); the server
	// passes them on and the other clients play that action.
	code := action
	if left {
		code |= 0x80
	}
	if shadow > 0 {
		hits *= 2
	}
	header := dto.AttackHeader{Targets: uint8(len(st.pairs)), Hits: uint8(hits), Skill: skill, Charge: charge, Action: code &^ 0x80, Left: code&0x80 != 0, WeaponAttack: uint8(s.weaponAttack), Display: uint8(s.degree(skill)), LastTick: a.tick32()}
	// A melee hit pushes hard on the weapon's knockback roll, which Power Knock-Back raises by its prop
	// (UserLocal_TryNormalAttack 0x7A8A62); a shot or a spell never does.
	if !magic && !a.needsProjectile(skill) {
		if w, ok := a.wz.Items[s.weaponID].(*wz.Weapon); ok {
			st.odds.chance = w.Knockback
		}
		if traitOf(skill).knockBack && data != nil {
			st.odds.chance += data.Prop
			st.odds.skill = data.Prop
		}
	}
	st.final = a.rollFinal(st)
	if kind := traitOf(skill).shove; kind != 0 && data != nil {
		st.shove = shove{kind: kind, x: float64(me.X), front: data.LT.X, back: data.RB.X}
		if kind == shoveRush && len(st.targets) > 0 {
			st.slide = rushSlide(data.LT.X, left)
		}
	}
	switch {
	case magic:
		return &request.MagicAttack{MagicAttackInfo: dto.MagicAttackInfo{AttackHeader: header, Damages: st.pairs, Position: me}}, st
	case a.needsProjectile(skill):
		// The client names the slot of the ammo it finds under Soul Arrow too; the server then takes none.
		info := dto.RangedAttackInfo{AttackHeader: header, Slot: uint16(a.projectileSlot(skill)), Damages: st.pairs, Position: me}
		_, arrow := a.b.Buff(constant.BuffFlagSoulArrow)
		_, partner := a.b.Buff(constant.BuffFlagShadowPartner)
		info.MarkStates(arrow, partner)
		return &request.RangedAttack{RangedAttackInfo: info}, st
	}
	return &request.Attack{CloseAttackInfo: dto.CloseAttackInfo{AttackHeader: header, Damages: st.pairs, Position: me}}, st
}

// rushRest is how long after a Rush that hit the client makes no swing that shoves mobs (UserLocal_TryNormalAttack
// 0x7A96FE).
const rushRest = 1770 * time.Millisecond

func rushSlide(lt int32, left bool) []bot.Slip {
	v, dir := int(lt/8), 1
	if v < 0 {
		v = -v
	}
	if left {
		dir = -1
	}
	var slide []bot.Slip
	for range 90 / bot.MoveTick {
		reach := v
		if dir*v < 30 {
			reach = 30
		}
		slide = append(slide, bot.Slip{X: dir * v, Reach: reach})
	}
	for range 180 / bot.MoveTick {
		v = int(float64(v) * 0.8)
		slide = append(slide, bot.Slip{X: dir * v, Reach: v})
	}
	return slide
}

func (a *BotActor) immune(oid uint32, magic bool) bool {
	if magic {
		return a.b.MobBuffs[oid][constant.MobBuffMagicImmunity] > 0
	}
	return a.b.MobBuffs[oid][constant.MobBuffWeaponImmunity] > 0
}

func (a *BotActor) shadowPartner() *wz.SkillLevelData {
	if d, id := a.given(giftPartner); d != nil && a.buffs[id] != nil {
		return d
	}
	return nil
}

type finalSwing struct {
	skill uint32
	after time.Duration
	at    time.Time
}

func (a *BotActor) rollFinal(st *strike) *finalSwing {
	sk := a.wz.Skills[st.skill]
	if sk == nil {
		return nil
	}
	weapon := a.stats().weaponType
	for fa, weapons := range sk.FinalAttacks {
		d := a.skill(fa)
		if d == nil || !slices.Contains(weapons, weapon) {
			continue
		}
		if a.rng.IntN(101) <= d.Prop {
			return &finalSwing{skill: fa, after: st.hit + (st.delay-st.hit)/3}
		}
	}
	return nil
}

func (a *BotActor) following() *finalSwing {
	if !a.now.Before(a.acting) {
		return nil
	}
	return a.final
}

func (a *BotActor) swingFinal(f *finalSwing, at types.Point[int16], left, air bool, gone map[uint32]bool) (bot.Outbound, *strike, bool) {
	if air && !a.airStrike(f.skill) || !a.loaded(f.skill) {
		return nil, nil, false
	}
	action, targets := a.swung(f.skill, at, left, gone)
	pkt, st := a.attack(f.skill, action, at, left, targets, 0)
	return pkt, st, true
}

func (a *BotActor) strikeSent(st *strike) {
	a.metrics.add(&a.metrics.Attacks, 1)
	if !st.walk {
		a.chase.key = ""
	}
	a.acting = a.now.Add(st.delay)
	a.slid, a.slide = a.now, st.slide
	if len(st.slide) > 0 {
		a.shoves = a.now.Add(rushRest)
		if !st.walk {
			a.body.slid()
		}
	}
	if a.final = st.final; a.final != nil {
		a.final.at = a.now.Add(a.final.after)
	}
	if st.walk {
		a.metrics.add(&a.metrics.WalkStrikes, 1)
	}
	if st.air {
		a.metrics.add(&a.metrics.AirStrikes, 1)
	}
	a.struck(st.targets)
	a.mobs.strike(st.pairs, !st.left, st.odds, st.shove)
	if st.unhides {
		a.unhide()
	}

	a.metrics.attacked(st.skill, len(st.targets), st.dealt, st.most)
	if t := a.pointPaid; t != nil {
		a.ledger.paid(a.b.Map, float64(a.mpCost(st.skill))*t.mp+float64(a.hpCost(st.skill))*t.hp)
	}
	share := 0.0
	if st.most > 0 {
		share = st.dealt / st.most * 100
	}
	how := ""
	switch {
	case st.air:
		how = " air"
	case st.walk:
		how = " walk"
	}
	me, _ := a.b.Position(a.wz)
	a.combatLog.write(fmt.Sprintf("%s %s strike skill=%d targets=%d/%d dealt=%.0f most=%.0f eff=%.0f%%%s map=%d at=(%d,%d)",
		a.now.Format("15:04:05.000"), a.b.Name, st.skill, len(st.targets), a.mobCount(st.skill), st.dealt, st.most, share, how,
		a.b.Map, me.X, me.Y))
}

func (a *BotActor) kills(skill uint32, mob foe) bool {
	s := a.stats()
	data := a.skill(skill)
	hits := 1
	if data != nil {
		hits = data.Hits()
	}
	var damage float64
	switch {
	case skill == healSkill, traitOf(skill).sparing && !mob.Boss, traitOf(skill).ambush:
		return false
	case a.magicSkill(skill):
		damage = s.magic(a, mob, skill, least)
	default:
		damage = s.physical(a, mob, skill, least)
	}
	return damage*float64(hits)*a.targetFactor(skill, 0) >= float64(mob.MaxHP)
}

type strikeChoice func(me types.Point[int16], left bool, flight time.Duration, fall bot.Fall, hit map[uint32]bool, spare purse) (uint32, bool)

type striker struct {
	a       *BotActor
	choose  strikeChoice
	spare   purse
	hit     map[uint32]bool
	planned map[bot.Outbound]*strike
	felled  map[uint32]bool
	left    map[uint32]float64
	finals  map[*finalSwing]bool
}

func (a *BotActor) newStriker(choose strikeChoice) *striker {
	return &striker{a: a, choose: choose, spare: a.spare(), hit: make(map[uint32]bool), planned: make(map[bot.Outbound]*strike),
		felled: make(map[uint32]bool), left: make(map[uint32]float64), finals: make(map[*finalSwing]bool)}
}

func (s *striker) strike(at types.Point[int16], left bool, flight time.Duration, fall bot.Fall) (bot.Strike, bool) {
	skill, ok := s.choose(at, left, flight, fall, s.hit, s.spare)
	if !ok {
		return bot.Strike{}, false
	}
	action, targets := s.a.swung(skill, at, left, s.hit)
	pkt, st := s.a.attack(skill, action, at, left, targets, 0)
	for _, oid := range st.targets {
		s.hit[oid] = true
	}
	return s.plan(pkt, st, flight > 0), true
}

func (s *striker) follow(f *finalSwing) bot.Striker {
	s.finals[f] = true
	return func(at types.Point[int16], left bool, flight time.Duration, _ bot.Fall) (bot.Strike, bool) {
		air := flight > 0
		pkt, st, ok := s.a.swingFinal(f, at, left, air, s.felled)
		if !ok {
			return bot.Strike{}, false
		}
		return s.plan(pkt, st, air), true
	}
}

func (s *striker) plan(pkt bot.Outbound, st *strike, air bool) bot.Strike {
	st.walk, st.air = true, air
	s.spare.hp, s.spare.mp = s.spare.hp-st.cost.hp, s.spare.mp-st.cost.mp
	for _, p := range st.pairs {
		if _, seen := s.left[p.OID]; !seen {
			s.left[p.OID] = s.a.hpLeft(p.OID, s.a.wz.Monsters[s.a.b.Mobs[p.OID].MobId])
		}
		for _, d := range p.DamagePairs {
			s.left[p.OID] -= float64(d.Damage)
		}
		s.felled[p.OID] = s.left[p.OID] <= 0
	}
	s.planned[pkt] = st
	out := bot.Strike{Packet: pkt, Action: st.delay, Slide: st.slide}
	if st.final != nil {
		out.Final, out.FinalAfter = s.follow(st.final), st.final.after
	}
	return out
}

// pays reports whether the bot can still spend a planned attack's HP and MP (BotActor.spare): the walk planned its
// attacks on what it had then, and a hit since may have taken that. Another packet it pays.
func (s *striker) pays(pkt bot.Outbound) bool {
	st := s.planned[pkt]
	return st == nil || s.a.spare().pays(st.cost)
}

func (s *striker) now(pkt bot.Outbound) bot.Outbound {
	st := s.planned[pkt]
	if st == nil {
		return pkt
	}
	targets := slices.DeleteFunc(slices.Clone(st.targets), func(oid uint32) bool {
		_, ok := s.a.b.Mobs[oid]
		return !ok
	})
	fresh, rolled := s.a.attack(st.skill, st.action, st.from, st.left, targets, 0)
	rolled.final, rolled.walk, rolled.air = st.final, st.walk, st.air
	delete(s.planned, pkt)
	s.planned[fresh] = rolled
	return fresh
}

func (s *striker) sent(pkt bot.Outbound) {
	if st := s.planned[pkt]; st != nil {
		s.a.strikeSent(st)
	}
}

func (a *BotActor) passing() strikeChoice {
	return func(me types.Point[int16], left bool, flight time.Duration, _ bot.Fall, hit map[uint32]bool, spare purse) (uint32, bool) {
		s, air := a.stats(), flight > 0
		best, found := uint32(0), false
		for _, skill := range a.attacks() {
			if traitOf(skill).hold > 0 || skill == healSkill || !a.swings(skill, spare, air) {
				continue
			}
			mobs := likely(a.finds(skill, s, me, left, arrival{}, hit), len(a.b.Mobs))
			kills := !slices.ContainsFunc(mobs, func(oid uint32) bool { return !a.kills(skill, a.foe(oid)) })
			if len(mobs) > 0 && kills && (!found || a.mpCost(skill) < a.mpCost(best)) {
				best, found = skill, true
			}
		}
		return best, found
	}
}
