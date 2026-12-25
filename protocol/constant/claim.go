package constant

type ClaimKind uint8

const (
	ClaimKindAbuse         ClaimKind = 1
	ClaimKindAdvertising   ClaimKind = 2
	ClaimKindFraud         ClaimKind = 3
	ClaimKindCashTrade     ClaimKind = 5
	ClaimKindImpersonation ClaimKind = 7
	ClaimKindPersonalData  ClaimKind = 8
	ClaimKindProgram       ClaimKind = 9
)

func (k ClaimKind) Known() bool {
	switch k {
	case ClaimKindAbuse, ClaimKindAdvertising, ClaimKindFraud, ClaimKindCashTrade, ClaimKindImpersonation, ClaimKindPersonalData, ClaimKindProgram:
		return true
	default:
		return false
	}
}

// AboutChat tells the kinds that come with the chat log of the claimant.
func (k ClaimKind) AboutChat() bool {
	return k != ClaimKindProgram
}

type ClaimResult uint8

const (
	ClaimResultAccepted      ClaimResult = 2
	ClaimResultReported      ClaimResult = 3
	ClaimResultTryLater      ClaimResult = 65
	ClaimResultWrongName     ClaimResult = 66
	ClaimResultLackMeso      ClaimResult = 67
	ClaimResultUnavailable   ClaimResult = 68
	ClaimResultLimitReached  ClaimResult = 69
	ClaimResultWrongHour     ClaimResult = 70
	ClaimResultFalseClaimant ClaimResult = 71
)
