package response

import "github.com/boyism80/fm/stream"

const CreateNumberResultWrong = 16

// CreateNumberResult opens the character creation unless the number was wrong.
type CreateNumberResult struct {
	Result uint8
}

func (p *CreateNumberResult) Opcode() uint16 {
	return 0x100
}

func (p *CreateNumberResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Result)
	return nil
}

func (p *CreateNumberResult) Deserialize(reader *stream.StreamReader) {
	p.Result = reader.ReadU8()
}
