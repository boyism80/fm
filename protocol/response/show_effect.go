package response

import (
	"github.com/boyism80/fm/protocol/constant"
	"github.com/boyism80/fm/stream"
)

type EffectType uint8

const (
	EffectTypeLevelUp         EffectType = 0
	EffectTypePet             EffectType = 4
	EffectTypeClassChange     EffectType = 8
	EffectTypeQuestCompletion EffectType = 9
	EffectTypeRegisterCard    EffectType = 13
	EffectTypeItemLevelUp     EffectType = 15
	EffectTypeExpIncrease     EffectType = 17
)

type ShowEffect struct {
	CharacterID uint32
	Type        EffectType
	PetEffect   constant.PetEffect
}

func (p *ShowEffect) Opcode() uint16 {
	return 0x8F
}

func (p *ShowEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.CharacterID)
	writer.WriteU8(uint8(p.Type))
	if p.Type == EffectTypePet {
		writer.WriteU8(uint8(p.PetEffect))
	}
	return nil
}

func (p *ShowEffect) Deserialize(reader *stream.StreamReader) {
	p.CharacterID = reader.ReadU32()
	p.Type = EffectType(reader.ReadU8())
	if p.Type == EffectTypePet {
		p.PetEffect = constant.PetEffect(reader.ReadU8())
	}
}
