package response

import "github.com/boyism80/fm/stream"

type ShowNpc struct {
	OID     uint32
	Visible bool
}

func (p *ShowNpc) Opcode() uint16 {
	return 0xBF
}

func (p *ShowNpc) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteBoolean(p.Visible)
	return nil
}

func (p *ShowNpc) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	p.Visible = reader.ReadBool()
}
