package request

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type Claim struct {
	AboutChat bool
	Target    string
	Kind      constant.ClaimKind
	Text      string
	ChatLog   string
}

func (*Claim) Opcode() byte {
	return 0x59
}

func (p *Claim) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.AboutChat)
	writer.WriteStr16(p.Target)
	writer.WriteU8(uint8(p.Kind))
	writer.WriteStr16(p.Text)
	if p.AboutChat {
		writer.WriteStr16(p.ChatLog)
	}
	return nil
}

func (p *Claim) Deserialize(reader *stream.StreamReader) {
	p.AboutChat = reader.ReadBool()
	p.Target = reader.ReadStr16()
	p.Kind = constant.ClaimKind(reader.ReadU8())
	p.Text = reader.ReadStr16()
	if p.AboutChat {
		p.ChatLog = reader.ReadStr16()
	}
}
