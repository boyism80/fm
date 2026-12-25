package request

import "github.com/boyism80/fm/stream"

// DamageSummon reports a hit on the character's summon. Attack is the number of the mob's attack, -1 for its body and -2
// for a hit of no mob, which carries no mob and no side (Summon_TakeMobHit 0x6695C1).
type DamageSummon struct {
	OID           uint32
	Attack        int8
	Damage        uint32
	MonsterIdFrom uint32
	PushedLeft    bool
}

func (*DamageSummon) Opcode() byte { return 0x8E }

func (d *DamageSummon) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(d.OID)
	writer.Write8(d.Attack)
	writer.WriteU32(d.Damage)
	if d.Attack > -2 {
		writer.WriteU32(d.MonsterIdFrom)
		writer.WriteBoolean(d.PushedLeft)
	}
	return nil
}

func (d *DamageSummon) Deserialize(reader *stream.StreamReader) {
	d.OID = reader.ReadU32()
	d.Attack = reader.Read8()
	d.Damage = reader.ReadU32()
	if d.Attack > -2 {
		d.MonsterIdFrom = reader.ReadU32()
		d.PushedLeft = reader.ReadBool()
	}
}
