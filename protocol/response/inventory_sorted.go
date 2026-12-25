package response

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
)

type InventorySorted struct {
	InventoryType constant.InventoryType
}

func (p *InventorySorted) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(1)
	writer.WriteU8(uint8(p.InventoryType))
	return nil
}

func (p *InventorySorted) Deserialize(reader *stream.StreamReader) {
}

func (p *InventorySorted) Opcode() uint16 {
	return 0x28
}
