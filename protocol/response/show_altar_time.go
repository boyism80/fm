package response

import "github.com/boyism80/fm/stream"

type ShowAltarTime struct {
	Summoned bool
	Minutes  uint32
}

func (p *ShowAltarTime) Opcode() uint16 {
	return 0xE4
}

func (p *ShowAltarTime) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Summoned)
	writer.WriteU32(p.Minutes)
	return nil
}

func (p *ShowAltarTime) Deserialize(reader *stream.StreamReader) {
	p.Summoned = reader.ReadBool()
	p.Minutes = reader.ReadU32()
}
