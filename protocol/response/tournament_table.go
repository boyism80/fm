package response

import "github.com/boyism80/fm/stream"

const (
	TournamentPlayers = 32
	TournamentColumns = 6
	TournamentNamed   = 8
)

// TournamentTable holds the character ids left in each round: 32 in the first column, half as many in every next one.
// The original game never got the names of the eight it draws. The game client with fm-client reads them after the round,
// and one without it leaves them unread.
type TournamentTable struct {
	Players [TournamentPlayers][TournamentColumns]uint32
	Round   uint8
	Names   [TournamentNamed]string
}

func (p *TournamentTable) Opcode() uint16 {
	return 0xF1
}

func (p *TournamentTable) Serialize(writer *stream.StreamWriter) error {
	for _, row := range p.Players {
		for _, characterID := range row {
			writer.WriteU32(characterID)
		}
	}
	writer.WriteU8(p.Round)
	for _, name := range p.Names {
		writer.WriteStr16(name)
	}
	return nil
}

func (p *TournamentTable) Deserialize(reader *stream.StreamReader) {
	for i := range p.Players {
		for j := range p.Players[i] {
			p.Players[i][j] = reader.ReadU32()
		}
	}
	p.Round = reader.ReadU8()
	for i := range p.Names {
		p.Names[i] = reader.ReadStr16()
	}
}
