package dto

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type MobBuffEntry struct {
	X      int16
	Reason uint32
}

type Mob struct {
	OID          uint32
	MobId        uint32
	Position     types.Vector2[int16]
	Stance       uint8
	Foothold     int16
	HomeFoothold int16
	Hp           uint32
	MaxHp        uint32
	Mp           uint32
	MaxMp        uint32
	StatusMask   int32
	Statuses     []MobBuffEntry
	Reflections  []int32
	CarnivalTeam constant.CarnivalTeam
	Appear       constant.MobSpawnType
}

func (m *Mob) Serialize(writer *stream.StreamWriter) error {
	if m == nil || m.StatusMask == 0 {
		writer.WriteU32(0)
		return nil
	}
	writer.Write32(m.StatusMask)
	for _, s := range m.Statuses {
		writer.Write16(s.X)
		writer.WriteU32(s.Reason)
		writer.Write16(32767)
	}
	for _, r := range m.Reflections {
		writer.Write32(r)
	}
	return nil
}

// Deserialize reads what Serialize writes: the mask, each status in the order of its bit, then a reflection for each
// reflect status.
func (m *Mob) Deserialize(reader *stream.StreamReader) {
	m.StatusMask = reader.Read32()
	m.Statuses = nil
	m.Reflections = nil
	for flag := constant.MobBuffFlag(1); flag != 0; flag <<= 1 {
		if uint32(m.StatusMask)&uint32(flag) == 0 {
			continue
		}
		m.Statuses = append(m.Statuses, MobBuffEntry{X: reader.Read16(), Reason: reader.ReadU32()})
		reader.Skip(2)
	}
	for _, flag := range []constant.MobBuffFlag{constant.MobBuffWeaponDamageReflect, constant.MobBuffMagicDamageReflect} {
		if uint32(m.StatusMask)&uint32(flag) != 0 {
			m.Reflections = append(m.Reflections, reader.Read32())
		}
	}
}
