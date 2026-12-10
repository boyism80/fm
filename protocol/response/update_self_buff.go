package response

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/stream"
)

type UpdateSelfBuff struct {
	BuffID   int32
	Duration time.Duration
	Buffs    []dto.BuffEntry
}

func (p *UpdateSelfBuff) Opcode() uint16 { return 0x15 }

func (p *UpdateSelfBuff) Serialize(writer *stream.StreamWriter) error {
	if p.Buffs == nil {
		p.Buffs = []dto.BuffEntry{}
	}
	buffs := make([]dto.BuffEntry, len(p.Buffs))
	copy(buffs, p.Buffs)
	SortBuffEntries(buffs)
	buffFlags := make([]constant.BuffFlag, len(buffs))
	for i := range buffs {
		buffFlags[i] = buffs[i].Buff
	}
	WriteBuffs(writer, buffFlags)

	sec := p.Duration / time.Second
	var durSec uint16
	if sec > 65535 {
		durSec = 65535
	} else if sec <= 0 && p.Duration > 0 {
		durSec = 1
	} else {
		durSec = uint16(sec)
	}

	switch constant.SkillID(uint32(p.BuffID)) {
	case constant.SkillEnergyCharge, constant.SkillEnergyChargeCygnus:
		energy := int32(0)
		for _, buff := range buffs {
			if buff.Buff == constant.BuffFlagEnergyCharge {
				energy = buff.Value
				break
			}
		}
		energy = max(int32(0), min(energy, int32(10000)))
		writer.WriteU16(0)
		writer.Write32(energy)
		writer.Write64(0)
		writer.WriteU8(0)
		if energy >= 10000 {
			writer.Write32(int32(durSec))
		} else {
			writer.Write32(0)
		}
		return nil
	case constant.SkillDash, constant.SkillDashCygnus:
		writer.WriteU16(0)
		sid := int64(p.BuffID)
		for _, buff := range buffs {
			writer.Write32(buff.Value)
			writer.Write64(sid)
			writer.Write(make([]byte, 1))
			writer.WriteU16(durSec)
		}
		writer.WriteU16(0)
		writer.WriteU16(0)
		return nil
	case constant.SkillWindBooster, constant.SkillWindBoosterCygnus, constant.SkillTimeLeap:
		writer.WriteU16(0)
		sid := int64(p.BuffID)
		for _, buff := range buffs {
			writer.Write32(buff.Value)
			writer.Write64(sid)
			writer.Write(make([]byte, 6))
			writer.WriteU16(durSec)
		}

		writer.WriteU16(0)
		writer.WriteU16(0)
		return nil
	default:
		for _, buff := range buffs {
			writer.WriteU16(uint16(buff.Value))
			writer.Write32(p.BuffID)
			writer.Write32(int32(p.Duration.Milliseconds()))
		}
		writer.WriteU16(0)
		writer.WriteU16(0)
		writer.Write32(0)
		writer.WriteU8(0)
		return nil
	}
}

// Deserialize reads each layout by its flag. The energy charge names no skill, so it leaves BuffID 0, and no flag tells
// a Time Leap.
func (p *UpdateSelfBuff) Deserialize(reader *stream.StreamReader) {
	var flags []constant.BuffFlag
	for i := 0; i < constant.MaxBuffFlag; i++ {
		mask := uint32(reader.Read32())
		for bit := uint32(1); bit != 0; bit <<= 1 {
			if mask&bit != 0 {
				flags = append(flags, constant.BuffFlag{Mask: bit, Position: i + 1})
			}
		}
	}
	for i, flag := range flags {
		// The bytes between the skill and the seconds of a buff the client keeps as a two-state stat.
		var gap int
		switch flag {
		case constant.BuffFlagEnergyCharge:
			reader.ReadU16()
			p.Buffs = append(p.Buffs, dto.BuffEntry{Buff: flag, Value: reader.Read32()})
			reader.Skip(9)
			p.Duration = time.Duration(reader.Read32()) * time.Second
			return
		case constant.BuffFlagDashSpeed, constant.BuffFlagDashJump:
			gap = 1
		case constant.BuffFlagWindBooster:
			gap = 6
		}
		if gap > 0 {
			if i == 0 {
				reader.ReadU16()
			}
			p.Buffs = append(p.Buffs, dto.BuffEntry{Buff: flag, Value: reader.Read32()})
			p.BuffID = int32(reader.Read64())
			reader.Skip(gap)
			p.Duration = time.Duration(reader.ReadU16()) * time.Second
			continue
		}
		if reader.Remaining() < 10 {
			return
		}
		value := reader.Read16()
		p.BuffID = reader.Read32()
		p.Duration = time.Duration(reader.Read32()) * time.Millisecond
		p.Buffs = append(p.Buffs, dto.BuffEntry{Buff: flag, Value: int32(value)})
	}
}
