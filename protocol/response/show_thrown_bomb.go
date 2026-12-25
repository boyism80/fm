package response

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type ShowThrownBomb struct {
	CharacterID uint32
	Position    types.Point[int32]
	Held        uint32
	SkillID     uint32
}

func (*ShowThrownBomb) Opcode() uint16 { return 0x95 }

func (p *ShowThrownBomb) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.CharacterID)
	writer.Write32(p.Position.X)
	writer.Write32(p.Position.Y)
	writer.WriteU32(p.Held)
	writer.WriteU32(p.SkillID)
	return nil
}

func (p *ShowThrownBomb) Deserialize(reader *stream.StreamReader) {
	p.CharacterID = reader.ReadU32()
	p.Position.X = reader.Read32()
	p.Position.Y = reader.Read32()
	p.Held = reader.ReadU32()
	p.SkillID = reader.ReadU32()
}
