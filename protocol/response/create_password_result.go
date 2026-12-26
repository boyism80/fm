package response

import "github.com/boyism80/fm/stream"

const CreatePasswordResultWrong = 20

// CreatePasswordResult opens the character creation unless the second password was wrong.
type CreatePasswordResult struct {
	Result uint8
}

func (p *CreatePasswordResult) Opcode() uint16 {
	return 0x101
}

func (p *CreatePasswordResult) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU8(p.Result)
	return nil
}

func (p *CreatePasswordResult) Deserialize(reader *stream.StreamReader) {
	p.Result = reader.ReadU8()
}
