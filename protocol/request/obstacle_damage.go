package request

import (
	"github.com/boyism80/fm/stream"
)

type ObstacleDamage struct {
	MobOID uint32
	Damage uint32
}

func (*ObstacleDamage) Opcode() byte { return 0x98 }

func (p *ObstacleDamage) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.MobOID)
	writer.WriteU32(p.Damage)
	return nil
}

func (p *ObstacleDamage) Deserialize(reader *stream.StreamReader) {
	p.MobOID = reader.ReadU32()
	p.Damage = reader.ReadU32()
}
