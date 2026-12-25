package dto

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type DamagePair struct {
	Damage  uint32
	Unknown bool
}

type AttackPair struct {
	OID         uint32
	DamagePairs []DamagePair
}

func (ap AttackPair) Landed() bool {
	for _, dp := range ap.DamagePairs {
		if dp.Damage > 0 {
			return true
		}
	}
	return false
}

type AttackHeader struct {
	FieldKey     uint8
	Targets      uint8
	Hits         uint8
	Skill        uint32
	Charge       uint32
	Flags        uint8
	Action       uint8
	Left         bool
	WeaponAttack uint8
	Display      uint8
	LastTick     uint32
}

type AttackPayload interface {
	ToAttackInfo() AttackInfo
}

type AttackInfo struct {
	AttackHeader
	Ranged   bool
	Slot     uint16
	CsStar   uint16
	Near     uint8
	Damages  []AttackPair
	MesoOIDs []uint32
	Position types.Vector2[int16]
	Muzzle   types.Vector2[int16]
}

func keyDownSkill(skill uint32) bool {
	switch constant.SkillID(skill) {
	case constant.SkillBigBang,
		constant.SkillBigBang2221001,
		constant.SkillBigBang2321001,
		constant.SkillPiercing,
		constant.SkillStormArrow,
		constant.SkillStormArrowCygnus,
		constant.SkillCorkscrewBlow,
		constant.SkillCorkscrewBlowCygnus,
		constant.SkillRapidFire,
		constant.SkillGrenade,
		constant.SkillPoisonBomb:
		return true
	}
	return false
}

func (header *AttackHeader) ReadAction(sr *stream.StreamReader) {
	code := sr.ReadU8()
	header.Action, header.Left = code&0x7F, code&0x80 != 0
}

func (header *AttackHeader) WriteAction(sw *stream.StreamWriter) {
	code := header.Action & 0x7F
	if header.Left {
		code |= 0x80
	}
	sw.WriteU8(code)
}

func (header *AttackHeader) deserialize(sr *stream.StreamReader) {
	header.FieldKey = sr.ReadU8()
	tbyte := sr.ReadU8()
	header.Targets = (tbyte >> 4) & 0xF
	header.Hits = tbyte & 0xF
	header.Skill = sr.ReadU32()

	header.Charge = 0
	if keyDownSkill(header.Skill) {
		header.Charge = sr.ReadU32()
	}

	header.Flags = sr.ReadU8()
	header.ReadAction(sr)
	header.WeaponAttack = sr.ReadU8()
	header.Display = sr.ReadU8()
	header.LastTick = sr.ReadU32()
}

func (header *AttackHeader) parseNormalDamages(sr *stream.StreamReader, skipBytes int) []AttackPair {
	damages := make([]AttackPair, 0, header.Targets)
	for range int(header.Targets) {
		oid := sr.ReadU32()
		sr.Skip(skipBytes)
		damagePairs := make([]DamagePair, 0, header.Hits)
		for range int(header.Hits) {
			damagePairs = append(damagePairs, DamagePair{Damage: sr.ReadU32(), Unknown: false})
		}
		damages = append(damages, AttackPair{OID: oid, DamagePairs: damagePairs})
	}
	return damages
}

func (header *AttackHeader) serialize(sw *stream.StreamWriter) {
	sw.WriteU8(header.FieldKey)
	sw.WriteU8((header.Targets << 4) | header.Hits)
	sw.WriteU32(header.Skill)

	if keyDownSkill(header.Skill) {
		sw.WriteU32(header.Charge)
	}

	sw.WriteU8(header.Flags)
	header.WriteAction(sw)
	sw.WriteU8(header.WeaponAttack)
	sw.WriteU8(header.Display)
	sw.WriteU32(header.LastTick)
}

func (header *AttackHeader) serializeNormalDamages(sw *stream.StreamWriter, damages []AttackPair) {
	for _, damage := range damages {
		sw.WriteU32(damage.OID)
		sw.Write(make([]byte, 14))
		for _, pair := range damage.DamagePairs {
			sw.WriteU32(pair.Damage)
		}
	}
}

func (a *AttackInfo) Serialize(sw *stream.StreamWriter) error {
	a.AttackHeader.serialize(sw)

	if a.Slot != 0 || a.CsStar != 0 || a.Near != 0 {
		sw.WriteU16(a.Slot)
		sw.WriteU16(a.CsStar)
		sw.WriteU8(a.Near)
	}

	a.AttackHeader.serializeNormalDamages(sw, a.Damages)

	if a.Position.X != 0 || a.Position.Y != 0 {
		sw.Write16(a.Position.X)
		sw.Write16(a.Position.Y)
	}

	return nil
}
