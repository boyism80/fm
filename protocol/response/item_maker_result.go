package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type ItemMakerItem struct {
	ItemID uint32
	Count  uint32
}

// ItemMakerResult tells how an item maker request ended. Item is what was made, the crystal, or the equipment taken
// apart. Items are what a make cost, the one item a crystal cost, or what taking apart gave.
type ItemMakerResult struct {
	Result   constant.ItemMakerResult
	Type     constant.ItemMakerType
	Item     ItemMakerItem
	Items    []ItemMakerItem
	Gems     []uint32
	Catalyst uint32
	Meso     uint32
}

func (*ItemMakerResult) Opcode() uint16 { return 0xA2 }

func (p *ItemMakerResult) hasDetail() bool {
	return p.Result == constant.ItemMakerResultSuccess || p.Result == constant.ItemMakerResultDestroyed
}

func (p *ItemMakerResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(uint32(p.Result))
	if !p.hasDetail() {
		return nil
	}
	writer.WriteU32(uint32(p.Type))
	switch p.Type {
	case constant.ItemMakerTypeMake, constant.ItemMakerTypeMakeGem:
		destroyed := p.Result == constant.ItemMakerResultDestroyed
		writer.WriteBoolean(destroyed)
		if !destroyed {
			writer.WriteU32(p.Item.ItemID)
			writer.WriteU32(p.Item.Count)
		}
		p.writeItems(writer)
		writer.WriteU32(uint32(len(p.Gems)))
		for _, itemID := range p.Gems {
			writer.WriteU32(itemID)
		}
		writer.WriteBoolean(p.Catalyst != 0)
		if p.Catalyst != 0 {
			writer.WriteU32(p.Catalyst)
		}
		writer.WriteU32(p.Meso)
	case constant.ItemMakerTypeCrystal:
		writer.WriteU32(p.Item.ItemID)
		writer.WriteU32(p.Items[0].ItemID)
	case constant.ItemMakerTypeDisassemble:
		writer.WriteU32(p.Item.ItemID)
		p.writeItems(writer)
		writer.WriteU32(p.Meso)
	}
	return nil
}

func (p *ItemMakerResult) writeItems(writer *stream.StreamWriter) {
	writer.WriteU32(uint32(len(p.Items)))
	for _, item := range p.Items {
		writer.WriteU32(item.ItemID)
		writer.WriteU32(item.Count)
	}
}

func (p *ItemMakerResult) Deserialize(reader *stream.StreamReader) {
	p.Result = constant.ItemMakerResult(reader.ReadU32())
	if !p.hasDetail() {
		return
	}
	p.Type = constant.ItemMakerType(reader.ReadU32())
	switch p.Type {
	case constant.ItemMakerTypeMake, constant.ItemMakerTypeMakeGem:
		if destroyed := reader.ReadBool(); !destroyed {
			p.Item = ItemMakerItem{ItemID: reader.ReadU32(), Count: reader.ReadU32()}
		}
		p.readItems(reader)
		p.Gems = make([]uint32, reader.ReadU32())
		for i := range p.Gems {
			p.Gems[i] = reader.ReadU32()
		}
		if reader.ReadBool() {
			p.Catalyst = reader.ReadU32()
		}
		p.Meso = reader.ReadU32()
	case constant.ItemMakerTypeCrystal:
		p.Item = ItemMakerItem{ItemID: reader.ReadU32(), Count: 1}
		p.Items = []ItemMakerItem{{ItemID: reader.ReadU32(), Count: 100}}
	case constant.ItemMakerTypeDisassemble:
		p.Item = ItemMakerItem{ItemID: reader.ReadU32(), Count: 1}
		p.readItems(reader)
		p.Meso = reader.ReadU32()
	}
}

func (p *ItemMakerResult) readItems(reader *stream.StreamReader) {
	p.Items = make([]ItemMakerItem, reader.ReadU32())
	for i := range p.Items {
		p.Items[i] = ItemMakerItem{ItemID: reader.ReadU32(), Count: reader.ReadU32()}
	}
}
