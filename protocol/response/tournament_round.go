package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

// TournamentRound tells a player the round reached, or an operator why the tournament cannot start.
type TournamentRound struct {
	Reached bool
	Round   uint8
	Refusal constant.TournamentRefusal
}

func (p *TournamentRound) Opcode() uint16 {
	return 0xF0
}

func (p *TournamentRound) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Reached)
	if p.Reached {
		writer.WriteU8(p.Round)
		return nil
	}
	writer.WriteU8(uint8(p.Refusal))
	return nil
}

func (p *TournamentRound) Deserialize(reader *stream.StreamReader) {
	p.Reached = reader.ReadBool()
	if p.Reached {
		p.Round = reader.ReadU8()
		return
	}
	p.Refusal = constant.TournamentRefusal(reader.ReadU8())
}
