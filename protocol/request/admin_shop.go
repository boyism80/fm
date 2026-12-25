package request

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type AdminShop struct {
	Action  constant.AdminShopAction
	NpcID   uint32
	GoodsID uint32
	Count   uint16
	Slot    uint16
	ItemID  uint32
}

func (*AdminShop) Opcode() byte {
	return 0x33
}

func (p *AdminShop) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Action))
	switch p.Action {
	case constant.AdminShopActionReopen:
		writer.WriteU32(p.NpcID)
	case constant.AdminShopActionTrade:
		writer.WriteU32(p.GoodsID)
		writer.WriteU16(p.Count)
		writer.WriteU16(p.Slot)
	case constant.AdminShopActionWish:
		writer.WriteU32(p.ItemID)
	}
	return nil
}

func (p *AdminShop) Deserialize(reader *stream.StreamReader) {
	p.Action = constant.AdminShopAction(reader.ReadU8())
	switch p.Action {
	case constant.AdminShopActionReopen:
		p.NpcID = reader.ReadU32()
	case constant.AdminShopActionTrade:
		p.GoodsID = reader.ReadU32()
		p.Count = reader.ReadU16()
		p.Slot = reader.ReadU16()
	case constant.AdminShopActionWish:
		p.ItemID = reader.ReadU32()
	}
}
