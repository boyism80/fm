package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type CatchFailed struct {
	Reason constant.CatchFailure
	ItemID uint32
}

func (*CatchFailed) Opcode() uint16 { return 0x3E }

func (p *CatchFailed) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Reason))
	writer.WriteU32(p.ItemID)
	writer.WriteU32(0)
	return nil
}

func (p *CatchFailed) Deserialize(reader *stream.StreamReader) {
	p.Reason = constant.CatchFailure(reader.ReadU8())
	p.ItemID = reader.ReadU32()
	reader.Skip(4)
}
