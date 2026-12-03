package request

import "github.com/boyism80/fm/stream"

// ShipObject asks the state of the ship a ship field shows; the client sends it as the field starts (0x50B83B).
type ShipObject struct {
	MapID uint32
	Kind  uint8
}

func (*ShipObject) Opcode() byte {
	return 0xB3
}

func (p *ShipObject) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.MapID)
	writer.WriteU8(p.Kind)
	return nil
}

func (p *ShipObject) Deserialize(reader *stream.StreamReader) {
	p.MapID = reader.ReadU32()
	p.Kind = reader.ReadU8()
}
