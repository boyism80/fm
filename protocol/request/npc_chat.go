package request

import (
	"github.com/boyism80/fm/stream"
)

type NpcChat struct {
	OID    uint32
	Action string
}

func (*NpcChat) Opcode() byte { return 0x9F }

func (p *NpcChat) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteStr16(p.Action)
	return nil
}

func (p *NpcChat) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	p.Action = reader.ReadStr16()
}
