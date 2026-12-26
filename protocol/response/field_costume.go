package response

import (
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/stream"
)

// FieldCostume dresses the receiver in the clothes of the map. Only a map with teams reads the team.
type FieldCostume struct {
	HasTeam bool
	Team    constant.CarnivalTeam
}

func (p *FieldCostume) Opcode() uint16 {
	return 0x5B
}

func (p *FieldCostume) Serialize(writer *stream.StreamWriter) error {
	if p.HasTeam {
		writer.Write8(int8(p.Team))
	}
	return nil
}

func (p *FieldCostume) Deserialize(reader *stream.StreamReader) {
	if reader.Remaining() > 0 {
		p.HasTeam = true
		p.Team = constant.CarnivalTeam(reader.Read8())
	}
}
