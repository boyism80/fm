package dto

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type RangedAttackInfo struct {
	AttackHeader
	Slot       uint16
	CsStar     uint16
	Near       uint8
	SpiritItem uint32
	Damages    []AttackPair
	Position   types.Vector2[int16]
	Muzzle     types.Vector2[int16]
	SparkTick  uint32
}

func (a *RangedAttackInfo) Deserialize(sr *stream.StreamReader) {
	a.AttackHeader.deserialize(sr)
	a.Slot = sr.ReadU16()
	a.CsStar = sr.ReadU16()
	a.Near = sr.ReadU8()
	if a.spiritItem() {
		a.SpiritItem = sr.ReadU32()
	}
	a.Damages = a.AttackHeader.parseNormalDamages(sr, 14)
	a.Position = types.Vector2[int16]{X: sr.Read16(), Y: sr.Read16()}
	a.Muzzle = types.Vector2[int16]{X: sr.Read16(), Y: sr.Read16()}
	if constant.SkillID(a.Skill) == constant.SkillSpark {
		a.SparkTick = sr.ReadU32()
	}
}

func (a *RangedAttackInfo) Serialize(sw *stream.StreamWriter) error {
	a.AttackHeader.serialize(sw)
	sw.WriteU16(a.Slot)
	sw.WriteU16(a.CsStar)
	sw.WriteU8(a.Near)
	if a.spiritItem() {
		sw.WriteU32(a.SpiritItem)
	}
	a.AttackHeader.serializeNormalDamages(sw, a.Damages)
	sw.Write16(a.Position.X)
	sw.Write16(a.Position.Y)
	sw.Write16(a.Muzzle.X)
	sw.Write16(a.Muzzle.Y)
	if constant.SkillID(a.Skill) == constant.SkillSpark {
		sw.WriteU32(a.SparkTick)
	}
	return nil
}

// The flags of the states a shot goes out under, each set where the state is on (UserLocal_TryShootAttack 0x7A9F45):
// Soul Arrow, which lets a bow or crossbow shoot with no arrow (0x7AA018), Shadow Partner, which doubles the hits
// (0x7AA9F9), and Shadow Stars.
const (
	soulArrow     = 0x02
	shadowPartner = 0x08
	spiritClaw    = 0x40
)

func (a *RangedAttackInfo) MarkStates(arrow, partner bool) {
	if arrow {
		a.Flags |= soulArrow
	}
	if partner && constant.SkillID(a.Skill) != constant.SkillVampire {
		a.Flags |= shadowPartner
	}
}

func (a *RangedAttackInfo) spiritItem() bool {
	if a.Flags&spiritClaw == 0 {
		return false
	}
	switch constant.SkillID(a.Skill) {
	case constant.SkillShadowMeso, constant.SkillShowdown, constant.SkillShowdown4221003, constant.SkillBarrage, constant.SkillSoulBlade,
		constant.SkillStormSpike, constant.SkillVampire, constant.SkillSpark, constant.SkillSharkWave:
		return false
	}
	return true
}

func (a RangedAttackInfo) ToAttackInfo() AttackInfo {
	return AttackInfo{
		AttackHeader: a.AttackHeader,
		Ranged:       true,
		Slot:         a.Slot,
		CsStar:       a.CsStar,
		Near:         a.Near,
		Damages:      a.Damages,
		Position:     a.Position,
		Muzzle:       a.Muzzle,
	}
}
