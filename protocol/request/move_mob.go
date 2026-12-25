package request

import (
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/stream"
)

type MoveMob struct {
	OID            uint32
	MovementId     uint16
	ActiveSkill    bool
	ControlStopped bool
	CenterSplit    int8
	SkillId        uint8
	SkillLevel     uint8
	SkillDelay     uint16
	Movements      []dto.MoveFragment
}

func (*MoveMob) Opcode() byte { return 0x95 }

func (m *MoveMob) Action() int {
	if m.CenterSplit < 0 {
		return -1
	}
	return int(m.CenterSplit >> 1)
}

func (m *MoveMob) SetAim(aim uint32) {
	m.SkillId, m.SkillLevel, m.SkillDelay = uint8(aim), uint8(aim>>8), uint16(aim>>16)
}

func (m *MoveMob) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(m.OID)
	writer.WriteU16(m.MovementId)
	flag := uint8(0)
	if m.ActiveSkill {
		flag |= 0x1
	}
	if m.ControlStopped {
		flag |= 0x10
	}
	writer.WriteU8(flag)
	writer.Write8(m.CenterSplit)
	writer.WriteU8(m.SkillId)
	writer.WriteU8(m.SkillLevel)
	writer.WriteU16(m.SkillDelay)
	writer.Write(make([]byte, 9))
	writer.WriteU8(uint8(len(m.Movements)))
	for _, move := range m.Movements {
		move.Serialize(writer)
	}
	writer.Write(make([]byte, 9))
	return nil
}

func (m *MoveMob) Deserialize(reader *stream.StreamReader) {
	m.OID = reader.ReadU32()
	m.MovementId = reader.ReadU16()
	flag := reader.ReadU8()
	m.ActiveSkill = flag&0xF != 0
	m.ControlStopped = flag&0xF0 != 0
	m.CenterSplit = reader.Read8()
	m.SkillId = reader.ReadU8()
	m.SkillLevel = reader.ReadU8()
	m.SkillDelay = reader.ReadU16()
	reader.Skip(9)
	m.Movements = dto.ReadMovements(reader)
	reader.Skip(9)
}
