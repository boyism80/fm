package request

import "github.com/boyism80/fm/stream"

type EnterLoginNumber struct {
	Number uint32
}

func (*EnterLoginNumber) Opcode() byte { return 0x11 }

func (r *EnterLoginNumber) Serialize(writer *stream.StreamWriter) error {
	writer.WriteU32(r.Number)
	return nil
}

func (r *EnterLoginNumber) Deserialize(reader *stream.StreamReader) {
	r.Number = reader.ReadU32()
}
