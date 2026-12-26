package request

import "github.com/boyism80/fm/stream"

type EnterCreateNumber struct {
	Number uint32
}

func (*EnterCreateNumber) Opcode() byte { return 0xC0 }

func (r *EnterCreateNumber) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(r.Number)
	return nil
}

func (r *EnterCreateNumber) Deserialize(reader *stream.StreamReader) {
	r.Number = reader.ReadU32()
}
