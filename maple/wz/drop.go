package wz

import "math/rand"

type Drop struct {
	Item  uint32
	Money uint32
	Prob  float32
	Min   uint16
	Max   uint16
	Quest uint32 // only those with this quest started see the drop
}

// Meso is how much a meso row drops, anywhere in its range (mesoRange).
func (d Drop) Meso() int32 {
	return d.MesoAt(rand.Float64())
}

// MesoAt is how much a meso row drops at the roll u in [0, 1) of its range.
func (d Drop) MesoAt(u float64) int32 {
	min, max := d.mesoRange()
	return int32(min + u*(max-min))
}

// MeanMeso is how much a meso row drops on average.
func (d Drop) MeanMeso() float64 {
	min, max := d.mesoRange()
	return (min + max) / 2
}

// mesoRange is the least and the most a meso row drops: Reward.img gives the most, of which a drop takes 75% to all,
// and the legacy table a range.
func (d Drop) mesoRange() (float64, float64) {
	if d.Max > 0 {
		return float64(d.Min), float64(d.Max)
	}
	return float64(d.Money) * 0.75, float64(d.Money)
}

// Count is how many of its item a row drops: a count in the range when the row gives both ends, otherwise one.
func (d Drop) Count() uint16 {
	return d.CountAt(rand.Float64())
}

// CountAt is how many of its item a row drops at the roll u in [0, 1) of its range.
func (d Drop) CountAt(u float64) uint16 {
	if d.Max != 0 && d.Min != 0 {
		return uint16(int(u*float64(int(d.Max-d.Min)+1)) + int(d.Min))
	}
	return 1
}

// mergeDrops adds to base each extra row whose item, or meso, base does not already drop.
func mergeDrops(base, extra []Drop) []Drop {
	items := make(map[uint32]bool, len(base))
	meso := false
	for _, d := range base {
		if d.Item == 0 {
			meso = true
		} else {
			items[d.Item] = true
		}
	}
	for _, d := range extra {
		if (d.Item == 0 && meso) || (d.Item != 0 && items[d.Item]) {
			continue
		}
		base = append(base, d)
	}
	return base
}

type GlobalDropType uint8

const (
	GlobalDropTypeAll GlobalDropType = iota
	GlobalDropTypeBoss
	GlobalDropTypeExplosive
	GlobalDropTypeRegular
)

type GlobalDrop struct {
	Drop
	Continent int32
	Type      GlobalDropType
}

// codedGlobalDrops are the global drops the original server added in code, not in its drop table, so they are there
// whether or not GlobalReward.img.xml is.
var codedGlobalDrops = []GlobalDrop{
	// The monster card, the only source of the match card set.
	{Drop: Drop{Item: 4030012, Prob: 1000.0 / 999999, Min: 1, Max: 1}, Continent: -1},
}

func (d GlobalDrop) IsAvailableAt(mapID uint32) bool {
	switch {
	case d.Continent < 0:
		return true
	case d.Continent < 10:
		return mapID/100000000 == uint32(d.Continent)
	case d.Continent < 100:
		return mapID/10000000 == uint32(d.Continent)
	default:
		return mapID/1000000 == uint32(d.Continent)
	}
}

func (d GlobalDrop) IsAvailableFor(mob *Mob) bool {
	switch d.Type {
	case GlobalDropTypeAll:
		return true
	case GlobalDropTypeBoss:
		return mob.Boss
	case GlobalDropTypeExplosive:
		return mob.ExplosiveReward
	case GlobalDropTypeRegular:
		return !mob.Boss && !mob.ExplosiveReward
	default:
		return false
	}
}
