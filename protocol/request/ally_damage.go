package request

import (
	"github.com/boyism80/fm/stream"
)

type AllyDamage struct {
	FromOID     uint32
	CharacterID uint32
	ToOID       uint32
}

func (*AllyDamage) Opcode() byte { return 0x99 }

func (p *AllyDamage) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.FromOID)
	writer.WriteU32(p.CharacterID)
	writer.WriteU32(p.ToOID)
	return nil
}

func (p *AllyDamage) Deserialize(reader *stream.StreamReader) {
	p.FromOID = reader.ReadU32()
	p.CharacterID = reader.ReadU32()
	p.ToOID = reader.ReadU32()
}
