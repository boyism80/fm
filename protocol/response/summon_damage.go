package response

import "github.com/boyism80/fm/stream"

type DamageSummon struct {
	CharacterID   uint32
	SummonOID     uint32
	Attack        int8
	Damage        uint32
	MonsterIDFrom uint32
	PushedLeft    bool
}

func (p *DamageSummon) Opcode() uint16 {
	return 0x80
}

func (p *DamageSummon) Serialize(w *stream.StreamWriter) error {
	w.WriteU32(p.CharacterID)
	w.WriteU32(p.SummonOID)
	w.Write8(p.Attack)
	w.WriteU32(p.Damage)
	if p.Attack > -2 {
		w.WriteU32(p.MonsterIDFrom)
		w.WriteBoolean(p.PushedLeft)
	}
	return nil
}

func (p *DamageSummon) Deserialize(*stream.StreamReader) {}
