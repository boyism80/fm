package response

import "github.com/boyism80/fm/stream"

type FamilyReputation struct {
	Amount int32
	Name   string
}

func (p *FamilyReputation) Opcode() uint16 {
	return 0x50
}

func (p *FamilyReputation) Serialize(writer *stream.StreamWriter) error {
	writer.Write32(p.Amount)
	writer.WriteStr16(p.Name)
	return nil
}

func (p *FamilyReputation) Deserialize(reader *stream.StreamReader) {
	p.Amount = reader.Read32()
	p.Name = reader.ReadStr16()
}
