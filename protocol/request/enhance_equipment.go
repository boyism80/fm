package request

import (
	"github.com/boyism80/fm/stream"
)

type EnhanceEquipment struct {
	Tick            uint32
	ScrollSlot      int16
	TargetSlot      int16
	LegendarySpirit bool
}

func (*EnhanceEquipment) Opcode() byte { return 0x45 }

func (p *EnhanceEquipment) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.Tick)
	writer.Write16(p.ScrollSlot)
	writer.Write16(p.TargetSlot)
	writer.WriteBoolean(p.LegendarySpirit)
	return nil
}

func (p *EnhanceEquipment) Deserialize(reader *stream.StreamReader) {
	p.Tick = reader.ReadU32()
	p.ScrollSlot = reader.Read16()
	p.TargetSlot = reader.Read16()
	p.LegendarySpirit = reader.ReadBool()
}
