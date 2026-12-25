package response

import "github.com/boyism80/fm/stream"

// AdminShopGoods with a negative price is bought from the player instead of sold.
type AdminShopGoods struct {
	ID     uint32
	ItemID uint32
	Price  int32
	Closed bool
	Count  uint16
}

type OpenAdminShop struct {
	NpcID    uint32
	Goods    []AdminShopGoods
	AsksWish bool
}

func (p *OpenAdminShop) Opcode() uint16 {
	return 0xE9
}

func (p *OpenAdminShop) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.NpcID)
	writer.WriteU16(uint16(len(p.Goods)))
	if len(p.Goods) == 0 {
		return nil
	}
	for _, goods := range p.Goods {
		writer.WriteU32(goods.ID)
		writer.WriteU32(goods.ItemID)
		writer.Write32(goods.Price)
		writer.WriteBoolean(goods.Closed)
		writer.WriteU16(goods.Count)
	}
	writer.WriteBoolean(p.AsksWish)
	return nil
}

func (p *OpenAdminShop) Deserialize(reader *stream.StreamReader) {
	p.NpcID = reader.ReadU32()
	p.Goods = make([]AdminShopGoods, reader.ReadU16())
	if len(p.Goods) == 0 {
		return
	}
	for i := range p.Goods {
		p.Goods[i] = AdminShopGoods{
			ID:     reader.ReadU32(),
			ItemID: reader.ReadU32(),
			Price:  reader.Read32(),
			Closed: reader.ReadBool(),
			Count:  reader.ReadU16(),
		}
	}
	p.AsksWish = reader.ReadBool()
}
