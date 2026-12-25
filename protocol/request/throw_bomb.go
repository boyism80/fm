package request

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type ThrowBomb struct {
	Position types.Point[int32]
	Held     uint32
	SkillID  uint32
}

func (*ThrowBomb) Opcode() byte { return 0x5C }

func (p *ThrowBomb) Serialize(writer *stream.StreamWriter) error {
	writer.Write32(p.Position.X)
	writer.Write32(p.Position.Y)
	writer.WriteU32(p.Held)
	writer.WriteU32(p.SkillID)
	return nil
}

func (p *ThrowBomb) Deserialize(reader *stream.StreamReader) {
	p.Position.X = reader.Read32()
	p.Position.Y = reader.Read32()
	p.Held = reader.ReadU32()
	p.SkillID = reader.ReadU32()
}
