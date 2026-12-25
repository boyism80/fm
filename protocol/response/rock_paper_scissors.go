package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type RockPaperScissors struct {
	Mode  constant.RockPaperScissorsMode
	NpcID uint32
	Hand  constant.RockPaperScissorsHand
	Wins  int8
}

func (p *RockPaperScissors) Opcode() uint16 {
	return 0xED
}

func (p *RockPaperScissors) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Mode))
	switch p.Mode {
	case constant.RockPaperScissorsOpen:
		writer.WriteU32(p.NpcID)
	case constant.RockPaperScissorsResult:
		writer.WriteU8(uint8(p.Hand))
		writer.Write8(p.Wins)
	}
	return nil
}

func (p *RockPaperScissors) Deserialize(reader *stream.StreamReader) {
	p.Mode = constant.RockPaperScissorsMode(reader.ReadU8())
	switch p.Mode {
	case constant.RockPaperScissorsOpen:
		p.NpcID = reader.ReadU32()
	case constant.RockPaperScissorsResult:
		p.Hand = constant.RockPaperScissorsHand(reader.ReadU8())
		p.Wins = reader.Read8()
	}
}
