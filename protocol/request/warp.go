package request

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type Warp struct {
	FieldKey   uint8
	Target     uint32
	PortalName string
	Position   types.Vector2[int16]
	Wheel      bool
}

func (*Warp) Opcode() byte { return 0x15 }

func (p *Warp) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.FieldKey)
	writer.WriteU32(p.Target)
	writer.WriteStr16(p.PortalName)
	if p.PortalName != "" {
		writer.Write16(p.Position.X)
		writer.Write16(p.Position.Y)
	}
	writer.WriteU8(0)
	writer.WriteBoolean(p.Wheel)
	return nil
}

func (p *Warp) Deserialize(reader *stream.StreamReader) {
	p.FieldKey = reader.ReadU8()
	p.Target = reader.ReadU32()
	p.PortalName = reader.ReadStr16()
	if p.PortalName != "" {
		p.Position = types.Vector2[int16]{X: reader.Read16(), Y: reader.Read16()}
	}
	reader.Skip(1)
	p.Wheel = reader.ReadBool()
}
