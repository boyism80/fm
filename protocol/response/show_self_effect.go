package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type ShowSelfEffect struct {
	Type      EffectType
	PetEffect constant.PetEffect
}

func (p *ShowSelfEffect) Opcode() uint16 {
	return 0x97
}

func (p *ShowSelfEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(uint8(p.Type))
	if p.Type == EffectTypePet {
		writer.WriteU8(uint8(p.PetEffect))
	}
	return nil
}

func (p *ShowSelfEffect) Deserialize(reader *stream.StreamReader) {
	p.Type = EffectType(reader.ReadU8())
	if p.Type == EffectTypePet {
		p.PetEffect = constant.PetEffect(reader.ReadU8())
	}
}
