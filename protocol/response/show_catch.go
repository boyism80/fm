package response

import (
	"github.com/boyism80/fm/stream"
)

type ShowCatch struct {
	MobOID  uint32
	ItemID  uint32
	Success bool
}

func (*ShowCatch) Opcode() uint16 { return 0xB8 }

func (p *ShowCatch) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.MobOID)
	writer.WriteU32(p.ItemID)
	writer.WriteBoolean(p.Success)
	return nil
}

func (p *ShowCatch) Deserialize(reader *stream.StreamReader) {
	p.MobOID = reader.ReadU32()
	p.ItemID = reader.ReadU32()
	p.Success = reader.ReadBool()
}
