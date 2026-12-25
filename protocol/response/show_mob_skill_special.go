package response

import "github.com/boyism80/fm/stream"

type ShowMobSkillSpecial struct {
	OID   uint32
	Skill uint32
}

func (p *ShowMobSkillSpecial) Opcode() uint16 {
	return 0xB4
}

func (p *ShowMobSkillSpecial) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteU32(p.Skill)
	return nil
}

func (p *ShowMobSkillSpecial) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	p.Skill = reader.ReadU32()
}
