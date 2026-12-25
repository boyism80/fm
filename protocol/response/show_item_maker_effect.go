package response

import (
	"github.com/boyism80/fm/stream"
)

type ShowItemMakerEffect struct {
	CharacterID uint32
	Failed      bool
}

func (p *ShowItemMakerEffect) Opcode() uint16 {
	return 0x8F
}

func (p *ShowItemMakerEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.CharacterID)
	writer.WriteU8(0x10)
	result := uint32(0)
	if p.Failed {
		result = 1
	}
	writer.WriteU32(result)
	return nil
}

func (p *ShowItemMakerEffect) Deserialize(reader *stream.StreamReader) {
	p.CharacterID = reader.ReadU32()
	reader.ReadU8()
	p.Failed = reader.ReadU32() != 0
}
