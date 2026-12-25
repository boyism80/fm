package game

import (
	"fmt"
	"time"

	"github.com/boyism80/fm/core/clock"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

// EquipmentBonusExp follows how long each equipment with a bonus exp table has been worn; the time starts over when it is taken off.
type EquipmentBonusExp struct {
	owner     *Character
	wornSince map[constant.EquipmentPartsType]time.Time
}

func NewEquipmentBonusExp(owner *Character) *EquipmentBonusExp {
	return &EquipmentBonusExp{owner: owner, wornSince: make(map[constant.EquipmentPartsType]time.Time)}
}

func (b *EquipmentBonusExp) timerKey(parts constant.EquipmentPartsType) string {
	return fmt.Sprintf("equipment_bonus_exp:%d", parts)
}

func (b *EquipmentBonusExp) table(parts constant.EquipmentPartsType) wz.BonusExp {
	equipment := b.owner.inventory.equipped[parts]
	if equipment == nil {
		return nil
	}
	return equipment.GetModel().(wz.Equipment).GetBonusExp()
}

func (b *EquipmentBonusExp) Percent() int {
	percent := 0
	now := clock.Now()
	for parts, since := range b.wornSince {
		step, _ := b.table(parts).At(now.Sub(since))
		percent += step.Percent
	}
	return percent
}

func (b *EquipmentBonusExp) changeEquipment(parts constant.EquipmentPartsType) {
	delete(b.wornSince, parts)
	b.owner.RemoveTimer(b.timerKey(parts))
	if len(b.table(parts)) > 0 {
		b.wear(parts, 0)
	}
}

func (b *EquipmentBonusExp) wear(parts constant.EquipmentPartsType, worn time.Duration) {
	b.wornSince[parts] = clock.Now().Add(-worn)
	if step, ok := b.table(parts).At(worn); ok {
		b.owner.listener.OnEquipmentBonusExp(b.owner, parts, step)
	}
	b.scheduleStep(parts, worn)
}

func (b *EquipmentBonusExp) scheduleStep(parts constant.EquipmentPartsType, worn time.Duration) {
	next, ok := b.table(parts).After(worn)
	if !ok {
		b.owner.RemoveTimer(b.timerKey(parts))
		return
	}
	b.owner.AddTimer(b.timerKey(parts), next.WornFor-worn, false, func() {
		b.owner.listener.OnEquipmentBonusExp(b.owner, parts, next)
		b.scheduleStep(parts, next.WornFor)
	})
}

// An equipment the character already wore on another server goes on from there; the others start now.
func (b *EquipmentBonusExp) resume() {
	for parts := range b.owner.inventory.equipped {
		if len(b.table(parts)) == 0 {
			continue
		}
		if since, worn := b.wornSince[parts]; worn {
			b.scheduleStep(parts, clock.Now().Sub(since))
			continue
		}
		b.wear(parts, 0)
	}
}

func (b *EquipmentBonusExp) WornFor(parts constant.EquipmentPartsType) (time.Duration, bool) {
	since, ok := b.wornSince[parts]
	return clock.Now().Sub(since), ok
}

func (b *EquipmentBonusExp) SetWornFor(parts constant.EquipmentPartsType, worn time.Duration) bool {
	if _, ok := b.wornSince[parts]; !ok {
		return false
	}
	b.wear(parts, worn)
	return true
}

func (b *EquipmentBonusExp) Load(wornSince map[int32]int64) {
	for parts, since := range wornSince {
		if len(b.table(constant.EquipmentPartsType(parts))) > 0 {
			b.wornSince[constant.EquipmentPartsType(parts)] = time.UnixMilli(since)
		}
	}
}

func (b *EquipmentBonusExp) BuildRPC() map[int32]int64 {
	wornSince := make(map[int32]int64, len(b.wornSince))
	for parts, since := range b.wornSince {
		wornSince[int32(parts)] = since.UnixMilli()
	}
	return wornSince
}
