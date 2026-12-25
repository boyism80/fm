package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type FieldTransferRefused struct {
	Reason constant.FieldTransferRefusal
}

func (*FieldTransferRefused) Opcode() uint16 { return 0x59 }

func (p *FieldTransferRefused) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Reason))
	return nil
}

func (p *FieldTransferRefused) Deserialize(reader *stream.StreamReader) {
	p.Reason = constant.FieldTransferRefusal(reader.ReadU8())
}
