package request

import (
	"fmt"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type MagnetMobEntry struct {
	OID     uint32
	Success bool
}

type MagnetMobData struct {
	Mobs      []MagnetMobEntry
	Direction byte
}

type SummonSpot struct {
	Position   types.Vector2[int16]
	FacingLeft bool
}

type ActiveSkill struct {
	Tick          uint32
	SkillID       uint32
	SkillLevel    uint8
	MagnetMobData *MagnetMobData
	Spot          *SummonSpot
	StarID        uint32
	Mobs          []uint32
	Delay         uint16
}

func (*ActiveSkill) Opcode() byte { return 0x4A }

func (s *ActiveSkill) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(s.Tick)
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
	if s.Spot != nil {
		writer.Write16(s.Spot.Position.X)
		writer.Write16(s.Spot.Position.Y)
		writer.WriteBoolean(s.Spot.FacingLeft)
	}
	if s.StarID != 0 {
		writer.WriteU32(s.StarID)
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
	s.Tick = reader.ReadU32()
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
	case uint32(constant.SkillPuppet), uint32(constant.SkillPuppet3211002), uint32(constant.SkillPuppetCygnus),
		uint32(constant.SkillOctopus), uint32(constant.SkillWrathOfTheOctopus):
		s.Spot = &SummonSpot{}
		s.Spot.Position.X = reader.Read16()
		s.Spot.Position.Y = reader.Read16()
		s.Spot.FacingLeft = reader.ReadBool()
	case uint32(constant.SkillSpiritClaw):
		s.StarID = reader.ReadU32()
	}
}
