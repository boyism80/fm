package response

import (
	pconst "github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type ForceStats struct {
	Values map[pconst.ForcedStat]uint16
}

func (p *ForceStats) Opcode() uint16 {
	return 0x17
}

func (p *ForceStats) Serialize(writer *stream.StreamWriter) error {
	mask := uint32(0)
	for stat := range p.Values {
		mask |= 1 << stat
	}
	writer.WriteU32(mask)
	for stat := range pconst.ForcedStatCount {
		value, ok := p.Values[stat]
		if !ok {
			continue
		}
		if stat >= pconst.ForcedStatSpeed {
			writer.WriteU8(uint8(min(value, 0xFF)))
		} else {
			writer.WriteU16(value)
		}
	}
	return nil
}

func (p *ForceStats) Deserialize(reader *stream.StreamReader) {
	mask := reader.ReadU32()
	p.Values = map[pconst.ForcedStat]uint16{}
	for stat := range pconst.ForcedStatCount {
		if mask&(1<<stat) == 0 {
			continue
		}
		if stat >= pconst.ForcedStatSpeed {
			p.Values[stat] = uint16(reader.ReadU8())
		} else {
			p.Values[stat] = reader.ReadU16()
		}
	}
}
