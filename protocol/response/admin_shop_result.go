package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

const adminShopResultMode = 4

type AdminShopResult struct {
	Result constant.AdminShopResult
}

func (p *AdminShopResult) Opcode() uint16 {
	return 0xE8
}

func (p *AdminShopResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(adminShopResultMode)
	writer.WriteU8(uint8(p.Result))
	return nil
}

func (p *AdminShopResult) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
	p.Result = constant.AdminShopResult(reader.ReadU8())
}
