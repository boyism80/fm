package response

import "github.com/boyism80/fm/stream"

type ArenaScore struct {
	Name  string
	Score uint32
}

type ArenaScores struct {
	Scores []ArenaScore
}

func (p *ArenaScores) Opcode() uint16 {
	return 0xE3
}

func (p *ArenaScores) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(len(p.Scores)))
	for _, score := range p.Scores {
		writer.WriteStr16(score.Name)
		writer.WriteU32(score.Score)
	}
	return nil
}

func (p *ArenaScores) Deserialize(reader *stream.StreamReader) {
	p.Scores = make([]ArenaScore, reader.ReadU8())
	for i := range p.Scores {
		p.Scores[i] = ArenaScore{Name: reader.ReadStr16(), Score: reader.ReadU32()}
	}
}
