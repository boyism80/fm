package request

import (
	"fmt"

	"github.com/boyism80/fm/stream"
)

const (
	skillIDBeholderHealing uint32 = 1320008
	skillIDBeholderBuff    uint32 = 1320009
)

// SummonSkill is a Beholder's heal or buff. The client sends the summon's action with its facing in the top bit:
// 6 for the heal, the buff's index plus 7 for a buff (Summon_TryBeholderHeal 0x669035, Summon_TryBeholderBuff
// 0x66921A).
type SummonSkill struct {
	SummonOID       uint32
	SubSkillID      uint32
	Action          uint8
	BuffEffectIndex uint8
}

func (*SummonSkill) Opcode() byte { return 0x8F }

func (m *SummonSkill) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(m.SummonOID)
	writer.WriteU32(m.SubSkillID)
	writer.WriteU8(m.Action)
	if m.SubSkillID == skillIDBeholderBuff {
		writer.WriteU8(m.BuffEffectIndex)
	}
	return nil
}

func (m *SummonSkill) Deserialize(reader *stream.StreamReader) {
	m.SummonOID = reader.ReadU32()
	m.SubSkillID = reader.ReadU32()
	switch m.SubSkillID {
	case skillIDBeholderBuff:
		if reader.Remaining() < 2 {
			panic("summon_skill: beholder buff expects 2 bytes after sub_skill_id")
		}
		m.Action = reader.ReadU8()
		m.BuffEffectIndex = reader.ReadU8()
		if reader.Remaining() != 0 {
			panic(fmt.Errorf("summon_skill: %d trailing bytes after beholder buff payload", reader.Remaining()))
		}
	case skillIDBeholderHealing:
		if reader.Remaining() == 1 {
			m.Action = reader.ReadU8()
		}
		if reader.Remaining() != 0 {
			panic(fmt.Errorf("summon_skill: %d trailing bytes after beholder healing sub_skill_id", reader.Remaining()))
		}
	default:
		if reader.Remaining() != 0 {
			panic(fmt.Errorf("summon_skill: %d trailing bytes after unknown sub_skill_id", reader.Remaining()))
		}
	}
}
