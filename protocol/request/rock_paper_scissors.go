package request

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type RockPaperScissors struct {
	Action constant.RockPaperScissorsAction
	Hand   constant.RockPaperScissorsHand
}

func (*RockPaperScissors) Opcode() byte {
	return 0x72
}

func (p *RockPaperScissors) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Action))
	if p.Action == constant.RockPaperScissorsActionChoose {
		writer.WriteU8(uint8(p.Hand))
	}
	return nil
}

func (p *RockPaperScissors) Deserialize(reader *stream.StreamReader) {
	p.Action = constant.RockPaperScissorsAction(reader.ReadU8())
	if p.Action == constant.RockPaperScissorsActionChoose {
		p.Hand = constant.RockPaperScissorsHand(reader.ReadU8())
	}
}
