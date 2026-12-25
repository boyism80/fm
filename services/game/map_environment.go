package game

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/maple/wz"
)

func (m *Map) HurtByEnvironment(now time.Time) {
	if m.wz == nil || m.wz.DecHP <= 0 {
		return
	}
	if m.GetPlayerCount() == 0 {
		m.nextEnvironmentHurt = time.Time{}
		return
	}
	if m.nextEnvironmentHurt.IsZero() {
		m.nextEnvironmentHurt = now.Add(m.wz.DecInterval)
		return
	}
	if now.Before(m.nextEnvironmentHurt) {
		return
	}
	m.nextEnvironmentHurt = now.Add(m.wz.DecInterval)
	for _, obj := range m.GetAllPlayers() {
		if ch, ok := obj.(*Character); ok && ch.IsAlive() {
			ch.hurtByEnvironment(m.wz)
		}
	}
}

func (ch *Character) hurtByEnvironment(field *wz.Map) {
	if ch.invincible {
		return
	}
	if field.ProtectItem != 0 && ch.inventory.wears(field.ProtectItem) {
		return
	}
	damage := field.DecHP
	if _, thaw, ok := ch.buffs.GetBuffValue(constant.BuffFlagHpLossGuard); ok && (thaw < 0) == field.Swim {
		damage -= int(max(thaw, -thaw))
	}
	if damage > 0 {
		ch.AddHp(-damage)
	}
}
