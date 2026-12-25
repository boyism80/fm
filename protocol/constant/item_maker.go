package constant

type ItemMakerType uint32

const (
	ItemMakerTypeMake        ItemMakerType = 1
	ItemMakerTypeMakeGem     ItemMakerType = 2
	ItemMakerTypeCrystal     ItemMakerType = 3
	ItemMakerTypeDisassemble ItemMakerType = 4
)

type ItemMakerResult uint32

const (
	ItemMakerResultSuccess   ItemMakerResult = 0
	ItemMakerResultDestroyed ItemMakerResult = 1
	ItemMakerResultFailed    ItemMakerResult = 2
)

// ItemMakerNoSlot refuses a request for a full inventory tab, numbered from 1 for equipment.
func ItemMakerNoSlot(tab uint8) ItemMakerResult {
	return ItemMakerResult(3 + tab)
}
