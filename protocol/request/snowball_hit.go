package request

import "github.com/boyism80/fm/stream"

type SnowballHit struct {
	Target uint8
	Damage int16
	Delay  int16
}

func (*SnowballHit) Opcode() byte {
	return 0xAA
}

func (p *SnowballHit) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Target)
	writer.Write16(p.Damage)
	writer.Write16(p.Delay)
	return nil
}

func (p *SnowballHit) Deserialize(reader *stream.StreamReader) {
	p.Target = reader.ReadU8()
	p.Damage = reader.Read16()
	p.Delay = reader.Read16()
}
