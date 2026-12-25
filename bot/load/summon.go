package load

import (
	"cmp"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

type summon struct {
	oid            uint32
	skill          uint32
	kind           constant.SummonType
	follows        bool
	position       types.Point[int16]
	attacked       time.Time
	healAt, buffAt time.Time
}

var summonReach = map[constant.SkillID]int{
	constant.SkillBeholder:     0,
	constant.SkillElquines:     0,
	constant.SkillIfrit:        0,
	constant.SkillSummonDragon: 0,
	constant.SkillBahamut:      0,
	constant.SkillSilverHawk:   0,
	constant.SkillPhoenix:      0,
	constant.SkillGoldenEagle:  0,
	constant.SkillFreezer:      0,
	constant.SkillOctopus:      45,
}

const summonGap = 60

func summonInterval(skill uint32) time.Duration {
	return cmp.Or(traitOf(skill).every, 3*time.Second)
}

func (a *BotActor) receiveSummon(pkt any) {
	switch p := pkt.(type) {
	case *response.SpawnSummon:
		if p.OwnerID != a.b.CharID {
			return
		}
		a.summons[p.OID] = &summon{
			oid:      p.OID,
			skill:    uint32(p.SkillID),
			kind:     p.SummonType,
			follows:  p.MovementType == constant.SummonMoveFollow || p.MovementType == constant.SummonMoveCircleFollow,
			position: types.Point[int16]{X: p.Position.X, Y: p.Position.Y},
			attacked: a.now,
		}
	case *response.RemoveSummon:
		if p.OwnerID == a.b.CharID {
			delete(a.summons, p.OID)
		}
	case *response.Warp:
		clear(a.summons)
	}
}

func (a *BotActor) tickSummons() {
	if len(a.summons) == 0 {
		return
	}
	me, ok := a.b.Position(a.wz)
	if !ok {
		return
	}
	for _, s := range a.summons {
		if s.follows && (absDiff(s.position.X, me.X) > summonGap || absDiff(s.position.Y, me.Y) > summonGap) {
			from := s.position
			s.position = me
			_ = a.b.Send(&request.MoveSummon{OID: s.oid, Position: types.Vector2[int16]{X: from.X, Y: from.Y}, Fragments: []dto.MoveFragment{
				&dto.AbsoluteLifeMovement{BasicMovement: &dto.BasicMovement{}, Position: types.Vector2[int16]{X: me.X, Y: me.Y}, Duration: 300},
			}})
		}
		switch {
		case s.kind == constant.SummonTypeNormal && a.now.Sub(s.attacked) > summonInterval(s.skill):
			a.summonAttack(s)
		case s.kind == constant.SummonTypeBuff:
			a.beholder(s)
		}
	}
}

func (a *BotActor) beholder(s *summon) {
	facing := uint8(0)
	if a.b.Stance%2 != 0 {
		facing = 0x80
	}
	if heal := a.skill(uint32(constant.SkillBeholdersHealing)); heal != nil && a.now.After(s.healAt) && a.b.HP < a.b.MaxHP {
		berserk := a.berserk()
		if berserk == nil || (int(a.b.HP)+heal.HP)*100 <= int(a.b.MaxHP)*berserk.X {
			if err := a.b.Send(&request.SummonSkill{SummonOID: s.oid, SubSkillID: uint32(constant.SkillBeholdersHealing), Action: facing | 6}); err != nil {
				return
			}
			s.healAt = a.now.Add(time.Duration(heal.X) * time.Second)
			return
		}
	}
	buff := a.skill(uint32(constant.SkillBeholdersBuff))
	if buff == nil || !a.now.After(s.buffAt) {
		return
	}
	var picks []uint8
	for i, v := range []int{buff.PDD, buff.MDD, buff.ACC, buff.EVA, buff.PAD} {
		for range i + 1 {
			if v > 0 {
				picks = append(picks, uint8(i))
			}
		}
	}
	if len(picks) == 0 {
		return
	}
	index := picks[a.rng.IntN(len(picks))]
	if err := a.b.Send(&request.SummonSkill{SummonOID: s.oid, SubSkillID: uint32(constant.SkillBeholdersBuff), Action: facing | (index + 7), BuffEffectIndex: index}); err != nil {
		return
	}
	s.buffAt = a.now.Add(time.Duration(buff.X) * time.Second)
}

func (a *BotActor) summonAttack(s *summon) {
	sk := a.wz.Skills[s.skill]
	data := a.skill(s.skill)
	if sk == nil || data == nil {
		return
	}
	var targets []uint32
	var facingLeft bool
	if traitOf(s.skill).sweep {
		targets, facingLeft = a.sweep(s, sk)
	} else {
		targets, facingLeft = a.reach(s, sk)
	}
	if len(targets) == 0 {
		return
	}
	s.attacked = a.now
	var pairs []dto.AttackPair
	for _, oid := range targets {
		model := a.wz.Monsters[a.b.Mobs[oid].MobId]
		damage := uint32(a.summoned(model, s.skill, data, a.dice()))
		if a.immune(oid, data.MAD > 0) {
			damage = 1
		}
		pairs = append(pairs, dto.AttackPair{OID: oid, DamagePairs: []dto.DamagePair{{Damage: damage}}})
	}
	// The client sends the action with the facing in its top bit: attack1 is action 4 (Summon_TryAttack 0x668E56).
	animation := uint8(4)
	if facingLeft {
		animation |= 0x80
	}
	if err := a.b.Send(&request.SummonAttack{SummonOID: s.oid, Tick: a.tick32(), Animation: animation, Damages: pairs}); err != nil {
		return
	}
	a.metrics.add(&a.metrics.SummonAttacks, 1)
	a.struck(targets)
}

func (a *BotActor) sweep(s *summon, sk *wz.Skill) ([]uint32, bool) {
	side := func(left bool) []uint32 {
		area := types.Rect[int32]{Left: int32(s.position.X) + sk.SummonLT.X, Top: int32(s.position.Y) + sk.SummonLT.Y, Right: int32(s.position.X) + sk.SummonRB.X, Bottom: int32(s.position.Y) + sk.SummonRB.Y}
		if !left {
			area.Left, area.Right = int32(s.position.X)-sk.SummonRB.X, int32(s.position.X)-sk.SummonLT.X
		}
		var oids []uint32
		for oid, mob := range a.b.Mobs {
			model := a.wz.Monsters[mob.MobId]
			if model == nil || model.Invincible {
				continue
			}
			p := mob.Position
			if int32(p.X) >= area.Left && int32(p.X) <= area.Right && int32(p.Y) >= area.Top && int32(p.Y) <= area.Bottom {
				oids = append(oids, oid)
			}
			if len(oids) == max(sk.SummonMobCount, 1) {
				break
			}
		}
		return oids
	}
	left, right := side(true), side(false)
	if len(left) > len(right) {
		return left, true
	}
	return right, false
}

func (a *BotActor) reach(s *summon, sk *wz.Skill) ([]uint32, bool) {
	from, ok := a.b.Position(a.wz)
	if !ok {
		return nil, false
	}
	if s.skill == uint32(constant.SkillGaviota) {
		from = s.position
	}
	retry := s.skill == uint32(constant.SkillOctopus) || s.skill == uint32(constant.SkillWrathOfTheOctopus)
	for {
		first, found := a.nearestMob(from)
		if !found {
			return nil, false
		}
		mob := a.b.Mobs[first]
		body := a.wz.Monsters[mob.MobId].BodyAt(mob.Position, mob.Stance%2 != 0)
		x, y, sp, r := int32(s.position.X), int32(s.position.Y)+sk.SummonSP.Y, sk.SummonSP.Y, int32(sk.SummonRange)
		left := summonReaches(body, x, x+sp, x-r, y)
		if left || summonReaches(body, x, x-sp, x+r, y) {
			return a.splash(s, sk, first), left
		}
		if !retry {
			return nil, false
		}
		retry = false
		from = s.position
	}
}

func (a *BotActor) nearestMob(at types.Point[int16]) (uint32, bool) {
	var best uint32
	bestDist := int64(-1)
	for oid, mob := range a.b.Mobs {
		model := a.wz.Monsters[mob.MobId]
		if model == nil || model.Invincible {
			continue
		}
		dx, dy := int64(mob.Position.X)-int64(at.X), int64(mob.Position.Y)-int64(at.Y)
		if dx < -300 || dx > 300 || dy < -100 || dy > 100 {
			continue
		}
		if d := dx*dx + dy*dy; bestDist < 0 || d < bestDist {
			best, bestDist = oid, d
		}
	}
	return best, bestDist >= 0
}

func summonReaches(body types.Rect[int32], x, x0, x1, y int32) bool {
	leftward := x0 > x1
	for at := x0; leftward && at > x1 || !leftward && at < x1; {
		var slice types.Rect[int32]
		if leftward {
			slice = types.Rect[int32]{Left: max(at-20, x1), Right: at}
			slice.Top, slice.Bottom = y-(x-at)/4, y+(x-at)/4
			at -= 20
		} else {
			slice = types.Rect[int32]{Left: at, Right: min(at+20, x1)}
			slice.Top, slice.Bottom = y-(at-x)/4, y+(at-x)/4
			at += 20
		}
		if max(slice.Left, body.Left) < min(slice.Right, body.Right) && max(slice.Top, body.Top) < min(slice.Bottom, body.Bottom) {
			return true
		}
	}
	return false
}

func (a *BotActor) splash(s *summon, sk *wz.Skill, first uint32) []uint32 {
	targets := []uint32{first}
	if !traitOf(s.skill).splash {
		return targets
	}
	at := a.b.Mobs[first].Position
	area := types.Rect[int32]{Left: int32(at.X) + sk.SummonLT.X, Top: int32(at.Y) + sk.SummonLT.Y, Right: int32(at.X) + sk.SummonRB.X, Bottom: int32(at.Y) + sk.SummonRB.Y}
	for oid, mob := range a.b.Mobs {
		if len(targets) == max(sk.SummonMobCount, 1) {
			break
		}
		model := a.wz.Monsters[mob.MobId]
		if oid == first || model == nil || model.Invincible {
			continue
		}
		body := model.BodyAt(mob.Position, mob.Stance%2 != 0)
		if max(area.Left, body.Left) < min(area.Right, body.Right) && max(area.Top, body.Top) < min(area.Bottom, body.Bottom) {
			targets = append(targets, oid)
		}
	}
	return targets
}
