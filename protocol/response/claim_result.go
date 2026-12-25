package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type ClaimResult struct {
	Result constant.ClaimResult
	Weekly bool
	Left   uint32
}

func (p *ClaimResult) Opcode() uint16 {
	return 0x21
}

func (p *ClaimResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Result))
	if p.Result == constant.ClaimResultAccepted {
		writer.WriteBoolean(p.Weekly)
		writer.WriteU32(p.Left)
	}
	return nil
}

func (p *ClaimResult) Deserialize(reader *stream.StreamReader) {
	p.Result = constant.ClaimResult(reader.ReadU8())
	if p.Result == constant.ClaimResultAccepted {
		p.Weekly = reader.ReadBool()
		p.Left = reader.ReadU32()
	}
}
