package response

import (
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type MoveMob struct {
	IsAggroed   bool
	CenterSplit int8
	SkillID     uint8
	SkillLevel  uint8
	SkillDelay  uint16
	OID         uint32
	StartPoint  types.Vector2[int16]
	Movements   []dto.MoveFragment
}

func (p *MoveMob) Opcode() uint16 {
	return 0xAC
}

func (p *MoveMob) Aim() uint32 {
	return uint32(p.SkillID) | uint32(p.SkillLevel)<<8 | uint32(p.SkillDelay)<<16
}

func (p *MoveMob) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteBoolean(p.IsAggroed)
	writer.Write8(p.CenterSplit)
	writer.WriteU8(p.SkillID)
	writer.WriteU8(p.SkillLevel)
	writer.WriteU16(p.SkillDelay)
	writer.Write16(p.StartPoint.X)
	writer.Write16(p.StartPoint.Y)
	writer.WriteU8(uint8(len(p.Movements)))
	for _, move := range p.Movements {
		move.Serialize(writer)
	}
	return nil
}

func (p *MoveMob) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	p.IsAggroed = reader.ReadBool()
	p.CenterSplit = reader.Read8()
	p.SkillID = reader.ReadU8()
	p.SkillLevel = reader.ReadU8()
	p.SkillDelay = reader.ReadU16()
	p.StartPoint.X = reader.Read16()
	p.StartPoint.Y = reader.Read16()
	p.Movements = dto.ReadMovements(reader)
}
