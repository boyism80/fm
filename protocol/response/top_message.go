package response

import "github.com/boyism80/fm/stream"

// TopMessage is the one-line notice at the top of the screen (opcode 0x46).
type TopMessage struct {
	Message string
}

func (*TopMessage) Opcode() uint16 { return 0x46 }

func (p *TopMessage) Serialize(writer *stream.StreamWriter) error {
	writer.WriteStr16(p.Message)
	return nil
}

func (p *TopMessage) Deserialize(reader *stream.StreamReader) {
	p.Message = reader.ReadStr16()
}
