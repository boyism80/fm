package request

import (
	"fmt"

	"github.com/boyism80/fm/stream"
)

type MagnetMobEntry struct {
	OID     uint32
	Success bool
}

type MagnetMobData struct {
	Mobs      []MagnetMobEntry
	Direction byte
}

type ActiveSkill struct {
	OldX          int16
	OldY          int16
	SkillID       uint32
	SkillLevel    uint8
	MagnetMobData *MagnetMobData
	// Mobs are the mobs a skill the client casts on the mobs in its box names, and Delay the time of the action the
	// caster plays (Skill_SendGenericPacket 0x7BFD9D); nil for any other skill.
	Mobs  []uint32
	Delay uint16
}

func (*ActiveSkill) Opcode() byte { return 0x4A }

func (s *ActiveSkill) Serialize(writer *stream.StreamWriter) error {
	writer.Write16(s.OldX)
	writer.Write16(s.OldY)
	writer.WriteU32(s.SkillID)
	writer.WriteU8(s.SkillLevel)
	if s.MagnetMobData != nil {
		writer.WriteU32(uint32(len(s.MagnetMobData.Mobs)))
		for _, entry := range s.MagnetMobData.Mobs {
			writer.WriteU32(entry.OID)
			writer.WriteBoolean(entry.Success)
		}
		writer.WriteU8(s.MagnetMobData.Direction)
	}
	if s.Mobs != nil {
		writer.WriteU8(uint8(len(s.Mobs)))
		for _, oid := range s.Mobs {
			writer.WriteU32(oid)
		}
		writer.WriteU16(s.Delay)
	}
	return nil
}

func (s *ActiveSkill) Deserialize(reader *stream.StreamReader) {
	s.OldX = reader.Read16()
	s.OldY = reader.Read16()
	s.SkillID = reader.ReadU32()
	s.SkillLevel = reader.ReadU8()

	switch s.SkillID {
	case 1121001, 1221001, 1321001:
		count := reader.ReadU32()
		if uint64(count)*5+1 > uint64(reader.Remaining()) {
			panic(fmt.Errorf("active_skill: magnet count %d exceeds payload", count))
		}
		s.MagnetMobData = &MagnetMobData{
			Mobs: make([]MagnetMobEntry, 0, count),
		}
		for i := uint32(0); i < count; i++ {
			var entry MagnetMobEntry
			entry.OID = reader.ReadU32()
			raw := reader.ReadU8()
			entry.Success = raw != 0
			s.MagnetMobData.Mobs = append(s.MagnetMobData.Mobs, entry)
		}
		s.MagnetMobData.Direction = reader.ReadU8()
	}
}
