package response

import "github.com/boyism80/fm/stream"

type ShowSelfExpProtected struct {
	ItemID uint32
}

func (p *ShowSelfExpProtected) Opcode() uint16 {
	return 0x97
}

func (p *ShowSelfExpProtected) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(0x06)
	writer.WriteU8(0)
	writer.WriteU8(0)
	writer.WriteU8(0)
	writer.WriteU32(p.ItemID)
	return nil
}

func (p *ShowSelfExpProtected) Deserialize(reader *stream.StreamReader) {
	reader.Skip(4)
	p.ItemID = reader.ReadU32()
}
