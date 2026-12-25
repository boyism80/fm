package request

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
)

type GatherInventory struct {
	Tick          uint32
	InventoryType constant.InventoryType
}

func (*GatherInventory) Opcode() byte { return 0x34 }

func (p *GatherInventory) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.Tick)
	writer.WriteU8(uint8(p.InventoryType))
	return nil
}

func (p *GatherInventory) Deserialize(reader *stream.StreamReader) {
	p.Tick = reader.ReadU32()
	p.InventoryType = constant.InventoryType(reader.ReadU8())
}
