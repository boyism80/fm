package response

import "github.com/boyism80/fm/stream"

type UnmarkUser struct {
	ID uint32
}

func (p *UnmarkUser) Opcode() uint16 {
	return 0x6D
}

func (p *UnmarkUser) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(1)
	writer.WriteU32(p.ID)
	writer.WriteBoolean(true)
	return nil
}

func (p *UnmarkUser) Deserialize(reader *stream.StreamReader) {
	reader.ReadU32()
	p.ID = reader.ReadU32()
	reader.ReadBool()
}
