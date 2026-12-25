package response

import "github.com/boyism80/fm/stream"

type ShowScriptedEffect struct {
	CharacterID uint32
	Path        string
	Behind      bool
}

func (p *ShowScriptedEffect) Opcode() uint16 {
	return 0x8F
}

func (p *ShowScriptedEffect) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(p.CharacterID)
	mode := uint8(0x12)
	if p.Behind {
		mode = 0x0C
	}
	writer.WriteU8(mode)
	writer.WriteStr16(p.Path)
	return nil
}

func (p *ShowScriptedEffect) Deserialize(reader *stream.StreamReader) {
	p.CharacterID = reader.ReadU32()
	p.Behind = reader.ReadU8() == 0x0C
	p.Path = reader.ReadStr16()
}
