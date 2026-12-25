package response

import "github.com/boyism80/fm/stream"

type SecondPasswordWrong struct {
}

func (p *SecondPasswordWrong) Opcode() uint16 {
	return 0x11
}

func (p *SecondPasswordWrong) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(0)
	return nil
}

func (p *SecondPasswordWrong) Deserialize(reader *stream.StreamReader) {
	reader.ReadU8()
}
