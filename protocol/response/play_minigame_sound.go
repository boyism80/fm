package response

import "github.com/boyism80/fm/stream"

type PlayMinigameSound struct {
	Name string
}

func (p *PlayMinigameSound) Opcode() uint16 {
	return 0xA1
}

func (p *PlayMinigameSound) Serialize(writer *stream.StreamWriter) error {
	writer.WriteStr16(p.Name)
	return nil
}

func (p *PlayMinigameSound) Deserialize(reader *stream.StreamReader) {
	p.Name = reader.ReadStr16()
}
