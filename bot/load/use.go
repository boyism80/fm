package load

import (
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

const useGap = 200 * time.Millisecond

const answerTimeout = 3 * time.Second

func (a *BotActor) slotOf(typ constant.InventoryType, itemID uint32) int16 {
	var slots []int16
	for slot, item := range a.b.Items[typ] {
		if slot > 0 && item.ItemID == itemID && item.Count > 0 {
			slots = append(slots, slot)
		}
	}
	if len(slots) == 0 {
		return 0
	}
	return slices.Min(slots)
}

func (a *BotActor) tick32() uint32 {
	return uint32(a.now.UnixMilli())
}

type useExec struct {
	item   uint32
	sentAt time.Time
}

func newUseExec(a *BotActor, item uint32) *useExec {
	return &useExec{item: item}
}

func (e *useExec) tick(a *BotActor) status {
	if !e.sentAt.IsZero() {
		if !a.locked {
			return status{kind: done}
		}
		if a.now.Sub(e.sentAt) > answerTimeout {
			return failWith("NO_ANSWER")
		}
		return status{kind: running}
	}
	slot := a.slotOf(constant.InventoryTypeConsume, e.item)
	if slot == 0 {
		return failWith("NO_ITEM")
	}
	if !a.lockExclusive(useGap) {
		return status{kind: running}
	}
	if err := a.b.Send(&request.UseItem{Tick: a.tick32(), Slot: uint16(slot), ItemID: e.item}); err != nil {
		return failWith("SEND")
	}
	e.sentAt, a.drank = a.now, a.now
	a.metrics.add(&a.metrics.Potions, 1)
	return status{kind: running}
}

func (e *useExec) receive(*BotActor, any) {}
func (e *useExec) stop(*BotActor)         {}

type castExec struct {
	skill    uint32
	sentAt   time.Time
	until    time.Time
	answered bool
}

func newCastExec(a *BotActor, skill uint32) *castExec {
	return &castExec{skill: skill}
}

func (e *castExec) tick(a *BotActor) status {
	if !e.sentAt.IsZero() {
		if a.now.Before(e.until) {
			return status{kind: running}
		}
		if !e.answered {
			return failWith("NO_BUFF")
		}
		return status{kind: done}
	}
	if why := a.refusal(e.skill, int(a.b.MP)); why != "" {
		return failWith(why)
	}
	var spot *request.SummonSpot
	if reach, ok := summonReach[constant.SkillID(e.skill)]; ok {
		// The client puts out a summon only as the character stands on a floor (Skill_SendRushPacket 0x7BDFA4). One cast
		// in a jump waits for the end of it.
		if a.b.Foothold <= 0 {
			if a.b.Foothold == 0 && a.walk.moving(a) {
				return status{kind: running}
			}
			return failWith("NO_FLOOR")
		}
		at, ok := a.b.SummonSpot(a.wz, reach)
		if !ok {
			return failWith("NO_SPOT")
		}
		spot = &request.SummonSpot{Position: at, FacingLeft: a.b.Stance%2 != 0}
	}
	lock := a.castTime(e.skill, a.b.OnRope())
	if me, ok := a.b.Position(a.wz); ok && !a.body.endures(me, lock) {
		return failWith("EXPOSED")
	}
	pkt := &request.ActiveSkill{Tick: a.tick32(), SkillID: e.skill, SkillLevel: uint8(a.b.Skills[e.skill]), Spot: spot}
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	e.sentAt = a.now
	e.until = a.now.Add(lock)
	a.metrics.add(&a.metrics.Casts, 1)
	return status{kind: running}
}

func (a *BotActor) castTime(skill uint32, rope bool) time.Duration {
	if !rope {
		return max(a.meanDelay(skill, a.stats()), time.Second)
	}
	action := uint8(46)
	if m := a.wz.Maps[a.b.Map]; m != nil {
		for _, r := range m.LadderRopes {
			if r.ID == -a.b.Foothold && r.Ladder {
				action = 45
			}
		}
	}
	return a.actionDelay(skill, action, a.stats())
}

func (e *castExec) receive(a *BotActor, pkt any) {
	switch p := pkt.(type) {
	case *response.UpdateSelfBuff:
		e.answered = e.answered || p.BuffID == int32(e.skill)
	case *response.UpdateSelfRidding:
		e.answered = e.answered || p.BuffID == int32(e.skill)
	case *response.UpdateStats:
		if d := a.skill(e.skill); p.UnlockAction && d != nil && d.Time == 0 {
			e.answered = true
		}
	}
}

func (e *castExec) stop(*BotActor) {}

type scrollExec struct {
	item   uint32
	from   uint32
	sentAt time.Time
}

func newScrollExec(a *BotActor, item uint32) *scrollExec {
	return &scrollExec{item: item, from: a.b.Map}
}

func (e *scrollExec) tick(a *BotActor) status {
	if a.b.Map != e.from {
		return status{kind: done}
	}
	if !e.sentAt.IsZero() {
		if a.now.Sub(e.sentAt) > answerTimeout {
			return failWith("NO_WARP")
		}
		return status{kind: running}
	}
	slot := a.slotOf(constant.InventoryTypeConsume, e.item)
	if slot == 0 {
		return failWith("NO_ITEM")
	}
	if !a.lockExclusive(useGap) {
		return status{kind: running}
	}
	if err := a.b.Send(&request.UseReturnScroll{Tick: a.tick32(), Slot: uint16(slot), ItemID: e.item}); err != nil {
		return failWith("SEND")
	}
	e.sentAt = a.now
	return status{kind: running}
}

func (e *scrollExec) receive(*BotActor, any) {}
func (e *scrollExec) stop(*BotActor)         {}

type reviveExec struct {
	sentAt time.Time
}

func newReviveExec(a *BotActor) *reviveExec {
	return &reviveExec{}
}

func (e *reviveExec) tick(a *BotActor) status {
	if a.b.HP > 0 {
		return status{kind: done}
	}
	if !e.sentAt.IsZero() {
		if a.now.Sub(e.sentAt) > answerTimeout {
			return failWith("NO_REVIVE")
		}
		return status{kind: running}
	}
	if err := a.b.Send(&request.Warp{}); err != nil {
		return failWith("SEND")
	}
	e.sentAt = a.now
	return status{kind: running}
}

func (e *reviveExec) receive(*BotActor, any) {}
func (e *reviveExec) stop(*BotActor)         {}
