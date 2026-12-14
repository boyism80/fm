package dto

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type RangedAttackInfo struct {
	AttackHeader
	Slot   uint16
	CsStar uint16
	AOE    uint8
	// SpiritItem is the star Shadow Stars throws, which the client names when the shot throws one (spiritItem).
	SpiritItem uint32
	Damages    []AttackPair
	Position   types.Vector2[int16]
}

func (a *RangedAttackInfo) Deserialize(sr *stream.StreamReader) {
	a.AttackHeader.deserialize(sr)
	a.Slot = sr.ReadU16()
	a.CsStar = sr.ReadU16()
	a.AOE = sr.ReadU8()
	if a.spiritItem() {
		a.SpiritItem = sr.ReadU32()
	}
	a.Damages = a.AttackHeader.parseNormalDamages(sr, 14)
	a.Position = types.Vector2[int16]{X: sr.Read16(), Y: sr.Read16()}
}

func (a *RangedAttackInfo) Serialize(sw *stream.StreamWriter) error {
	a.AttackHeader.serialize(sw)
	sw.WriteU16(a.Slot)
	sw.WriteU16(a.CsStar)
	sw.WriteU8(a.AOE)
	if a.spiritItem() {
		sw.WriteU32(a.SpiritItem)
	}
	a.AttackHeader.serializeNormalDamages(sw, a.Damages)
	sw.Write16(a.Position.X)
	sw.Write16(a.Position.Y)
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

// MarkStates sets the flags of the states the shot goes out under as the client does: Shadow Partner on every shot
// but Vampire's.
func (a *RangedAttackInfo) MarkStates(arrow, partner bool) {
	if arrow {
		a.Flags |= soulArrow
	}
	if partner && constant.SkillID(a.Skill) != constant.SkillVampire {
		a.Flags |= shadowPartner
	}
}

// spiritItem reports whether the client names the star of Shadow Stars: under it, for every shot but those that throw
// none (UserLocal_TryShootAttack 0x7AB767, 0x63B0F6).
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
		AOE:          a.AOE,
		Damages:      a.Damages,
		Position:     a.Position,
	}
}
