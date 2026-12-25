package game

import (
	"maps"

	pconst "github.com/boyism80/fm/protocol/constant"
)

// ForcedStats replace the totals of a character, as the client does: the four base stats before Maple Warrior, the
// others after the passive skills and before the buffs.
type ForcedStats map[pconst.ForcedStat]uint16

func (f ForcedStats) replace(stat pconst.ForcedStat, total *float64) {
	if value := f[stat]; value > 0 {
		*total = float64(value)
	}
}

func (f ForcedStats) replaceBase(s *damageStats) {
	f.replace(pconst.ForcedStatStr, &s.STR)
	f.replace(pconst.ForcedStatDex, &s.DEX)
	f.replace(pconst.ForcedStatInt, &s.INT)
	f.replace(pconst.ForcedStatLuk, &s.LUK)
}

func (f ForcedStats) replaceSecondary(s *damageStats) {
	f.replace(pconst.ForcedStatWeaponAttack, &s.PAD)
	f.replace(pconst.ForcedStatMagicAttack, &s.MAD)
	f.replace(pconst.ForcedStatAccuracy, &s.ACC)
}

func (s *Stats) Force(values ForcedStats) {
	if len(values) == 0 {
		return
	}
	if s.forced == nil {
		s.forced = ForcedStats{}
	}
	maps.Copy(s.forced, values)
	s.owner.listener.OnStatsForced(s.owner, values)
}

func (s *Stats) Release() {
	if len(s.forced) == 0 {
		return
	}
	s.forced = nil
	s.owner.listener.OnStatsReleased(s.owner)
}
