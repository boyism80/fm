package response

import "github.com/boyism80/fm/stream"

type FamilyMemberOnline struct {
	Online bool
	Name   string
}

func (p *FamilyMemberOnline) Opcode() uint16 {
	return 0x51
}

func (p *FamilyMemberOnline) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Online)
	writer.WriteStr16(p.Name)
	return nil
}

func (p *FamilyMemberOnline) Deserialize(reader *stream.StreamReader) {
	p.Online = reader.ReadBool()
	p.Name = reader.ReadStr16()
}
