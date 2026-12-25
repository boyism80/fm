package response

import "github.com/boyism80/fm/stream"

type ShowMinimap struct {
	Visible bool
}

func (p *ShowMinimap) Opcode() uint16 {
	return 0x44
}

func (p *ShowMinimap) Serialize(writer *stream.StreamWriter) error {
	writer.WriteBoolean(p.Visible)
	return nil
}

func (p *ShowMinimap) Deserialize(reader *stream.StreamReader) {
	p.Visible = reader.ReadBool()
}
