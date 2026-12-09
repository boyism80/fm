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

// strike is an attack the bot built, kept until it goes out: then the bot notes the mobs it hit and the push it gave.
type strike struct {
	skill   uint32
	targets []uint32
	pairs   []dto.AttackPair
	// dealt is the damage the attack's hits rolled on its targets, past what HP they had; most is what it does on
	// average on as many mobs as it hits at most, of its first target's kind.
	dealt, most float64
	left        bool
	odds        pushOdds
	shove       shove
	// delay is how long the action holds the bot, hit when within it the attack lands.
	delay, hit time.Duration
	mp         int
	// walk and air tell an attack planned into a walk and one made in the air.
	walk, air bool
	// unhides tells an attack after which the client takes the character out of Dark Sight.
	unhides bool
}

// groundSwings are the swings the client makes only from a floor (UserLocal_TryNormalAttack 0x7A7945): Dragon Roar,
// the rushes, Assassinate, Boomerang Step and the pirates' dashes.
var groundSwings = []uint32{1311006, 1121006, 1221007, 1321003, 4221001, 4221007, 5101002, 5111006, 5121004, 5121005, 5121007, 5221003, 1009, 10001009, 15111003, 15111004}

// airSpells are the spells the client casts in the air (UserLocal_TryMagicAttack 0x7ABDE8): Heal and Explosion.
var airSpells = []uint32{healSkill, 2111002}

// airStrike reports whether the client makes the attack in the air. A spell wants a floor but for airSpells, a bow
// or crossbow shot does too (UserLocal_TryShootAttack 0x7A9E43), and a swing only for groundSwings.
func (a *BotActor) airStrike(skill uint32) bool {
	switch {
	case a.magicSkill(skill):
		return slices.Contains(airSpells, skill)
	case a.needsProjectile(skill):
		t := a.stats().weaponType
		return t != 45 && t != 46
	}
	return !slices.Contains(groundSwings, skill)
}

// attack builds the attack the client sends for the skill and action from me, facing left or right, on the targets,
// with the time in ms a keydown attack was held (0 for any other).
func (a *BotActor) attack(skill uint32, action uint8, me types.Point[int16], left bool, targets []uint32, charge uint32) (bot.Outbound, *strike) {
	magic := a.magicSkill(skill)
	s := a.stats()
	data := a.skill(skill)
	hits := 1
	if data != nil {
		hits = data.Hits()
	}
	st := &strike{skill: skill, left: left, delay: a.actionDelay(action, s), unhides: a.wz.Skills[skill] != nil && a.wz.Skills[skill].Unhides()}
	if t := a.wz.Actions[actionNames[action]]; t.Delay > 0 {
		st.hit = st.delay * time.Duration(t.Hit) / time.Duration(t.Delay)
	}
	// A held stream's shots play no action of their own: the character stays in its keydown pose (UserLocal_TryShootAttack
	// 0x7AA873), and the stream times them.
	if isStream(skill) {
		st.delay, st.hit = 0, 0
	}
	charged := chargeFactor(skill, charge)
	st.mp = a.mpCost(skill)
	// Shadow Partner repeats each hit after the hits themselves.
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
				damages[j].Damage = uint32(s.heal(a, mob, len(targets), a.roll))
			case a.roll(lo, hi) < avoid(mob.Mob):
			case a.immune(oid, magic):
				damages[j].Damage = 1
			case magic:
				damages[j].Damage = uint32(s.magic(a, mob, skill, a.roll) * charged)
			default:
				damages[j].Damage = uint32(s.physical(a, mob, skill, a.roll) * charged)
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
	// The client sends the action with the facing in its top bit, then a byte it reads off the user, then the attack
	// speed (UserLocal_TryNormalAttack 0x7A9040); the server passes them on and the other clients play that action.
	code := action
	if left {
		code |= 0x80
	}
	if shadow > 0 {
		hits *= 2
	}
	header := dto.AttackHeader{Targets: uint8(len(st.pairs)), Hits: uint8(hits), Skill: skill, Charge: charge, Unk: code, Display: uint8(s.attackSpeed), LastTick: a.tick32()}
	// A melee hit pushes hard on the weapon's knockback roll, which Power Knock-Back raises by its prop
	// (UserLocal_TryNormalAttack 0x7A8A62); a shot or a spell never does.
	if !magic && !a.needsProjectile(skill) {
		if w, ok := a.wz.Items[s.weaponID].(*wz.Weapon); ok {
			st.odds.chance = w.Knockback
		}
		if (skill == uint32(constant.SkillPowerKnockBack) || skill == uint32(constant.SkillPowerKnockBack3201003)) && data != nil {
			st.odds.chance += data.Prop
			st.odds.skill = data.Prop
		}
	}
	if kind, ok := skillShoves[skill]; ok && data != nil {
		st.shove = shove{kind: kind, x: float64(me.X), front: data.LT.X, back: data.RB.X}
	}
	switch {
	case magic:
		return &request.MagicAttack{MagicAttackInfo: dto.MagicAttackInfo{AttackHeader: header, Damages: st.pairs, Position: me}}, st
	case a.needsProjectile(skill):
		var slot int16
		if !a.soulArrow() {
			slot = a.projectileSlot(skill)
		}
		return &request.RangedAttack{RangedAttackInfo: dto.RangedAttackInfo{AttackHeader: header, Slot: uint16(slot), Damages: st.pairs, Position: me}}, st
	}
	return &request.Attack{CloseAttackInfo: dto.CloseAttackInfo{AttackHeader: header, Damages: st.pairs, Position: me}}, st
}

