package response

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type ShowWheelOfDestiny struct {
	CharacterID uint32
	ItemID      uint32
	Position    types.Point[int32]
}

func (*ShowWheelOfDestiny) Opcode() uint16 { return 0x8C }

func (p *ShowWheelOfDestiny) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.CharacterID)
	writer.WriteU32(p.ItemID)
	writer.Write32(p.Position.X)
	writer.Write32(p.Position.Y)
	return nil
}

func (p *ShowWheelOfDestiny) Deserialize(reader *stream.StreamReader) {
	p.CharacterID = reader.ReadU32()
	p.ItemID = reader.ReadU32()
	p.Position.X = reader.Read32()
	p.Position.Y = reader.Read32()
}
