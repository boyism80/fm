package response

import "github.com/boyism80/fm/stream"

type TournamentPrize struct {
	Saved  bool
	Shown  bool
	First  uint32
	Second uint32
}

func (p *TournamentPrize) Opcode() uint16 {
	return 0xF2
}

func (p *TournamentPrize) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Saved)
	writer.WriteBoolean(p.Shown)
	if p.Shown {
		writer.WriteU32(p.First)
		writer.WriteU32(p.Second)
	}
	return nil
}

func (p *TournamentPrize) Deserialize(reader *stream.StreamReader) {
	p.Saved = reader.ReadBool()
	p.Shown = reader.ReadBool()
	if p.Shown {
		p.First = reader.ReadU32()
		p.Second = reader.ReadU32()
	}
}
