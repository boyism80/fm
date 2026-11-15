package game

import (
	"github.com/boyism80/fm/maple/constant"
)

type Installation struct {
	*itemCore
	ownerName string
}

func (item *Installation) GetInventoryType() constant.InventoryType {
	return constant.InventoryTypeInstallation
}

func (item *Installation) Clone(count uint16) Item {
	return &Installation{
		itemCore:  item.copyOf(count),
		ownerName: item.ownerName,
	}
}
