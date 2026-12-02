package game

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/boyism80/fm/core/clock"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/types"
)

const summonedMobRespawn = 4 * time.Second

// Respawn fills every empty spawn point at once, as a script asks; it ignores the map's limit and each point's wait.
func (m *Map) Respawn(includeNegativeMobTime bool) int {
	if m == nil {
		return 0
	}

	spawned := 0
	for _, mobSpawn := range m.mobSpawns {
		if mobSpawn.alive > 0 || (mobSpawn.Wz.MobTime < 0 && !includeNegativeMobTime) {
			continue
		}
		if m.spawnFrom(mobSpawn) {
			spawned++
		}
	}
	for _, mobSpawn := range m.summonedMobSpawns {
		if mobSpawn.alive > 0 {
			continue
		}
		if m.spawnFrom(mobSpawn) {
			spawned++
		}
	}
	return spawned
}

// TickMobSpawns refills the field once per MobSpawnInterval, as the original server did: up to MobLimit mobs, put on
// spawn points taken in random order, so mobs left alive in one part of the map keep new ones from another part.
func (m *Map) TickMobSpawns() {
	if m == nil {
		return
	}

	now := clock.Now()
	if !m.mobsRefilledAt.IsZero() && now.Sub(m.mobsRefilledAt) < m.wz.MobSpawnInterval {
		return
	}
	m.mobsRefilledAt = now

	quota := (m.wz.MobLimit - len(m.GetMobs())) / m.wz.MobSpawnQuotaDivisor
	order := make([]*MobSpawn, 0, len(m.mobSpawns))
	for _, mobSpawn := range m.mobSpawns {
		order = append(order, mobSpawn)
	}
	rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	monsters := m.gameWorld.GetResources().Monsters
	for _, mobSpawn := range order {
		if quota <= 0 {
			break
		}
		if !m.wz.SpawnPointsUnlimited {
			mob, ok := monsters[mobSpawn.Wz.ID]
			if !ok || !mobSpawn.ready(now, mob.Mobile) {
				continue
			}
		}
		if m.spawnFrom(mobSpawn) {
			quota--
		}
	}

	for _, mobSpawn := range m.summonedMobSpawns {
		if mobSpawn.alive == 0 && !now.Before(mobSpawn.nextAt) {
			m.spawnFrom(mobSpawn)
		}
	}
}

// Summoned spawn points stay until Reset, respawning their mob summonedMobRespawn after it dies.
func (m *Map) SummonMob(mobID uint32, position types.Point[int16], team constant.CarnivalTeam) error {
	mobSpawn := &MobSpawn{
		Wz: &wz.MobSpawn{
			BaseSpawn: &wz.BaseSpawn{
				ID:       mobID,
				Position: types.Vector2[int16]{X: position.X, Y: position.Y},
				MobTime:  summonedMobRespawn,
				Team:     int(team),
			},
		},
		summoned: true,
	}
	if !m.spawnFrom(mobSpawn) {
		return fmt.Errorf("failed to summon mob %d", mobID)
	}
	m.summonedMobSpawns = append(m.summonedMobSpawns, mobSpawn)
	return nil
}

func (m *Map) spawnFrom(mobSpawn *MobSpawn) bool {
	if m.IsMobGenBlocked(mobSpawn.Wz.ID) {
		return false
	}

	spawnAt := mobSpawn.Wz.Position
	if len(mobSpawn.Wz.Positions) > 0 {
		spawnAt = mobSpawn.Wz.Positions[rand.Intn(len(mobSpawn.Wz.Positions))]
	}
	position := types.Point[int16]{
		X: spawnAt.X,
		Y: spawnAt.Y,
	}

	_, err := m.SpawnMob(mobSpawn.Wz.ID, position, mobSpawn, constant.MobSpawnTypeAnimate, 0, constant.CarnivalTeam(mobSpawn.Wz.Team))
	if err != nil {
		return false
	}

	mobSpawn.alive++
	m.MapMessage(constant.MsgLightBlueText, mobSpawn.Wz.Notice)
	return true
}

func (s *MobSpawn) ready(now time.Time, mobile bool) bool {
	if s.Wz.MobTime < 0 || now.Before(s.nextAt) {
		return false
	}
	if s.Wz.MobTime == 0 && mobile {
		return s.alive < 2
	}
	return s.alive < 1
}

func (s *MobSpawn) removed(now time.Time, players int, delayRate float64) {
	s.alive = max(0, s.alive-1)
	if s.Wz.FieldBoss || s.summoned {
		s.nextAt = now.Add(s.Wz.MobTime)
		return
	}

	delay := time.Duration(max(2000, 4000-400*players)) * time.Millisecond
	if rand.Intn(2) == 0 {
		delay *= 2
	}
	delay = time.Duration(float64(delay) * delayRate)
	s.nextAt = now.Add(delay + max(0, s.Wz.MobTime))
}

func (m *Map) SetAllMobGenEnabled(enabled bool) {
	if m == nil {
		return
	}
	m.mobGenBlockedAll = !enabled
}

func (m *Map) SetMobGenEnabled(mobWZID uint32, enabled bool) {
	if m == nil || mobWZID == 0 {
		return
	}
	if m.blockedMobGen == nil {
		m.blockedMobGen = make(map[uint32]struct{})
	}
	if enabled {
		delete(m.blockedMobGen, mobWZID)
	} else {
		m.blockedMobGen[mobWZID] = struct{}{}
	}
}

func (m *Map) IsMobGenBlocked(mobWZID uint32) bool {
	if m == nil {
		return false
	}
	if m.mobGenBlockedAll {
		return true
	}
	if mobWZID == 0 || m.blockedMobGen == nil {
		return false
	}
	_, ok := m.blockedMobGen[mobWZID]
	return ok
}

func (m *Map) ClearBlockedMobGen() {
	if m == nil {
		return
	}
	m.mobGenBlockedAll = false
	m.blockedMobGen = make(map[uint32]struct{})
}
