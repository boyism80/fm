package response

import "github.com/boyism80/fm/stream"

type ReleaseMob struct {
	OID uint32
}

func (p *ReleaseMob) Opcode() uint16 {
	return 0xB1
}

func (p *ReleaseMob) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteBoolean(true)
	return nil
}

func (p *ReleaseMob) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	reader.Skip(1)
}
