package game

import (
	"github.com/boyism80/fm/maple/constant"
)

type CashItem struct {
	*itemCore
	uniqueId  *uint64
	ownerName string
}

func (item *CashItem) GetInventoryType() constant.InventoryType { return constant.InventoryTypeCash }

func (item *CashItem) Clone(count uint16) Item {
	return &CashItem{
		itemCore:  item.copyOf(count),
		uniqueId:  copyUint64Ptr(item.uniqueId),
		ownerName: item.ownerName,
	}
}
