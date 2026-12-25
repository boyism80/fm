package response

import (
	"github.com/boyism80/fm/stream"
	"github.com/boyism80/fm/types"
)

// SpawnMist puts out a mist. Inside one of a mob the client reports its own damage each second (MistPool_IsInMobMist
// 0x4284A0); inside a smoke the causer and its party are not hit (MistPool_IsInUserMist 0x428583).
type SpawnMist struct {
	OID        uint32
	MobMist    bool
	CauserID   uint32
	SkillID    uint32
	SkillLevel uint8
	SkillDelay uint16
	Bounds     types.Rect[int32]
	Smoke      bool
}

func (p *SpawnMist) Opcode() uint16 {
	return 0xCB
}

func (p *SpawnMist) Serialize(w *stream.StreamWriter) error {
	w.WriteU32(p.OID)
	w.WriteBoolean(p.MobMist)
	w.WriteU32(p.CauserID)
	w.WriteU32(p.SkillID)
	w.WriteU8(p.SkillLevel)
	w.WriteU16(p.SkillDelay)
	w.Write32(p.Bounds.Left)
	w.Write32(p.Bounds.Top)
	w.Write32(p.Bounds.Right)
	w.Write32(p.Bounds.Bottom)
	w.WriteBoolean(p.Smoke)
	w.WriteU32(0)
	return nil
}

func (p *SpawnMist) Deserialize(r *stream.StreamReader) {
	p.OID = r.ReadU32()
	p.MobMist = r.ReadBool()
	p.CauserID = r.ReadU32()
	p.SkillID = r.ReadU32()
	p.SkillLevel = r.ReadU8()
	p.SkillDelay = r.ReadU16()
	p.Bounds = types.Rect[int32]{Left: r.Read32(), Top: r.Read32(), Right: r.Read32(), Bottom: r.Read32()}
	p.Smoke = r.ReadBool()
	r.ReadU32()
}
