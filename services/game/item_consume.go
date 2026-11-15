package game

import (
	"github.com/boyism80/fm/maple/constant"
)

type Consume struct {
	*itemCore
	ownerName string
}

func (item *Consume) GetInventoryType() constant.InventoryType {
	return constant.InventoryTypeConsume
}

func (item *Consume) Clone(count uint16) Item {
	return &Consume{
		itemCore:  item.copyOf(count),
		ownerName: item.ownerName,
	}
}
