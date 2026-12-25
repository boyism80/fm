package sim

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/response"
)

var comboFinishers = map[uint32]int32{
	1111003: 0, 1111004: 0, 1111005: 0, 1111006: 0, 11111002: 0, 11111003: 0, 1121010: 10,
}

const fullEnergy = 10000

func (w *World) addOrb(skill uint32) {
	current, ok := w.me.Buff(constant.BuffFlagCombo)
	if !ok || skill == uint32(constant.SkillShout) || skill == uint32(constant.SkillDawnWarriorShout) {
		return
	}
	for _, pair := range [][2]constant.SkillID{
		{constant.SkillComboAttack, constant.SkillAdvancedCombo},
		{constant.SkillComboAttackCygnus, constant.SkillAdvancedComboCygnus},
	} {
		combo := w.levelData(uint32(pair[0]))
		if combo == nil {
			continue
		}
		effect, advanced := combo, w.levelData(uint32(pair[1]))
		if advanced != nil {
			effect = advanced
		}
		most := int32(effect.X) + 1
		if current >= most {
			return
		}
		orbs := current + 1
		if advanced != nil && effect.Prop > 0 && w.rng.IntN(100) < effect.Prop && orbs < most {
			orbs++
		}
		w.setBuffValue(constant.BuffFlagCombo, min(orbs, most))
		return
	}
}

func (w *World) addEnergy(hits int) {
	energy, _ := w.me.Buff(constant.BuffFlagEnergyCharge)
	if energy >= fullEnergy {
		return
	}
	for _, skill := range []constant.SkillID{constant.SkillEnergyCharge, constant.SkillEnergyChargeCygnus} {
		data := w.levelData(uint32(skill))
		if data == nil {
			continue
		}
		charge := &response.UpdateSelfBuff{BuffID: int32(skill), Buffs: []dto.BuffEntry{{Buff: constant.BuffFlagEnergyCharge, Value: min(energy+int32(data.X*hits), fullEnergy)}}}
		if charge.Buffs[0].Value == fullEnergy {
			charge.Duration = data.Time
			w.At(w.now.Add(data.Time), func() {
				w.send(&response.CancelSelfBuff{Buffs: []constant.BuffFlag{constant.BuffFlagEnergyCharge}})
			})
		}
		w.send(charge)
		return
	}
}

func (w *World) spendOrbs(n int32) {
	current, ok := w.me.Buff(constant.BuffFlagCombo)
	if !ok || current <= 1 {
		return
	}
	if n == 0 {
		n = current - 1
	}
	w.setBuffValue(constant.BuffFlagCombo, max(current-n, 1))
}

func sanctuary(m *mob) uint64 {
	if m.model.Boss {
		return 5000000
	}
	return uint64(max(m.hp, 1) - 1)
}

func (w *World) releaseCharge(damaged int) {
	keep := 0
	if advanced := w.levelData(uint32(constant.SkillAdvancedCharge)); advanced != nil {
		keep = advanced.X
	}
	for range damaged {
		if w.rng.IntN(100) < keep {
			continue
		}
		for skill := range w.castAt {
			buff, _ := w.buffOf(skill)
			for _, e := range buff.entries {
				if e.Buff == constant.BuffFlagWkCharge {
					w.cancel(skill)
					return
				}
			}
		}
		return
	}
}

func (w *World) eatMP(damaged []*mob) {
	var eater *wz.SkillLevelData
	for _, id := range []constant.SkillID{constant.SkillMpEater, constant.SkillMpEater2200000, constant.SkillMpEater2300000} {
		if data := w.levelData(uint32(id)); data != nil {
			eater = data
			break
		}
	}
	if eater == nil || eater.Prop <= 0 || eater.X <= 0 {
		return
	}
	var total uint32
	for _, m := range damaged {
		if m.model.Boss || m.mp == 0 || w.rng.IntN(100) >= eater.Prop {
			continue
		}
		absorb := min(uint32(max(0, m.model.MaxMP))*uint32(eater.X)/100, m.mp)
		m.mp -= absorb
		total += absorb
	}
	if total > 0 {
		w.stats(map[constant.Stat]int32{constant.StatMP: min(int32(w.me.MP)+int32(total), int32(w.me.MaxMP))}, false)
	}
}

func (w *World) setBuffValue(flag constant.BuffFlag, value int32) {
	for skill, at := range w.castAt {
		buff, ok := w.buffOf(skill)
		if !ok {
			continue
		}
		for _, e := range buff.entries {
			if e.Buff != flag {
				continue
			}
			w.send(&response.UpdateSelfBuff{BuffID: int32(skill), Duration: at.Add(buff.duration).Sub(w.now), Buffs: []dto.BuffEntry{{Buff: flag, Value: value}}})
			return
		}
	}
}
