package response

import "github.com/boyism80/fm/stream"

type ShowSelfScriptedEffect struct {
	Path   string
	Behind bool
}

func (p *ShowSelfScriptedEffect) Opcode() uint16 {
	return 0x97
}

func (p *ShowSelfScriptedEffect) Serialize(writer *stream.StreamWriter) error {
	mode := uint8(0x12)
	if p.Behind {
		mode = 0x0C
	}
	writer.WriteU8(mode)
	writer.WriteStr16(p.Path)
	return nil
}

func (p *ShowSelfScriptedEffect) Deserialize(reader *stream.StreamReader) {
	p.Behind = reader.ReadU8() == 0x0C
	p.Path = reader.ReadStr16()
}
