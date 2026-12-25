package constant

type ShopLinkResult uint8

const (
	ShopLinkSuccess    ShopLinkResult = 0
	ShopLinkClosed     ShopLinkResult = 1
	ShopLinkFull       ShopLinkResult = 2
	ShopLinkDead       ShopLinkResult = 4
	ShopLinkOccupied   ShopLinkResult = 7
	ShopLinkBlocked    ShopLinkResult = 15
	ShopLinkOrganizing ShopLinkResult = 16
	ShopLinkFreeMarket ShopLinkResult = 21
)
