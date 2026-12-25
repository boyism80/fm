package load

import (
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

const shipVehicle = 1932000

// shipAway is how long the client makes no ship attack after the character asks to get off and gets on again as soon as
// it may: both locks, and the server's answers.
const shipAway = (2*bot.RideRest + bot.RideAnswer) * time.Millisecond

var afloat = figure{Left: -31, Top: -83, Right: 31, Bottom: -10}

type ship struct {
	a                   *BotActor
	rode                bool
	changed             time.Time
	boarding, alighting bool
	asked               time.Time
	poised              time.Time
	mapID               uint32
	aboard, afoot       float64
}

func (s *ship) receive(pkt any) {
	switch p := pkt.(type) {
	case *response.UpdateSelfRidding:
		s.boarding, s.changed = false, s.a.now
	case *response.CancelSelfBuff:
		for _, flag := range p.Buffs {
			if flag == constant.BuffFlagMonsterRiding {
				s.alighting, s.changed = false, s.a.now
			}
		}
	}
}

func (s *ship) changing() bool {
	return s.boarding || s.alighting || s.rode != (s.a.b.Ride() != 0) || s.free() > 0
}

func (s *ship) free() time.Duration {
	return max(bot.RideRest*time.Millisecond-s.a.now.Sub(s.changed), 0)
}

func (s *ship) rest() time.Duration {
	if s.boarding || s.alighting {
		return s.answered() + bot.RideRest*time.Millisecond
	}
	return s.free()
}

func (s *ship) answered() time.Duration {
	return max(bot.RideAnswer*time.Millisecond-s.a.now.Sub(s.asked), bot.MoveTick*time.Millisecond)
}

func (s *ship) vehicle() int32 {
	switch {
	case s.boarding:
		return shipVehicle
	case s.alighting:
		return 0
	}
	vehicle, _ := s.a.b.Buff(constant.BuffFlagMonsterRiding)
	return vehicle
}

func (s *ship) bound() uint32 {
	switch {
	case s.boarding:
		return uint32(constant.SkillBattleship)
	case s.alighting:
		return 0
	}
	return s.a.b.Ride()
}

func (s *ship) poise() {
	s.poised = s.a.now
}

func (s *ship) board() error {
	id := uint32(constant.SkillBattleship)
	err := s.a.b.Send(&request.ActiveSkill{Tick: s.a.tick32(), SkillID: id, SkillLevel: uint8(s.a.b.Skills[id])})
	s.boarding, s.asked = err == nil, s.a.now
	s.saddle()
	return err
}

func (s *ship) alight() error {
	err := s.a.b.Send(&request.CancelBuff{SourceID: int32(s.a.b.Ride())})
	s.alighting, s.asked = err == nil, s.a.now
	s.saddle()
	return err
}

func (s *ship) tick() {
	a := s.a
	if a.b.Skills[uint32(constant.SkillBattleship)] <= 0 {
		return
	}
	// The answer to a request the client sends one at a time comes after what it does: one that put the character on
	// no ship refused it.
	s.boarding = s.boarding && a.locked
	if riding := a.b.Ride() != 0; riding != s.rode {
		s.rode, s.changed = riding, a.now
	}
	s.saddle()
	if free := s.free(); free > 0 && free < tickInterval {
		a.wake(a.now.Add(free))
	}
	if a.b.Ride() != 0 && !s.changing() && s.spares() {
		_ = s.alight()
	}
}

func (s *ship) spares() bool {
	a := s.a
	hit, ok := a.body.due(tickInterval)
	if !ok {
		return false
	}
	return s.worth(hit.hp) > max(shipAway-max(a.acting.Sub(a.now), a.walk.busy(a)), 0)
}

func (s *ship) struck(targets []uint32) {
	a := s.a
	if a.b.Skills[uint32(constant.SkillBattleship)] <= 0 {
		return
	}
	if s.mapID != a.b.Map {
		s.mapID, s.aboard, s.afoot = a.b.Map, 0, 0
	}
	var foes []foe
	for _, oid := range targets {
		if f := a.foe(oid); f.Mob != nil {
			foes = append(foes, f)
		}
	}
	aboard, afoot := 0.0, 0.0
	for id := range a.b.Skills {
		sk := a.wz.Skills[id]
		if !a.strikes(id) || a.skill(id) == nil || a.skill(id).Cooldown > 0 {
			continue
		}
		rate := s.rate(id, foes)
		switch sk.State() {
		case wz.SkillStateBattleship:
			aboard = max(aboard, rate)
		case wz.SkillStateAny:
			if afoot = max(afoot, rate); sk.Rideable() {
				aboard = max(aboard, rate)
			}
		}
	}
	s.aboard, s.afoot = s.aboard+aboard, s.afoot+afoot
}

func (s *ship) rate(skill uint32, foes []foe) float64 {
	a, st := s.a, s.a.stats()
	n := min(len(foes), a.mobCount(skill))
	exp := 0.0
	for i, f := range foes[:n] {
		if takes := st.strikes(a, f, skill, i, n); takes > 0 {
			exp += float64(f.EXP) / takes
		}
	}
	return exp / a.attackTime(skill, a.meanDelay(skill, st), n).Seconds()
}

func (s *ship) gain() float64 {
	if s.aboard <= 0 {
		return 0
	}
	return max(1-s.afoot/s.aboard, 0)
}

func (s *ship) worth(hp float64) time.Duration {
	id := uint32(constant.SkillBattleship)
	whole := 2000 * max(int(s.a.b.Level)+2*int(s.a.b.Skills[id])-120, 1)
	return time.Duration(hp / float64(whole) * s.gain() * float64(s.a.skill(id).Cooldown))
}

func (s *ship) embark() {
	a := s.a
	if a.b.Ride() != 0 || s.changing() || !s.sails() || a.b.OnRope() || a.b.Grabs(a.now) || a.walk.moving(a) && !a.walk.anchored {
		return
	}
	if s.poised.Equal(a.now) && !a.now.Before(a.acting) {
		return
	}
	if a.lockExclusive(skillUseGap) {
		_ = s.board()
	}
}

func (s *ship) sails() bool {
	a := s.a
	r := a.orders.running
	if r == nil || r.act.Kind != "hunt" {
		return false
	}
	if s.bound() != 0 {
		return true
	}
	why := a.refusal(uint32(constant.SkillBattleship), int(a.b.MP))
	return why == "" || why == rideChange
}

func (s *ship) saddle() {
	id := uint32(constant.SkillBattleship)
	s.a.b.Saddle = bot.Saddle{Skill: id, Level: uint8(s.a.b.Skills[id]), Free: s.free()}
	if s.sails() {
		s.a.b.Saddle.Vehicle = shipVehicle
	}
	if s.boarding || s.alighting {
		s.a.b.Saddle.Answered = s.answered()
	}
}

func (a *BotActor) figure() figure {
	if a.b.Ride() != 0 {
		return afloat
	}
	return upright
}
