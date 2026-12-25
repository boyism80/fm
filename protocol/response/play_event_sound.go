package response

import "github.com/boyism80/fm/stream"

type PlayEventSound struct {
	Path string
}

func (p *PlayEventSound) Opcode() uint16 {
	return 0xA0
}

func (p *PlayEventSound) Serialize(writer *stream.StreamWriter) error {
	writer.WriteStr16(p.Path)
	return nil
}

func (p *PlayEventSound) Deserialize(reader *stream.StreamReader) {
	p.Path = reader.ReadStr16()
}
