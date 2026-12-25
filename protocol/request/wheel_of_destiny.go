package request

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type WheelOfDestiny struct {
	ItemID   uint32
	Position types.Point[int32]
}

func (*WheelOfDestiny) Opcode() byte { return 0x24 }

func (p *WheelOfDestiny) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.ItemID)
	writer.Write32(p.Position.X)
	writer.Write32(p.Position.Y)
	return nil
}

func (p *WheelOfDestiny) Deserialize(reader *stream.StreamReader) {
	p.ItemID = reader.ReadU32()
	p.Position.X = reader.Read32()
	p.Position.Y = reader.Read32()
}
