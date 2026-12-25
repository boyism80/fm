package constant

// ForcedStat is the bit a forced stat has in the packet. The values follow in the same order.
type ForcedStat uint8

const (
	ForcedStatStr ForcedStat = iota
	ForcedStatDex
	ForcedStatInt
	ForcedStatLuk
	ForcedStatWeaponAttack
	ForcedStatWeaponDefense
	ForcedStatMagicAttack
	ForcedStatMagicDefense
	ForcedStatAccuracy
	ForcedStatAvoidability
	ForcedStatSpeed
	ForcedStatJump
	ForcedStatCount
)
