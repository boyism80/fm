package game

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
)

func (m *Map) Reset() {
	if m == nil {
		return
	}
	m.KillAllMonsters(constant.MobDieAnimationTypeFadeOut)
	_ = m.ReloadReactors()
	m.RemoveAllFieldDrops()
	for _, mist := range m.GetObjects(constant.ObjectTypeMist) {
		m.RemoveMist(mist.GetOID())
	}
	m.song = mapSong{}
	m.weather = mapWeather{}
	m.scenery = mapScenery{}
	m.LockPulley(false)
	m.ClearProperties()
	m.ClearBlockedMobGen()
	m.SetReactorGenEnabled(true)
	m.RemoveRuntimeNpcs()
	for _, obj := range m.GetNpcs() {
		if npc, ok := obj.(*Npc); ok {
			npc.Show(true)
		}
	}
	m.resetPortalScripts()
	m.summonedMobSpawns = nil
	m.mobsRefilledAt = time.Time{}
	for _, spawn := range m.mobSpawns {
		spawn.alive = 0
		spawn.nextAt = time.Time{}
	}
}

func (m *Map) RemoveAllFieldDrops() {
	if m == nil {
		return
	}
	oids := make([]uint32, 0)
	for oid := range m.GetItems() {
		oids = append(oids, oid)
	}
	for _, oid := range oids {
		_ = m.RemoveItem(oid, constant.RemoveItemTypeAnimated, 0)
	}
}
