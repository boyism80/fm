package constant

type AdminShopResult uint8

const (
	AdminShopResultTraded      AdminShopResult = 0
	AdminShopResultNotOffered  AdminShopResult = 1
	AdminShopResultLackMeso    AdminShopResult = 4
	AdminShopResultMesoFull    AdminShopResult = 5
	AdminShopResultClosed      AdminShopResult = 6
	AdminShopResultClosedToday AdminShopResult = 7
	AdminShopResultTradedOften AdminShopResult = 8
	AdminShopResultTooMany     AdminShopResult = 9
	AdminShopResultBusy        AdminShopResult = 10
)

// AdminShopResultUntold is a result the client has no words for: it only takes the next request.
const AdminShopResultUntold AdminShopResult = 11

type AdminShopAction uint8

const (
	AdminShopActionReopen AdminShopAction = 0
	AdminShopActionTrade  AdminShopAction = 1
	AdminShopActionClose  AdminShopAction = 2
	AdminShopActionWish   AdminShopAction = 3
)

// Reopens reports whether the client closes the shop on this result and asks for it again.
func (r AdminShopResult) Reopens() bool {
	switch r {
	case AdminShopResultNotOffered, AdminShopResultClosed, AdminShopResultClosedToday, AdminShopResultTradedOften, AdminShopResultBusy:
		return true
	}
	return false
}
