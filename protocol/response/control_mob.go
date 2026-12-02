package response

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

type StartControlMob struct {
	Mob   *dto.Mob
	Aggro bool
}

func (p *StartControlMob) Opcode() uint16 {
	return 0xAB
}

type StopControlMob struct {
	OID uint32
}

func (p *StopControlMob) Opcode() uint16 {
	return 0xAB
}

func (p *StartControlMob) Serialize(writer *stream.StreamWriter) error {
	if p.Aggro {
		writer.WriteU8(2)
	} else {
		writer.WriteU8(1)
	}
	writer.WriteU32(p.Mob.OID)
	writer.WriteU8(1)
	writer.WriteU32(p.Mob.MobId)
	p.Mob.Serialize(writer)
	writer.Write16(p.Mob.Position.X)
	writer.Write16(p.Mob.Position.Y)
	writer.WriteU8(p.Mob.Stance)
	writer.WriteU16(0)
	writer.Write16(p.Mob.Foothold)
	writer.Write8(int8(p.Mob.Appear))
	writer.Write8(int8(p.Mob.CarnivalTeam))
	writer.WriteU32(0)
	return nil
}

// startControlMobTail is the fixed part after the mob's statuses: position, stance, foothold, appear, team.
const startControlMobTail = 15

func (p *StartControlMob) Deserialize(reader *stream.StreamReader) {
	p.Aggro = reader.ReadU8() == 2
	p.Mob = &dto.Mob{OID: reader.ReadU32()}
	reader.Skip(1)
	p.Mob.MobId = reader.ReadU32()
	p.Mob.StatusMask = reader.Read32()
	// The statuses vary in length; the fields after them do not.
	reader.Skip(reader.Remaining() - startControlMobTail)
	p.Mob.Position = types.Vector2[int16]{X: reader.Read16(), Y: reader.Read16()}
	p.Mob.Stance = reader.ReadU8()
	reader.Skip(2)
	p.Mob.Foothold = reader.Read16()
	p.Mob.Appear = constant.MobSpawnType(reader.Read8())
	p.Mob.CarnivalTeam = constant.CarnivalTeam(reader.Read8())
}

func (p *StopControlMob) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(0)
	writer.WriteU32(p.OID)
	return nil
}

func (p *StopControlMob) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
	p.OID = reader.ReadU32()
}
