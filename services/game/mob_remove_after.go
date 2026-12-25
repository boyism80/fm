package game

import (
	"time"

	"github.com/boyism80/fm/maple/constant"
)

const mobTimerRemoveAfterKey = "mob:removeAfter"

// scheduleRemoveAfter counts from when the mob shows, after the mob it is revived from has played its death.
func (m *Mob) scheduleRemoveAfter(origin *Mob) {
	if m == nil || m.wz == nil {
		return
	}
	if m.suspended {
		return
	}
	removeAfter := m.wz.RemoveAfter
	if removeAfter <= 0 {
		return
	}

	delay := time.Duration(removeAfter) * time.Second
	if origin != nil {
		delay += origin.wz.Die
	}
	m.RemoveTimer(mobTimerRemoveAfterKey)
	m.AddTimer(mobTimerRemoveAfterKey, delay, false, func() {
		if m == nil || m.GetHp() == 0 {
			return
		}
		m.RemoveTimer(mobTimerRemoveAfterKey)
		m.Kill(nil, constant.MobDieAnimationTypeFadeOut)
	})
}
