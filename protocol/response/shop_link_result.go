package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type ShopLinkResult struct {
	Result constant.ShopLinkResult
}

func (*ShopLinkResult) Opcode() uint16 { return 0x36 }

func (p *ShopLinkResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Result))
	return nil
}

func (p *ShopLinkResult) Deserialize(reader *stream.StreamReader) {
	p.Result = constant.ShopLinkResult(reader.ReadU8())
}
