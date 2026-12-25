package response

import "github.com/boyism80/fm/stream"

type ShowBack struct {
	Hidden   bool
	MapID    uint32
	Page     uint8
	Duration uint32
}

func (p *ShowBack) Opcode() uint16 {
	return 0x57
}

func (p *ShowBack) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Hidden)
	writer.WriteU32(p.MapID)
	writer.WriteU8(p.Page)
	writer.WriteU32(p.Duration)
	return nil
}

func (p *ShowBack) Deserialize(reader *stream.StreamReader) {
	p.Hidden = reader.ReadBool()
	p.MapID = reader.ReadU32()
	p.Page = reader.ReadU8()
	p.Duration = reader.ReadU32()
}
