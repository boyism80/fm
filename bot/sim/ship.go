package sim

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/response"
)

const (
	shipVehicle = 1932000
	shipGauge   = 5221999
	gaugeUnit   = 10
)

type ship struct {
	hp    int
	buffs []dto.BuffEntry
}

func (w *World) board(data *wz.SkillLevelData) {
	most := gaugeUnit * max(200*(int(w.me.Level)+2*int(w.me.Skills[uint32(constant.SkillBattleship)])-120), 1)
	if w.ship.hp == 0 || w.ship.hp > most {
		w.ship.hp = most
	}
	w.ship.buffs = []dto.BuffEntry{{Buff: constant.BuffFlagMonsterRiding, Value: shipVehicle}}
	for flag, v := range data.StatBuffs() {
		w.ship.buffs = append(w.ship.buffs, dto.BuffEntry{Buff: flag, Value: v})
	}
	w.send(&response.UpdateSelfRidding{BuffID: int32(constant.SkillBattleship), MountID: shipVehicle, Buffs: w.ship.buffs})
	if w.ship.hp < most {
		w.gauge()
	}
	w.stats(nil, true)
}

func (w *World) alight() {
	if w.ship.buffs == nil {
		return
	}
	flags := make([]constant.BuffFlag, 0, len(w.ship.buffs))
	for _, e := range w.ship.buffs {
		flags = append(flags, e.Buff)
	}
	w.ship.buffs = nil
	w.send(&response.CancelSelfBuff{Buffs: flags})
}

func (w *World) wear(damage int) {
	if w.ship.buffs == nil {
		return
	}
	w.ship.hp = max(w.ship.hp-damage, 0)
	w.gauge()
	if w.ship.hp > 0 {
		return
	}
	w.alight()
	if data := w.levelData(uint32(constant.SkillBattleship)); data != nil {
		w.cool(uint32(constant.SkillBattleship), data)
	}
}

func (w *World) gauge() {
	w.send(&response.SkillCooldown{SkillID: shipGauge, RemainingSec: uint16((w.ship.hp + gaugeUnit - 1) / gaugeUnit)})
}
