package response

import "github.com/boyism80/fm/stream"

type NpcTalkPeriod struct {
	NpcID  uint32
	Script string
	From   uint32
	To     uint32
}

func (p *NpcTalkPeriod) Opcode() uint16 {
	return 0xC1
}

func (p *NpcTalkPeriod) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(1)
	writer.WriteU32(p.NpcID)
	writer.WriteStr16(p.Script)
	writer.WriteU32(p.From)
	writer.WriteU32(p.To)
	return nil
}

func (p *NpcTalkPeriod) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
	p.NpcID = reader.ReadU32()
	p.Script = reader.ReadStr16()
	p.From = reader.ReadU32()
	p.To = reader.ReadU32()
}