// immune reports whether the server showed mob oid immune to the kind of the hit, magic or weapon: then the hit
// does 1 (the server's attack.ordinary).
func (a *BotActor) immune(oid uint32, magic bool) bool {
	if magic {
		return a.b.MobBuffs[oid][constant.MobBuffMagicImmunity] > 0
	}
	return a.b.MobBuffs[oid][constant.MobBuffWeaponImmunity] > 0
}

// shadowPartner is the level data of the Shadow Partner on the bot, nil when none is.
func (a *BotActor) shadowPartner() *wz.SkillLevelData {
	for _, id := range partners {
		if _, ok := a.buffs[uint32(id)]; ok {
			return a.skill(uint32(id))
		}
	}
	return nil
}

// rollFinal rolls the Final Attack that may follow the skill sent: the first of the skill's list the bot learned for
// the weapon it holds goes on its prop out of 101 (UserLocal_RollFinalAttack 0x7AD69C). The client sends it a third
// of the way from the hit to the end of the action (UserLocal_TryNormalAttack 0x7A93AD). A basic attack has no list.
func (a *BotActor) rollFinal(skill uint32, st *strike) (uint32, time.Time) {
	sk := a.wz.Skills[skill]
	if sk == nil {
		return 0, time.Time{}
	}
	weapon := a.stats().weaponType
	for fa, weapons := range sk.FinalAttacks {
		d := a.skill(fa)
		if d == nil || !slices.Contains(weapons, weapon) {
			continue
		}
		if a.rng.IntN(101) <= d.Prop {
			return fa, a.now.Add(st.hit + (st.delay-st.hit)/3)
		}
	}
	return 0, time.Time{}
}

