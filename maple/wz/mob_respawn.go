package wz

import (
	"math"
	"time"
)

// No map of ours sets createMobInterval; mobSpawnInterval is the default the original server read it with.
const (
	mobSpawnInterval       = 9 * time.Second
	forcedMobSpawnInterval = 15 * time.Second
)

var forcedRespawnMaps = map[uint32]bool{
	103000800: true,
	925100100: true,
}

var mobSpawnQuotaDivisors = map[uint32]int{
	103000101: 10,
	103000103: 10,
	103000104: 10,
	103000105: 10,
	103000200: 10,
	103000201: 10,
	103000202: 10,
}

var mobRespawnDelayRates = map[uint32]float64{
	230040000: 3,
	230040100: 3,
	230040200: 3,
	230040300: 3,
	270010100: 3,
	270010200: 3,
	270010300: 3,
	211040101: 3,
	104040000: 3,
	240040520: 0.5,
	240040521: 0.5,
	240040510: 0.5,
	240040310: 0.5,
	240040210: 0.5,
	240040400: 0.5,
	270020100: 0.5,
	270020200: 0.5,
	270020300: 0.5,
	270020400: 0.5,
	270030100: 0.5,
	270030200: 0.5,
	270030300: 0.5,
	270030400: 0.5,
	220040400: 0.5,
	101030110: 0.5,
	261020400: 0.5,
	105040306: 0.5,
	240020100: 0.5,
	240020300: 0.5,
	251010402: 0.5,
	240010600: 0.5,
	230040400: 0.5,
	211041400: 0.5,
	219010000: 0.5,
	219010100: 0.5,
	219010200: 0.5,
	219020301: 0.5,
	741010000: 0.5,
	741010100: 0.5,
	741010200: 0.5,
	741010300: 0.5,
}

// setMobRespawn takes the field respawn rules of the original server; it runs once every spawn point is loaded,
// since the limit counts them all. A spawn point holds up to two mobs, so the points a hunter leaves alone fill the limit
// and stop the ones it hunts. The original doubled the limit, up to what all points hold together, where it stops none.
func (m *Map) setMobRespawn() {
	points := len(m.MobSpawns)
	forced := forcedRespawnMaps[m.ID] || (m.ID/100000 == 9800 && (m.ID%10 == 1 || m.ID%1000 == 100))

	// The original server took mobRate as float32 and rounded it as Java does.
	var regular int
	if points >= 20 || m.PartyBonusRate > 0 {
		regular = math.MaxInt32
		if m.MobRate != 0 {
			regular = int(math.Floor(float64(float32(points)/m.MobRate) + 0.5))
		}
	} else {
		regular = int(math.Ceil(float64(float32(points) * m.MobRate)))
	}
	switch {
	case regular <= 2:
		regular = 2
	case regular > points:
		regular = max(10, points)
	}

	m.MobSpawnInterval = mobSpawnInterval
	m.MobLimit = regular
	m.SpawnPointsUnlimited = points < 10 && m.MobLimit > points && m.PartyBonusRate > 0
	if forced {
		m.MobSpawnInterval = forcedMobSpawnInterval
		m.MobLimit = points
		m.SpawnPointsUnlimited = true
	}

	m.MobSpawnQuotaDivisor = 1
	if divisor, ok := mobSpawnQuotaDivisors[m.ID]; ok {
		m.MobSpawnQuotaDivisor = divisor
	}
	m.MobRespawnDelayRate = 1
	if rate, ok := mobRespawnDelayRates[m.ID]; ok {
		m.MobRespawnDelayRate = rate
	}
}
