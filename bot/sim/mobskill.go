package sim

import (
	"fmt"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

const mobSkillCastWindow = 5 * time.Second

var mobSkillBuffs = map[uint32]constant.MobBuffFlag{
	100: constant.MobBuffWeaponAttackUp, 110: constant.MobBuffWeaponAttackUp,
	101: constant.MobBuffMagicAttackUp, 111: constant.MobBuffMagicAttackUp,
	102: constant.MobBuffWeaponDefenseUp, 112: constant.MobBuffWeaponDefenseUp,
	103: constant.MobBuffMagicDefenseUp, 113: constant.MobBuffMagicDefenseUp,
}

var mobSkillDebuffs = map[uint32]constant.DebuffFlag{
	120: constant.DebuffFlagSeal, 121: constant.DebuffFlagDarkness, 122: constant.DebuffFlagWeaken,
	123: constant.DebuffFlagStun, 124: constant.DebuffFlagCurse, 125: constant.DebuffFlagPoison,
	126: constant.DebuffFlagSlow, 128: constant.DebuffFlagSeduce,
}

const mobSkillBanish uint32 = 129

type mobSkill struct {
	data     *wz.MobSkillLevelData
	lastUsed time.Time
}

type mobBuff struct {
	x      int16
	reason uint32
	gen    int
	stack  int
}

func (w *World) mobSkills(model *wz.Mob) []*mobSkill {
	var skills []*mobSkill
	for _, slot := range model.Skills {
		_, buff := mobSkillBuffs[slot.SkillID]
		_, debuff := mobSkillDebuffs[slot.SkillID]
		if !buff && !debuff && (slot.SkillID != mobSkillBanish || model.Banish == nil) {
			w.unanswered[fmt.Sprintf("mob skill %d", slot.SkillID)]++
			continue
		}
		if data := w.wz.MobSkills[slot.SkillID][slot.Level]; data != nil {
			skills = append(skills, &mobSkill{data: data})
		}
	}
	return skills
}

func (f *field) chooseSkill(m *mob) *mobSkill {
	now := f.w.now
	for _, s := range m.skills {
		if !s.lastUsed.IsZero() && (s.data.SummonOnce || now.Sub(s.lastUsed) < time.Duration(s.data.CooltimeMs)*time.Millisecond) {
			continue
		}
		if int(uint64(m.hp)*100/uint64(max(1, m.model.MaxHP))) > s.data.HpPercent {
			continue
		}
		if s.data.Limit > 0 && len(f.mobs) >= int(s.data.Limit) {
			continue
		}
		if flag, ok := mobSkillBuffs[s.data.SkillID]; ok && m.buffs[flag] != nil {
			continue
		}
		s.lastUsed = now
		m.pending, m.pendingAt = s, now
		return s
	}
	return nil
}

func (f *field) castSkill(m *mob, skillID uint32, level uint8, delay time.Duration) {
	s := m.pending
	if s == nil || s.data.SkillID != skillID || s.data.Level != level || f.w.now.Sub(m.pendingAt) > mobSkillCastWindow {
		return
	}
	m.pending = nil
	f.w.At(f.w.now.Add(delay), func() {
		if _, alive := f.mobs[m.oid]; !alive {
			return
		}
		area, hasArea := s.data.Area(int32(m.pos.X), int32(m.pos.Y), m.stance%2 != 0)
		d := time.Duration(s.data.DurationMs) * time.Millisecond
		if flag, ok := mobSkillBuffs[skillID]; ok {
			for _, oid := range f.mobOIDs() {
				target := f.mobs[oid]
				if target == m || (hasArea && area.ContainsPoint(types.Point[int32]{X: int32(target.pos.X), Y: int32(target.pos.Y)})) {
					f.buffMob(target, flag, int16(s.data.X), skillID|uint32(level)<<16, d)
				}
			}
		} else if pos, ok := f.w.me.Position(f.w.wz); f.w.here == f && ok && (!hasArea || area.ContainsPoint(types.Point[int32]{X: int32(pos.X), Y: int32(pos.Y)})) {
			if flag, ok := mobSkillDebuffs[skillID]; ok && d > 0 {
				f.w.debuff(flag, d, int16(max(s.data.X, 1)), uint16(skillID), uint16(level))
			} else if skillID == mobSkillBanish {
				f.w.banish(m.model.Banish)
			}
		}
		if s.data.MpCon > 0 {
			m.mp = max(m.mp-min(m.mp, uint32(s.data.MpCon)), min(uint32(max(0, m.model.MaxMP)), 500))
		}
	})
}

func (f *field) buffMob(m *mob, flag constant.MobBuffFlag, x int16, reason uint32, d time.Duration) {
	if m.buffs == nil {
		m.buffs = make(map[constant.MobBuffFlag]*mobBuff)
	}
	gen := 1
	if old, ok := m.buffs[flag]; ok {
		gen = old.gen + 1
	}
	m.buffs[flag] = &mobBuff{x: x, reason: reason, gen: gen}
	if f.w.here == f {
		f.w.send(&response.ApplyMobBuff{OID: m.oid, Status: int32(flag), X: x, Reason: reason, BuffTime: int16(min(d/time.Second, 32767)), StatusSize: 1})
	}
	f.w.At(f.w.now.Add(d), func() {
		if b, ok := m.buffs[flag]; !ok || b.gen != gen {
			return
		}
		delete(m.buffs, flag)
		if _, alive := f.mobs[m.oid]; alive && f.w.here == f {
			f.w.send(&response.CancelMobBuff{OID: m.oid, Status: int32(flag), Size: 1})
		}
	})
}

func (w *World) debuff(flag constant.DebuffFlag, d time.Duration, x int16, skillID, level uint16) {
	if _, ok := w.debuffs[flag]; ok {
		return
	}
	if _, shielded := w.me.Buff(constant.BuffFlagHolyShield); shielded && flag != constant.DebuffFlagSeduce && flag != constant.DebuffFlagStun {
		return
	}
	w.debuffs[flag] = struct{}{}
	w.send(&response.GiveSelfDebuff{Debuff: flag, X: x, SkillID: skillID, SkillLevel: level, DurationMs: int32(d.Milliseconds())})
	if flag == constant.DebuffFlagPoison {
		w.stats(map[constant.Stat]int32{constant.StatHP: max(int32(w.me.HP)-int32(x), 0)}, false)
	}
	w.At(w.now.Add(d), func() {
		if _, ok := w.debuffs[flag]; !ok {
			return
		}
		delete(w.debuffs, flag)
		w.send(&response.RemoveSelfDebuff{Diseases: []constant.DebuffFlag{flag}})
	})
}

func (w *World) banish(b *wz.MobBanish) {
	to := w.wz.Maps[uint32(b.MapID)]
	if to == nil {
		return
	}
	var spawn uint8
	for id, p := range to.Portals {
		if p.Name == b.Portal {
			spawn = id
			break
		}
	}
	w.warp(uint32(b.MapID), spawn)
}
