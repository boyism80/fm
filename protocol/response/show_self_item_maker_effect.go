package response

import (
	"github.com/boyism80/fm/stream"
)

type ShowSelfItemMakerEffect struct {
	Failed bool
}

func (p *ShowSelfItemMakerEffect) Opcode() uint16 {
	return 0x97
}

func (p *ShowSelfItemMakerEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(0x10)
	result := uint32(0)
	if p.Failed {
		result = 1
	}
	writer.WriteU32(result)
	return nil
}

func (p *ShowSelfItemMakerEffect) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
	p.Failed = reader.ReadU32() != 0
}
