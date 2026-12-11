package load

import (
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// The client lets one item use through every 200 ms once the server answered the last (sub_4C76DD).
const useGap = 200 * time.Millisecond

const answerTimeout = 3 * time.Second

// slotOf is the first slot of the tab holding the item, 0 when the bot has none.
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

// useExec drinks one potion the way the client sends it: one at a time, after the server's answer.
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

// castExec casts a buff on the bot (and the party in reach), or a skill that gives none such as a party heal, and
// holds for the skill's action like the client. The server answers a buff with the buff, and a skill without one
// with the stats that free the client's next request.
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
	// The character holds still while it casts, as it does while it swings: where a hit that can land meanwhile throws
	// it off its floor, it casts later, from where it keeps it.
	lock := a.castTime(e.skill, a.b.OnRope())
	if me, ok := a.b.Position(a.wz); ok && !a.body.endures(me, lock) {
		return failWith("EXPOSED")
	}
	tick := a.tick32()
	pkt := &request.ActiveSkill{OldX: int16(tick), OldY: int16(tick >> 16), SkillID: e.skill, SkillLevel: uint8(a.b.Skills[e.skill])}
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	e.sentAt = a.now
	e.until = a.now.Add(lock)
	a.metrics.add(&a.metrics.Casts, 1)
	return status{kind: running}
}

// castTime is how long the character holds still casting skill: on a rope or ladder the client plays rope2 or ladder2
// in place of the skill's own action (Skill_SendGenericPacket 0x7BFE6F); on a floor the bot holds the skill's action,
// a second at least.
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

// scrollExec reads a return scroll; it ends when the bot lands in the town.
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

// reviveExec presses the client's revive button: the bot goes back to the town of the map it died in.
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
