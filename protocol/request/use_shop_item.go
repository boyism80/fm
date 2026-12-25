package request

import "github.com/boyism80/fm/stream"

type UseShopItem struct {
	Slot   int16
	ItemID uint32
}

func (*UseShopItem) Opcode() byte { return 0x5E }

func (p *UseShopItem) Serialize(writer *stream.StreamWriter) error {
	writer.Write16(p.Slot)
	writer.WriteU32(p.ItemID)
	return nil
}

func (p *UseShopItem) Deserialize(reader *stream.StreamReader) {
	p.Slot = reader.Read16()
	p.ItemID = reader.ReadU32()
}