// strikeSent notes an attack that went out: the mobs it hit and the push its hits give the mobs the bot moves, and in
// the combat record how much of what it does at most it did.
func (a *BotActor) strikeSent(st *strike) {
	a.metrics.add(&a.metrics.Attacks, 1)
	a.acting = a.now.Add(st.delay)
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

// kills reports whether the attack kills the mob at full HP even when every hit rolls its lowest.
func (a *BotActor) kills(skill uint32, mob foe) bool {
	s := a.stats()
	data := a.skill(skill)
	hits := 1
	if data != nil {
		hits = data.Hits()
	}
	lowest := func(lo, hi float64) float64 { return lo }
	var damage float64
	switch {
	case skill == healSkill, slices.Contains(sparing, constant.SkillID(skill)) && !mob.Boss, slices.Contains(ambushes, constant.SkillID(skill)):
		return false
	case a.magicSkill(skill):
		damage = s.magic(a, mob, skill, lowest)
	default:
		damage = s.physical(a, mob, skill, lowest)
	}
	return damage*float64(hits)*a.targetFactor(skill, 0) >= float64(mob.MaxHP)
}

// strikeChoice names the attack to make from me facing left or right, on a floor or in the air, past the mobs
// already hit and with the MP left; no targets means none.
type strikeChoice func(me types.Point[int16], left, air bool, hit map[uint32]bool, mp int) (uint32, uint8, []uint32)

// striker plans the attacks of one walk. choose names the attack to make from a spot, given the mobs the walk's
// earlier strikes hit and the MP left after them; the striker keeps the attacks until the walk sends them.
type striker struct {
	a       *BotActor
	choose  strikeChoice
	mp      int
	hit     map[uint32]bool
	planned map[bot.Outbound]*strike
}

func (a *BotActor) newStriker(choose strikeChoice) *striker {
	return &striker{a: a, choose: choose, mp: a.spare(), hit: make(map[uint32]bool), planned: make(map[bot.Outbound]*strike)}
}

func (s *striker) strike(at types.Point[int16], left, air bool) (bot.Outbound, time.Duration, bool) {
	skill, action, targets := s.choose(at, left, air, s.hit, s.mp)
	if len(targets) == 0 {
		return nil, 0, false
	}
	pkt, st := s.a.attack(skill, action, at, left, targets, 0)
	st.walk, st.air = true, air
	s.mp -= st.mp
	for _, oid := range st.targets {
		s.hit[oid] = true
	}
	s.planned[pkt] = st
	return pkt, st.delay, true
}

// pays reports whether the bot's MP still pays a planned attack beside the share Magic Guard keeps (BotActor.spare):
// the walk planned its attacks on the MP it had then, and a hit since may have taken that MP. Another packet it pays.
func (s *striker) pays(pkt bot.Outbound) bool {
	st := s.planned[pkt]
	return st == nil || s.a.spare() >= st.mp
}

// sent notes a planned attack the walk sent; another packet it leaves alone.
func (s *striker) sent(pkt bot.Outbound) {
	if st := s.planned[pkt]; st != nil {
		s.a.strikeSent(st)
	}
}

// passing is what a walk on the way strikes: a mob in front that the attack kills at one blow, so the bot walks on
// without the mob knocking it back, with the attack of the least MP that does; a mob that would hold it longer it
// leaves alone.
func (a *BotActor) passing(skills []attackChoice) strikeChoice {
	if len(skills) == 0 {
		return nil
	}
	return func(me types.Point[int16], left, air bool, hit map[uint32]bool, mp int) (uint32, uint8, []uint32) {
		s := a.stats()
		var bestSkill uint32
		var bestAction uint8
		var best []uint32
		for _, choice := range skills {
			skill := choice.ID
			if _, held := keyDowns[constant.SkillID(skill)]; held || skill == healSkill || !a.swings(skill, mp, air) {
				continue
			}
			action := a.attackAction(skill, s)
			area, ok := a.area(skill, action, me, left)
			if !ok {
				continue
			}
			limit := a.mobCount(skill)
			var targets []uint32
			kills := true
			for oid, mob := range a.b.Mobs {
				model := a.wz.Monsters[mob.MobId]
				if model == nil || model.Invincible || hit[oid] || !area.meets(mob.Position, model.BodyAt(mob.Position, mob.Stance%2 != 0)) {
					continue
				}
				kills = kills && a.kills(skill, a.foe(oid))
				targets = append(targets, oid)
			}
			if kills && len(targets) > 0 && (len(best) == 0 || a.mpCost(skill) < a.mpCost(bestSkill)) {
				bestSkill, bestAction, best = skill, action, targets[:min(len(targets), limit)]
			}
		}
		return bestSkill, bestAction, best
	}
}
