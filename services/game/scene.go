package game

import (
	"github.com/boyism80/fm/maple/wz"
	"github.com/boyism80/fm/protocol/response"
	"github.com/boyism80/fm/types"
)

// Scene is what a script does to the character's own screen.
type Scene struct {
	owner         *Character
	locked        bool
	lines         []sceneLine
	minimapHidden bool
	othersHidden  bool
}

type sceneLine struct {
	packet types.Packet
	policy types.SendPolicy
}

// Lock closes every window and takes the controls away. The client frees the windows of the energy charge and the
// carnival twice when it closes them this way, so the first is closed beforehand and a carnival field is refused.
func (s *Scene) Lock() bool {
	if s.locked {
		return true
	}
	m := s.owner.GetMap()
	if m == nil || m.wz.FieldType == wz.FieldTypeMonsterCarnival || m.wz.FieldType == wz.FieldTypeMonsterCarnivalRevive {
		return false
	}
	s.owner.buffs.showEnergyCharge(false)
	s.locked = true
	s.owner.listener.OnScreenLocked(s.owner, true)
	return true
}

func (s *Scene) Unlock() {
	if !s.locked {
		return
	}
	s.locked = false
	s.owner.listener.OnScreenLocked(s.owner, false)
	s.owner.buffs.showEnergyCharge(true)
	lines := s.lines
	s.lines = nil
	for _, line := range lines {
		s.owner.Send(line.packet, line.policy)
	}
}

// hold keeps a screen line until the screen is unlocked.
func (s *Scene) hold(packet types.Packet, policy types.SendPolicy) bool {
	if !s.locked {
		return false
	}
	line, ok := packet.(response.ScreenLine)
	if !ok || !line.WritesScreenLine() {
		return false
	}
	s.lines = append(s.lines, sceneLine{packet: packet, policy: policy})
	return true
}

func (s *Scene) ShowMinimap(visible bool) {
	if s.minimapHidden == !visible {
		return
	}
	s.minimapHidden = !visible
	s.owner.listener.OnMinimapShown(s.owner, visible)
}

// ShowOthers changes the characters met from now on: the client keeps drawing those it already shows. So it lasts
// until the character leaves the channel, unlike the rest of the scene.
func (s *Scene) ShowOthers(visible bool) {
	if s.othersHidden == !visible {
		return
	}
	s.othersHidden = !visible
	s.owner.listener.OnOthersShown(s.owner, visible)
}

func (s *Scene) leaveMap() {
	s.Unlock()
	s.ShowMinimap(true)
}
