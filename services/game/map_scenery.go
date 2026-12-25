package game

import (
	"maps"
	"slices"
	"time"
)

// ObjectStateReplay plays the current state of a map object again from its first frame.
const ObjectStateReplay int32 = -1

type mapScenery struct {
	hiddenBacks  map[uint8]struct{}
	objectStates map[string]int32
}

func (m *Map) ShowBack(page uint8, visible bool, fade time.Duration) {
	if visible {
		delete(m.scenery.hiddenBacks, page)
	} else {
		if m.scenery.hiddenBacks == nil {
			m.scenery.hiddenBacks = map[uint8]struct{}{}
		}
		m.scenery.hiddenBacks[page] = struct{}{}
	}
	m.listener.OnShowBack(m, page, visible, fade)
}

func (m *Map) ResetBack() {
	m.scenery.hiddenBacks = nil
	m.listener.OnResetBack(m)
}

func (m *Map) HiddenBacks() []uint8 {
	return slices.Sorted(maps.Keys(m.scenery.hiddenBacks))
}

func (m *Map) SetObjectState(name string, state int32) {
	if m.scenery.objectStates == nil {
		m.scenery.objectStates = map[string]int32{}
	}
	if _, shown := m.scenery.objectStates[name]; !shown || state != ObjectStateReplay {
		m.scenery.objectStates[name] = state
	}
	m.listener.OnObjectState(m, name, state)
}

// PlayObjectState plays a state that ends by itself, such as a spear that strikes once. Whoever enters later does not
// see it.
func (m *Map) PlayObjectState(name string, state int32) {
	delete(m.scenery.objectStates, name)
	m.listener.OnObjectState(m, name, state)
}

func (m *Map) ObjectStates() map[string]int32 {
	return m.scenery.objectStates
}
