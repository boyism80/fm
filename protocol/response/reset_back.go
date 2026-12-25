package response

import "github.com/boyism80/fm/stream"

type ResetBack struct {
}

func (p *ResetBack) Opcode() uint16 {
	return 0x58
}

func (p *ResetBack) Serialize(writer *stream.StreamWriter) error {
	return nil
}

func (p *ResetBack) Deserialize(reader *stream.StreamReader) {
}
