package response

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type ShowSummonEffect struct {
	Effect   uint8
	Position types.Point[int32]
}

func (p *ShowSummonEffect) Opcode() uint16 {
	return 0x5F
}

func (p *ShowSummonEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(EnvironmentChangeModeSummon))
	writer.WriteU8(p.Effect)
	writer.Write32(p.Position.X)
	writer.Write32(p.Position.Y)
	return nil
}

func (p *ShowSummonEffect) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
	p.Effect = reader.ReadU8()
	p.Position.X = reader.Read32()
	p.Position.Y = reader.Read32()
}
