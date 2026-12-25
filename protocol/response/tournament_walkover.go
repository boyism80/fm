package response

import "github.com/boyism80/fm/stream"

type TournamentWalkover struct {
	Round uint8
}

func (p *TournamentWalkover) Opcode() uint16 {
	return 0xF3
}

func (p *TournamentWalkover) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Round)
	return nil
}

func (p *TournamentWalkover) Deserialize(reader *stream.StreamReader) {
	p.Round = reader.ReadU8()
}
