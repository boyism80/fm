package response

import "github.com/boyism80/fm/stream"

type AskDeleteNumber struct {
}

func (p *AskDeleteNumber) Opcode() uint16 {
	return 0x10
}

func (p *AskDeleteNumber) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(0)
	return nil
}

func (p *AskDeleteNumber) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
}
