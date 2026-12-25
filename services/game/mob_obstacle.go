package game

// HitByObstacle takes the damage of a map obstacle. Every client in the map reports the hit; the one that moves the mob
// counts.
func (m *Mob) HitByObstacle(reporter *Character, damage uint32) {
	mapInstance := m.GetMap()
	if mapInstance == nil || !mapInstance.wz.HasObstacleDamage(damage) {
		return
	}
	if controller, _ := mapInstance.GetControllerTable().GetController(m); controller != reporter {
		return
	}
	m.listener.OnMobDamaged(m, int32(damage))
	m.TakeDamage(reporter, damage)
}
