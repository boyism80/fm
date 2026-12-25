package response

import "github.com/boyism80/fm/stream"

type MobAttackedByMob struct {
	OID           uint32
	Attack        int8
	Damage        uint32
	AttackerMobID uint32
	Left          bool
}

func (*MobAttackedByMob) Opcode() uint16 { return 0xB9 }

func (p *MobAttackedByMob) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.OID)
	writer.WriteU8(uint8(p.Attack))
	writer.WriteU32(p.Damage)
	writer.WriteU32(p.AttackerMobID)
	writer.WriteBoolean(p.Left)
	return nil
}

func (p *MobAttackedByMob) Deserialize(reader *stream.StreamReader) {
	p.OID = reader.ReadU32()
	p.Attack = int8(reader.ReadU8())
	p.Damage = reader.ReadU32()
	p.AttackerMobID = reader.ReadU32()
	p.Left = reader.ReadBool()
}
