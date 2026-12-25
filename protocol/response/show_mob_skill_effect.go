package response

import "github.com/boyism80/fm/stream"

type ShowMobSkillEffect struct {
	OID   uint32
	Skill uint32
	Delay uint16
}

func (p *ShowMobSkillEffect) Opcode() uint16 {
	return 0xB2
}

func (p *ShowMobSkillEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteU32(p.Skill)
	writer.WriteU16(p.Delay)
	return nil
}

func (p *ShowMobSkillEffect) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	p.Skill = reader.ReadU32()
	p.Delay = reader.ReadU16()
}
