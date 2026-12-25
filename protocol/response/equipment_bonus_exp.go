package response

import (
	"github.com/boyism80/fm/stream"
)

// The client looks the part up among the cash equipment and shows nothing when the item there has no bonus exp table.
type EquipmentBonusExp struct {
	Part    uint32
	Hours   uint32
	Percent uint32
}

func (p *EquipmentBonusExp) Opcode() uint16 {
	return 0x48
}

func (p *EquipmentBonusExp) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.Part)
	writer.WriteU32(p.Hours)
	writer.WriteU32(p.Percent)
	return nil
}

func (p *EquipmentBonusExp) Deserialize(reader *stream.StreamReader) {
	p.Part = reader.ReadU32()
	p.Hours = reader.ReadU32()
	p.Percent = reader.ReadU32()
}
