package game

import (
	"github.com/boyism80/fm/maple/constant"
)

type MiscItem struct {
	*itemCore
	ownerName  string
	marriageID uint32
}

func (item *MiscItem) GetInventoryType() constant.InventoryType {
	return constant.InventoryTypeETC
}

func (item *MiscItem) Clone(count uint16) Item {
	return &MiscItem{
		itemCore:   item.copyOf(count),
		ownerName:  item.ownerName,
		marriageID: item.marriageID,
	}
}
